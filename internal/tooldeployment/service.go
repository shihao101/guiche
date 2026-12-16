package tooldeployment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/dockerexec"
)

var (
	ErrToolNotDeployable = errors.New("Tool Version is not eligible for deployment")
	ErrDeploymentBusy = errors.New("Tool deployment operation is already in progress")
	ErrDeploymentNotFound = errors.New("Tool deployment not found")
	ErrSharedRuntime = errors.New("shared Executor runtime cannot be uninstalled independently")
	ErrUpgradeNotAvailable = errors.New("no previously installed Tool Version is available to upgrade from")
	ErrHealthcheckUnavailable = errors.New("Tool Version is not currently installed and cannot be healthchecked")
	ErrDeploymentSuperseded = errors.New("Tool deployment operation was superseded by a newer operation")
	toolIDPattern = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)
)

type Executor interface {
	Install(context.Context, string, string) (dockerexec.ToolDeploymentResult, error)
	Healthcheck(context.Context, string, string) (dockerexec.ToolDeploymentResult, error)
	Uninstall(context.Context, string, string) error
}

type Service struct {
	pool *pgxpool.Pool
	executor Executor
	policies map[string]dockerexec.ToolDeploymentPolicy
}

type Deployment struct {
	ID string `json:"id"`
	ToolID string `json:"tool_id"`
	ToolKey string `json:"tool_key"`
	ToolName string `json:"tool_name"`
	ToolVersionID string `json:"tool_version_id"`
	Version string `json:"version"`
	Status string `json:"status"`
	ImageDigest string `json:"image_digest"`
	LastHealthcheckAt *time.Time `json:"last_healthcheck_at,omitempty"`
	LastError string `json:"last_error"`
	UpdatedAt time.Time `json:"updated_at"`
}

type Event struct {
	ID string `json:"id"`
	EventType string `json:"event_type"`
	Status string `json:"status"`
	Details json.RawMessage `json:"details"`
	ActorUserID string `json:"actor_user_id,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

func New(pool *pgxpool.Pool, executor Executor) (*Service, error) {
	if pool == nil || executor == nil { return nil, errors.New("Tool deployment requires PostgreSQL and an Executor admin client") }
	policies:=make(map[string]dockerexec.ToolDeploymentPolicy)
	for _,policy:=range dockerexec.BuiltinToolDeploymentPolicies(){policies[policy.ToolKey+"@"+policy.Version]=policy}
	return &Service{pool:pool,executor:executor,policies:policies},nil
}

func (s *Service) reconcileStale(ctx context.Context) error {
	_,err:=s.pool.Exec(ctx,`
		WITH stale AS (
			SELECT id,status FROM tool_deployments
			WHERE status IN ('INSTALLING','UNINSTALLING','HEALTHCHECKING')
			  AND updated_at < NOW()-INTERVAL '5 minutes'
			FOR UPDATE SKIP LOCKED
		),
		updated AS (
			UPDATE tool_deployments deployment
			SET status='FAILED',operation_generation=operation_generation+1,last_error='deployment operation expired before completion',updated_at=NOW()
			FROM stale WHERE deployment.id=stale.id
			RETURNING deployment.id
		)
		INSERT INTO tool_deployment_events(deployment_id,event_type,status,details)
		SELECT stale.id,
		       CASE WHEN stale.status='UNINSTALLING' THEN 'UNINSTALL_FAILED'
		            WHEN stale.status='HEALTHCHECKING' THEN 'HEALTHCHECK_FAILED'
		            ELSE 'INSTALL_FAILED' END,
		       'FAILED',jsonb_build_object('error','deployment operation expired before completion')
		FROM stale JOIN updated ON updated.id=stale.id
	`)
	if err!=nil{return fmt.Errorf("reconcile stale Tool deployments: %w",err)}
	return nil
}

func (s *Service) List(ctx context.Context) ([]Deployment,error) {
	if err:=s.reconcileStale(ctx);err!=nil{return nil,err}
	rows,err:=s.pool.Query(ctx,`
		SELECT d.id::text,t.id::text,t.tool_key,t.name,v.id::text,v.version,d.status,d.image_digest,
		       d.last_healthcheck_at,d.last_error,d.updated_at
		FROM tool_deployments d
		JOIN tools t ON t.id=d.tool_id
		JOIN tool_versions v ON v.id=d.tool_version_id
		ORDER BY t.category,t.name,v.version DESC
	`)
	if err!=nil{return nil,fmt.Errorf("list Tool deployments: %w",err)}
	defer rows.Close()
	items:=make([]Deployment,0)
	for rows.Next(){var item Deployment
		if err:=rows.Scan(&item.ID,&item.ToolID,&item.ToolKey,&item.ToolName,&item.ToolVersionID,&item.Version,&item.Status,&item.ImageDigest,&item.LastHealthcheckAt,&item.LastError,&item.UpdatedAt);err!=nil{return nil,err}
		items=append(items,item)
	}
	if err:=rows.Err();err!=nil{return nil,err}
	return items,nil
}

func (s *Service) Events(ctx context.Context,deploymentID string)([]Event,error) {
	if !toolIDPattern.MatchString(deploymentID){return nil,ErrDeploymentNotFound}
	rows,err:=s.pool.Query(ctx,`SELECT id::text,event_type,status,details,COALESCE(actor_user_id::text,''),created_at FROM tool_deployment_events WHERE deployment_id=$1 ORDER BY created_at DESC,id DESC LIMIT 100`,deploymentID)
	if err!=nil{return nil,fmt.Errorf("list Tool deployment events: %w",err)}
	defer rows.Close()
	items:=make([]Event,0)
	for rows.Next(){var item Event
		if err:=rows.Scan(&item.ID,&item.EventType,&item.Status,&item.Details,&item.ActorUserID,&item.CreatedAt);err!=nil{return nil,err}
		items=append(items,item)
	}
	return items,rows.Err()
}

// Install serializes deployment attempts on the Tool Version row. The database
// contributes eligibility metadata only; the Executor resolves the immutable
// source-controlled manifest and rejects unknown Tool keys or versions.
func (s *Service) Install(ctx context.Context,toolID,versionID,actorUserID string)(Deployment,error) {
	if !toolIDPattern.MatchString(toolID)||!toolIDPattern.MatchString(versionID)||!toolIDPattern.MatchString(actorUserID){return Deployment{},ErrToolNotDeployable}
	if err:=s.reconcileStale(ctx);err!=nil{return Deployment{},err}
	tx,err:=s.pool.BeginTx(ctx,pgx.TxOptions{});if err!=nil{return Deployment{},err}
	defer func(){_ = tx.Rollback(ctx)}()
	var toolKey,toolName,version,status,digest string
	var enabled bool
	err=tx.QueryRow(ctx,`
		SELECT t.tool_key,t.name,t.enabled,v.version,v.status,v.image_digest
		FROM tools t JOIN tool_versions v ON v.tool_id=t.id
		WHERE t.id=$1 AND v.id=$2 FOR UPDATE OF t,v
	`,toolID,versionID).Scan(&toolKey,&toolName,&enabled,&version,&status,&digest)
	if errors.Is(err,pgx.ErrNoRows){return Deployment{},ErrToolNotDeployable}
	if err!=nil{return Deployment{},fmt.Errorf("lock Tool Version for deployment: %w",err)}
	policy,policyOK:=s.policies[toolKey+"@"+version]
	if !enabled||status!="ACTIVE"||!policyOK||digest!=policy.ImageDigest {
		return Deployment{},ErrToolNotDeployable
	}
	var deploymentID string
	var generation int64
	err=tx.QueryRow(ctx,`
		INSERT INTO tool_deployments(tool_id,tool_version_id,status,image_digest,requested_by,operation_generation)
		VALUES($1,$2,'INSTALLING',$3,$4,1)
		ON CONFLICT(tool_version_id) DO UPDATE
		SET status='INSTALLING',image_digest=EXCLUDED.image_digest,last_error='',last_healthcheck_at=NULL,
		    requested_by=EXCLUDED.requested_by,operation_generation=tool_deployments.operation_generation+1,updated_at=NOW()
		WHERE tool_deployments.status NOT IN ('INSTALLING','UNINSTALLING','HEALTHCHECKING')
		RETURNING id::text,operation_generation
	`,toolID,versionID,digest,actorUserID).Scan(&deploymentID,&generation)
	if errors.Is(err,pgx.ErrNoRows){return Deployment{},ErrDeploymentBusy}
	if err!=nil{return Deployment{},fmt.Errorf("record Tool deployment start: %w",err)}
	if _,err:=tx.Exec(ctx,`INSERT INTO tool_deployment_events(deployment_id,event_type,status,details,actor_user_id) VALUES($1,'INSTALL_REQUESTED','INSTALLING','{}'::jsonb,$2)`,deploymentID,actorUserID);err!=nil{return Deployment{},err}
	if err:=tx.Commit(ctx);err!=nil{return Deployment{},err}

	result,installErr:=s.executor.Install(ctx,toolKey,version)
	finalStatus,finalError,eventType:="INSTALLED","","INSTALL_SUCCEEDED"
	var healthAt any
	if installErr==nil && (result.ToolKey!=toolKey || result.Version!=version || result.ImageDigest!=digest) {
		installErr=errors.New("Executor deployment evidence does not match the requested Tool Manifest")
	}
	if installErr!=nil||!result.Healthy||!result.ImageVerified {
		finalStatus, eventType = "FAILED","INSTALL_FAILED"
		if installErr!=nil { finalError=installErr.Error() } else { finalError="Executor did not verify a healthy image" }
		if len(finalError)>1024 { finalError=finalError[:1024] }
	} else { completed := result.CompletedAt; if completed.IsZero() { completed = time.Now().UTC() }; healthAt = completed }
	finishCtx,finishCancel:=context.WithTimeout(context.Background(),15*time.Second)
	defer finishCancel()
	finishTx,beginErr:=s.pool.BeginTx(finishCtx,pgx.TxOptions{})
	if beginErr!=nil{return Deployment{},fmt.Errorf("begin Tool deployment completion update: %w",beginErr)}
	defer func(){_ = finishTx.Rollback(finishCtx)}()
	tag,err:=finishTx.Exec(finishCtx,`UPDATE tool_deployments SET status=$2,last_error=$3,last_healthcheck_at=COALESCE($4,last_healthcheck_at),updated_at=NOW() WHERE id=$1 AND operation_generation=$5`,deploymentID,finalStatus,finalError,healthAt,generation)
	if err!=nil{return Deployment{},fmt.Errorf("persist Tool deployment result: %w",err)}
	if tag.RowsAffected()!=1{return Deployment{},ErrDeploymentSuperseded}
	if _,err=finishTx.Exec(finishCtx,`INSERT INTO tool_deployment_events(deployment_id,event_type,status,details,actor_user_id) VALUES($1,$2,$3,jsonb_build_object('error',$4::text),$5)`,deploymentID,eventType,finalStatus,finalError,actorUserID);err!=nil{return Deployment{},err}
	if err:=finishTx.Commit(finishCtx);err!=nil{return Deployment{},err}
	item:=Deployment{ID:deploymentID,ToolID:toolID,ToolKey:toolKey,ToolName:toolName,ToolVersionID:versionID,Version:version,Status:finalStatus,ImageDigest:digest,LastError:finalError,UpdatedAt:time.Now().UTC()}
	if healthAt!=nil { if parsed,ok:=healthAt.(time.Time);ok { item.LastHealthcheckAt=&parsed } }
	if installErr!=nil{return item,fmt.Errorf("install Tool: %w",installErr)}
	if finalStatus!="INSTALLED"{return item,errors.New(finalError)}
	return item,nil
}

func (s *Service) ExecutorConfigured() bool { return s!=nil&&s.executor!=nil }

// Healthcheck only re-runs the manifest health command for an installed,
// active Tool Version. It cannot silently turn a missing deployment into an
// installation request.
func (s *Service) Healthcheck(ctx context.Context, toolID, versionID, actorUserID string) (Deployment, error) {
	if !toolIDPattern.MatchString(toolID) || !toolIDPattern.MatchString(versionID) || !toolIDPattern.MatchString(actorUserID) { return Deployment{}, ErrToolNotDeployable }
	if err := s.reconcileStale(ctx); err != nil { return Deployment{}, err }
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil { return Deployment{}, err }
	defer func() { _ = tx.Rollback(ctx) }()
	var item Deployment
	var enabled bool
	var versionStatus string
	var generation int64
	err = tx.QueryRow(ctx, `
		SELECT t.tool_key,t.name,t.enabled,v.version,v.status,v.image_digest,d.id::text,d.status,d.operation_generation
		FROM tools t JOIN tool_versions v ON v.tool_id=t.id
		JOIN tool_deployments d ON d.tool_id=t.id AND d.tool_version_id=v.id
		WHERE t.id=$1 AND v.id=$2
		FOR UPDATE OF t,v,d
	`, toolID, versionID).Scan(&item.ToolKey, &item.ToolName, &enabled, &item.Version, &versionStatus, &item.ImageDigest, &item.ID, &item.Status, &generation)
	if errors.Is(err, pgx.ErrNoRows) { return Deployment{}, ErrHealthcheckUnavailable }
	if err != nil { return Deployment{}, fmt.Errorf("lock Tool deployment for healthcheck: %w", err) }
	policy, ok := s.policies[item.ToolKey+"@"+item.Version]
	if !enabled || versionStatus != "ACTIVE" || !ok || item.ImageDigest != policy.ImageDigest { return item, ErrToolNotDeployable }
	if item.Status == "INSTALLING" || item.Status == "UNINSTALLING" || item.Status == "HEALTHCHECKING" { return item, ErrDeploymentBusy }
	if item.Status != "INSTALLED" { return item, ErrHealthcheckUnavailable }
	item.ToolID, item.ToolVersionID = toolID, versionID
	if err := tx.QueryRow(ctx, `UPDATE tool_deployments SET status='HEALTHCHECKING',operation_generation=operation_generation+1,last_error='',updated_at=NOW() WHERE id=$1 RETURNING operation_generation`, item.ID).Scan(&generation); err != nil { return item, err }
	if _, err := tx.Exec(ctx, `INSERT INTO tool_deployment_events(deployment_id,event_type,status,details,actor_user_id) VALUES($1,'HEALTHCHECK_REQUESTED','HEALTHCHECKING','{}'::jsonb,$2)`, item.ID, actorUserID); err != nil { return item, err }
	if err := tx.Commit(ctx); err != nil { return item, err }

	result, healthErr := s.executor.Healthcheck(ctx, item.ToolKey, item.Version)
	if healthErr == nil && (result.ToolKey != item.ToolKey || result.Version != item.Version || result.ImageDigest != item.ImageDigest || !result.ImageVerified || !result.Healthy) {
		healthErr = errors.New("Executor healthcheck evidence does not match the installed Tool Manifest")
	}
	completed := time.Now().UTC()
	if healthErr == nil && !result.CompletedAt.IsZero() { completed = result.CompletedAt }
	finalStatus, finalError, eventType := "INSTALLED", "", "HEALTHCHECK_SUCCEEDED"
	if healthErr != nil {
		finalStatus, eventType, finalError = "FAILED", "HEALTHCHECK_FAILED", healthErr.Error()
		if len(finalError) > 1024 { finalError = finalError[:1024] }
	}
	finishCtx, finishCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer finishCancel()
	finishTx, beginErr := s.pool.BeginTx(finishCtx, pgx.TxOptions{})
	if beginErr != nil { return item, fmt.Errorf("begin Tool healthcheck completion update: %w", beginErr) }
	defer func() { _ = finishTx.Rollback(finishCtx) }()
	tag, err := finishTx.Exec(finishCtx, `UPDATE tool_deployments SET status=$2,last_error=$3,last_healthcheck_at=$4,updated_at=NOW() WHERE id=$1 AND operation_generation=$5`, item.ID, finalStatus, finalError, completed, generation)
	if err != nil { return item, err }
	if tag.RowsAffected()!=1{return item,ErrDeploymentSuperseded}
	if _, err := finishTx.Exec(finishCtx, `INSERT INTO tool_deployment_events(deployment_id,event_type,status,details,actor_user_id) VALUES($1,$2,$3,jsonb_build_object('error',$4::text),$5)`, item.ID, eventType, finalStatus, finalError, actorUserID); err != nil { return item, err }
	if err := finishTx.Commit(finishCtx); err != nil { return item, err }
	item.Status, item.LastError, item.UpdatedAt = finalStatus, finalError, time.Now().UTC()
	item.LastHealthcheckAt = &completed
	if healthErr != nil { return item, fmt.Errorf("healthcheck Tool: %w", healthErr) }
	return item, nil
}

// Uninstall records a durable transition before asking the isolated Executor
// to remove the manifest-pinned image. Shared runtime images are never
// removable through an individual Tool Version.
func (s *Service) Uninstall(ctx context.Context,toolID,versionID,actorUserID string)(Deployment,error) {
	if !toolIDPattern.MatchString(toolID)||!toolIDPattern.MatchString(versionID)||!toolIDPattern.MatchString(actorUserID){return Deployment{},ErrToolNotDeployable}
	if err:=s.reconcileStale(ctx);err!=nil{return Deployment{},err}
	tx,err:=s.pool.BeginTx(ctx,pgx.TxOptions{});if err!=nil{return Deployment{},err}
	defer func(){_ = tx.Rollback(ctx)}()
	var item Deployment
	var generation int64
	err=tx.QueryRow(ctx,`
		SELECT t.tool_key,t.name,v.version,v.image_digest,d.id::text,d.status,d.operation_generation
		FROM tools t JOIN tool_versions v ON v.tool_id=t.id
		JOIN tool_deployments d ON d.tool_version_id=v.id
		WHERE t.id=$1 AND v.id=$2
		FOR UPDATE OF t,v,d
	`,toolID,versionID).Scan(&item.ToolKey,&item.ToolName,&item.Version,&item.ImageDigest,&item.ID,&item.Status,&generation)
	if errors.Is(err,pgx.ErrNoRows){return Deployment{},ErrDeploymentNotFound}
	if err!=nil{return Deployment{},fmt.Errorf("lock Tool deployment for uninstall: %w",err)}
	policy,ok:=s.policies[item.ToolKey+"@"+item.Version]
	if !ok||item.ImageDigest!=policy.ImageDigest{return Deployment{},ErrToolNotDeployable}
	if policy.SharedRuntimeImage{return item,ErrSharedRuntime}
	if item.Status=="INSTALLING"||item.Status=="UNINSTALLING"||item.Status=="HEALTHCHECKING"{return item,ErrDeploymentBusy}
	if item.Status!="INSTALLED"&&item.Status!="FAILED"{return item,ErrDeploymentNotFound}
	item.ToolID=toolID
	item.ToolVersionID=versionID
	if err:=tx.QueryRow(ctx,`UPDATE tool_deployments SET status='UNINSTALLING',operation_generation=operation_generation+1,last_error='',updated_at=NOW() WHERE id=$1 RETURNING operation_generation`,item.ID).Scan(&generation);err!=nil{return Deployment{},err}
	if _,err:=tx.Exec(ctx,`INSERT INTO tool_deployment_events(deployment_id,event_type,status,details,actor_user_id) VALUES($1,'UNINSTALL_REQUESTED','UNINSTALLING','{}'::jsonb,$2)`,item.ID,actorUserID);err!=nil{return Deployment{},err}
	if err:=tx.Commit(ctx);err!=nil{return Deployment{},err}

	uninstallErr:=s.executor.Uninstall(ctx,item.ToolKey,item.Version)
	finalStatus,finalError,eventType:="UNINSTALLED","","UNINSTALL_SUCCEEDED"
	if uninstallErr!=nil{finalStatus,finalError,eventType="FAILED",uninstallErr.Error(),"UNINSTALL_FAILED";if len(finalError)>1024{finalError=finalError[:1024]}}
	finishCtx,finishCancel:=context.WithTimeout(context.Background(),15*time.Second)
	defer finishCancel()
	finishTx,beginErr:=s.pool.BeginTx(finishCtx,pgx.TxOptions{})
	if beginErr!=nil{return item,fmt.Errorf("begin Tool uninstall completion update: %w",beginErr)}
	defer func(){_ = finishTx.Rollback(finishCtx)}()
	tag,err:=finishTx.Exec(finishCtx,`UPDATE tool_deployments SET status=$2,last_error=$3,last_healthcheck_at=CASE WHEN $2='UNINSTALLED' THEN NULL ELSE last_healthcheck_at END,updated_at=NOW() WHERE id=$1 AND operation_generation=$4`,item.ID,finalStatus,finalError,generation)
	if err!=nil{return item,err}
	if tag.RowsAffected()!=1{return item,ErrDeploymentSuperseded}
	if _,err:=finishTx.Exec(finishCtx,`INSERT INTO tool_deployment_events(deployment_id,event_type,status,details,actor_user_id) VALUES($1,$2,$3,jsonb_build_object('error',$4::text),$5)`,item.ID,eventType,finalStatus,finalError,actorUserID);err!=nil{return item,err}
	if err:=finishTx.Commit(finishCtx);err!=nil{return item,err}
	item.Status,item.LastError,item.UpdatedAt=finalStatus,finalError,time.Now().UTC()
	if uninstallErr!=nil{return item,fmt.Errorf("uninstall Tool: %w",uninstallErr)}
	return item,nil
}


// Upgrade requires an installed prior version before deploying the active
// Tool Version. The active version still passes the same manifest/digest
// checks and serialized install transition as a first-time deployment.
func (s *Service) Upgrade(ctx context.Context,toolID,versionID,actorUserID string)(Deployment,error) {
	if !toolIDPattern.MatchString(toolID)||!toolIDPattern.MatchString(versionID)||!toolIDPattern.MatchString(actorUserID){return Deployment{},ErrToolNotDeployable}
	if err:=s.reconcileStale(ctx);err!=nil{return Deployment{},err}
	var previousInstalled bool
	err:=s.pool.QueryRow(ctx,`
		SELECT EXISTS(
			SELECT 1
			FROM tool_versions active
			JOIN tool_deployments previous ON previous.tool_id=active.tool_id
			WHERE active.id=$2 AND active.tool_id=$1 AND active.status='ACTIVE'
			  AND previous.tool_version_id<>active.id AND previous.status='INSTALLED'
		)
	`,toolID,versionID).Scan(&previousInstalled)
	if err!=nil{return Deployment{},fmt.Errorf("check previous Tool deployment before upgrade: %w",err)}
	if !previousInstalled{return Deployment{},ErrUpgradeNotAvailable}
	return s.Install(ctx,toolID,versionID,actorUserID)
}
