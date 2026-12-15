//go:build integration

package tooldeployment

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/dockerexec"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/migrations"
)

const testActorID = "10000000-0000-4000-8000-000000000099"

type deploymentExecutorFake struct {
	mu sync.Mutex
	installCalls []string
	uninstallCalls []string
	installResult dockerexec.ToolDeploymentResult
	healthcheckCalls []string
	healthcheckErr error
	healthcheckStarted chan struct{}
	healthcheckRelease chan struct{}
	installErr error
	uninstallErr error
	installStarted chan struct{}
	installRelease chan struct{}
	installCancel context.CancelFunc
}

func (f *deploymentExecutorFake) Install(ctx context.Context,key,version string)(dockerexec.ToolDeploymentResult,error) {
	f.mu.Lock()
	f.installCalls=append(f.installCalls,key+"@"+version)
	started,release:=f.installStarted,f.installRelease
	result,err:=f.installResult,f.installErr
	cancelInstall:=f.installCancel
	f.mu.Unlock()
	if started!=nil { select { case started<-struct{}{}: default: } }
	if release!=nil { select { case <-release: case <-ctx.Done(): return dockerexec.ToolDeploymentResult{},ctx.Err() } }
	if cancelInstall!=nil { cancelInstall(); return dockerexec.ToolDeploymentResult{},context.Canceled }
	return result,err
}
func (f *deploymentExecutorFake) Healthcheck(ctx context.Context, key, version string) (dockerexec.ToolDeploymentResult, error) {
	f.mu.Lock()
	f.healthcheckCalls = append(f.healthcheckCalls, key+"@"+version)
	started, release := f.healthcheckStarted, f.healthcheckRelease
	result, operationErr := f.installResult, f.healthcheckErr
	f.mu.Unlock()
	if started != nil { select { case started <- struct{}{}: default: } }
	if release != nil { select { case <-release: case <-ctx.Done(): return dockerexec.ToolDeploymentResult{}, ctx.Err() } }
	return result, operationErr
}

func (f *deploymentExecutorFake) Uninstall(_ context.Context,key,version string)error {
	f.mu.Lock();defer f.mu.Unlock()
	f.uninstallCalls=append(f.uninstallCalls,key+"@"+version)
	return f.uninstallErr
}

type deploymentFixture struct {
	pool *pgxpool.Pool
	service *Service
	executor *deploymentExecutorFake
	toolID,oldVersionID,newVersionID string
	oldDigest,newDigest string
}

func newDeploymentFixture(t *testing.T)(*deploymentFixture) {
	t.Helper()
	databaseURL:=os.Getenv("GQ_TEST_DATABASE_URL")
	if databaseURL=="" { t.Skip("GQ_TEST_DATABASE_URL is not configured") }
	ctx,cancel:=context.WithTimeout(context.Background(),45*time.Second)
	defer cancel()
	adminPool,err:=pgxpool.New(ctx,databaseURL);if err!=nil{t.Fatalf("open PostgreSQL admin pool: %v",err)}
	t.Cleanup(func(){adminPool.Close()})
	schema:=fmt.Sprintf("gq_tool_deploy_%d",time.Now().UnixNano())
	if _,err:=adminPool.Exec(ctx,"CREATE SCHEMA "+pgxIdentifier(schema));err!=nil{t.Fatalf("create schema: %v",err)}
	t.Cleanup(func(){cleanup,stop:=context.WithTimeout(context.Background(),5*time.Second);defer stop();_,_=adminPool.Exec(cleanup,"DROP SCHEMA "+pgxIdentifier(schema)+" CASCADE")})
	cfg,err:=pgxpool.ParseConfig(databaseURL);if err!=nil{t.Fatal(err)}
	cfg.ConnConfig.RuntimeParams["search_path"]=schema
	cfg.MaxConns=8
	pool,err:=pgxpool.NewWithConfig(ctx,cfg);if err!=nil{t.Fatalf("create schema pool: %v",err)}
	t.Cleanup(pool.Close)
	if err:=migrate.Run(ctx,pool,migrations.Files);err!=nil{t.Fatalf("apply migrations: %v",err)}
	f:=&deploymentFixture{
		pool:pool,toolID:"20000000-0000-4000-8000-000000000001",
		oldVersionID:"20000000-0000-4000-8000-000000000002",
		newVersionID:"20000000-0000-4000-8000-000000000003",
		oldDigest:"sha256:"+strings.Repeat("a",64),
		newDigest:"sha256:"+strings.Repeat("b",64),
		executor:&deploymentExecutorFake{},
	}
	if _,err:=pool.Exec(ctx,`
		INSERT INTO tools(id,tool_key,name,description,category,enabled)
		VALUES($1,'integration.managed.tool','Integration Managed Tool','deployment service test','GENERAL',TRUE)
	`,f.toolID);err!=nil{t.Fatalf("insert Tool fixture: %v",err)}
	for _,version:=range []struct{id,number,digest,status string}{
		{f.oldVersionID,"1.0.0",f.oldDigest,"ACTIVE"},
		{f.newVersionID,"2.0.0",f.newDigest,"DISABLED"},
	}{
		if _,err:=pool.Exec(ctx,`
			INSERT INTO tool_versions(
				id,tool_id,version,image_reference,image_digest,input_schema,output_schema,
				effect_class,risk_class,max_duration_seconds,max_output_bytes,resource_profile,status
			) VALUES($1,$2,$3,$4,$5,'{}'::jsonb,'{}'::jsonb,'READ_ONLY','R0',30,4096,'{}'::jsonb,$6)
		`,version.id,f.toolID,version.number,"builtin://integration-test",version.digest,version.status);err!=nil{t.Fatalf("insert Tool Version %s: %v",version.number,err)}
	}
	f.executor.installResult=dockerexec.ToolDeploymentResult{
		ToolKey:"integration.managed.tool",Version:"1.0.0",ImageDigest:f.oldDigest,
		ImageVerified:true,Healthy:true,CompletedAt:time.Now().UTC(),
	}
	service,err:=New(pool,f.executor);if err!=nil{t.Fatal(err)}
	service.policies["integration.managed.tool@1.0.0"]=dockerexec.ToolDeploymentPolicy{
		ToolKey:"integration.managed.tool",Version:"1.0.0",ImageDigest:f.oldDigest,
	}
	service.policies["integration.managed.tool@2.0.0"]=dockerexec.ToolDeploymentPolicy{
		ToolKey:"integration.managed.tool",Version:"2.0.0",ImageDigest:f.newDigest,
	}
	f.service=service
	return f
}

func pgxIdentifier(value string)string {
	// Schema names are generated only from a fixed prefix and decimal timestamp.
	return "\"" + strings.ReplaceAll(value,"\"","") + "\""
}

func (f *deploymentFixture) setNewVersionActive(t *testing.T) {
	t.Helper()
	ctx:=context.Background()
	if _,err:=f.pool.Exec(ctx,`UPDATE tool_versions SET status='RETIRED' WHERE id=$1`,f.oldVersionID);err!=nil{t.Fatal(err)}
	if _,err:=f.pool.Exec(ctx,`UPDATE tool_versions SET status='ACTIVE' WHERE id=$1`,f.newVersionID);err!=nil{t.Fatal(err)}
	f.executor.mu.Lock()
	f.executor.installResult=dockerexec.ToolDeploymentResult{
		ToolKey:"integration.managed.tool",Version:"2.0.0",ImageDigest:f.newDigest,
		ImageVerified:true,Healthy:true,CompletedAt:time.Now().UTC(),
	}
	f.executor.mu.Unlock()
}

func (f *deploymentFixture) status(t *testing.T,versionID string)string {
	t.Helper()
	var status string
	if err:=f.pool.QueryRow(context.Background(),`SELECT status FROM tool_deployments WHERE tool_version_id=$1`,versionID).Scan(&status);err!=nil{t.Fatal(err)}
	return status
}

func (f *deploymentFixture) eventCount(t *testing.T,versionID string)int {
	t.Helper()
	var count int
	if err:=f.pool.QueryRow(context.Background(),`SELECT count(*) FROM tool_deployment_events e JOIN tool_deployments d ON d.id=e.deployment_id WHERE d.tool_version_id=$1`,versionID).Scan(&count);err!=nil{t.Fatal(err)}
	return count
}

func TestDeploymentServiceInstallUpgradeHealthcheckAndUninstall(t *testing.T) {
	f:=newDeploymentFixture(t)
	ctx:=context.Background()
	installed,err:=f.service.Install(ctx,f.toolID,f.oldVersionID,testActorID)
	if err!=nil{t.Fatalf("Install old Tool Version: %v",err)}
	if installed.Status!="INSTALLED"||f.status(t,f.oldVersionID)!="INSTALLED"||f.eventCount(t,f.oldVersionID)!=2{
		t.Fatalf("installation state/events mismatch: deployment=%+v events=%d",installed,f.eventCount(t,f.oldVersionID))
	}
	health,err:=f.service.Healthcheck(ctx,f.toolID,f.oldVersionID,testActorID)
	if err!=nil{t.Fatalf("Healthcheck installed Tool Version: %v",err)}
	if health.Status!="INSTALLED"||f.eventCount(t,f.oldVersionID)!=4{t.Fatalf("healthcheck did not persist a new verified run: %+v",health)}
	f.executor.mu.Lock(); healthCalls:=len(f.executor.healthcheckCalls); installCalls:=len(f.executor.installCalls); f.executor.mu.Unlock()
	if healthCalls!=1||installCalls!=1{t.Fatalf("healthcheck must use dedicated Executor call: health=%d install=%d",healthCalls,installCalls)}
	f.setNewVersionActive(t)
	upgraded,err:=f.service.Upgrade(ctx,f.toolID,f.newVersionID,testActorID)
	if err!=nil{t.Fatalf("Upgrade Tool Version: %v",err)}
	if upgraded.Status!="INSTALLED"||f.status(t,f.oldVersionID)!="INSTALLED"||f.status(t,f.newVersionID)!="INSTALLED"{
		t.Fatalf("side-by-side upgrade state mismatch: new=%+v old=%s",upgraded,f.status(t,f.oldVersionID))
	}
	uninstalled,err:=f.service.Uninstall(ctx,f.toolID,f.oldVersionID,testActorID)
	if err!=nil{t.Fatalf("Uninstall previous Tool Version: %v",err)}
	if uninstalled.Status!="UNINSTALLED"||f.status(t,f.oldVersionID)!="UNINSTALLED"||f.status(t,f.newVersionID)!="INSTALLED"{
		t.Fatalf("uninstall state mismatch: old=%+v new=%s",uninstalled,f.status(t,f.newVersionID))
	}
	if f.eventCount(t,f.oldVersionID)!=6{t.Fatalf("old version event history count=%d, want 6",f.eventCount(t,f.oldVersionID))}
}

func TestDeploymentServicePersistsExecutorFailureAndRejectsMismatchedManifestEvidence(t *testing.T) {
	f:=newDeploymentFixture(t)
	ctx:=context.Background()
	f.executor.installErr=errors.New("injected healthcheck failure")
	_,err:=f.service.Install(ctx,f.toolID,f.oldVersionID,testActorID)
	if err==nil||f.status(t,f.oldVersionID)!="FAILED"{t.Fatalf("executor failure was not persisted: err=%v state=%s",err,f.status(t,f.oldVersionID))}
	var details string
	if err:=f.pool.QueryRow(ctx,`SELECT details->>'error' FROM tool_deployment_events e JOIN tool_deployments d ON d.id=e.deployment_id WHERE d.tool_version_id=$1 ORDER BY e.created_at DESC LIMIT 1`,f.oldVersionID).Scan(&details);err!=nil{t.Fatal(err)}
	if details!="injected healthcheck failure"{t.Fatalf("failure event detail=%q",details)}
	f.executor.installErr=nil
	f.executor.installResult.ImageDigest="sha256:"+strings.Repeat("c",64)
	_,err=f.service.Install(ctx,f.toolID,f.oldVersionID,testActorID)
	if err==nil||!strings.Contains(err.Error(),"does not match")||f.status(t,f.oldVersionID)!="FAILED"{
		t.Fatalf("mismatched Executor manifest evidence was accepted or not persisted: err=%v status=%s",err,f.status(t,f.oldVersionID))
	}
}

func TestDeploymentServiceHealthcheckFailurePersistsDedicatedEvent(t *testing.T) {
	f:=newDeploymentFixture(t)
	ctx:=context.Background()
	if _,err:=f.service.Install(ctx,f.toolID,f.oldVersionID,testActorID);err!=nil{t.Fatal(err)}
	f.executor.mu.Lock();f.executor.healthcheckErr=errors.New("local image missing");f.executor.mu.Unlock()
	_,err:=f.service.Healthcheck(ctx,f.toolID,f.oldVersionID,testActorID)
	if err==nil||f.status(t,f.oldVersionID)!="FAILED"{t.Fatalf("healthcheck failure not persisted: err=%v status=%s",err,f.status(t,f.oldVersionID))}
	f.executor.mu.Lock();defer f.executor.mu.Unlock()
	if len(f.executor.installCalls)!=1||len(f.executor.healthcheckCalls)!=1{t.Fatalf("healthcheck called wrong Executor operation: installs=%v healthchecks=%v",f.executor.installCalls,f.executor.healthcheckCalls)}
	var eventType string
	if err:=f.pool.QueryRow(ctx,`SELECT event_type FROM tool_deployment_events e JOIN tool_deployments d ON d.id=e.deployment_id WHERE d.tool_version_id=$1 ORDER BY e.created_at DESC,e.id DESC LIMIT 1`,f.oldVersionID).Scan(&eventType);err!=nil{t.Fatal(err)}
	if eventType!="HEALTHCHECK_FAILED"{t.Fatalf("latest deployment event=%q, want HEALTHCHECK_FAILED",eventType)}
}

func TestDeploymentServiceHealthcheckRequiresInstalledStateAndUpgradeRequiresOldInstall(t *testing.T) {
	f:=newDeploymentFixture(t)
	_,err:=f.service.Healthcheck(context.Background(),f.toolID,f.oldVersionID,testActorID)
	if !errors.Is(err,ErrHealthcheckUnavailable){t.Fatalf("healthcheck without an installed deployment error=%v",err)}
	f.setNewVersionActive(t)
	if _,err:=f.service.Upgrade(context.Background(),f.toolID,f.newVersionID,testActorID);!errors.Is(err,ErrUpgradeNotAvailable){
		t.Fatalf("upgrade without a prior installed version error=%v",err)
	}
}

func TestDeploymentServiceSerializesConcurrentInstallAndPersistsFailureAfterCancellation(t *testing.T) {
	f:=newDeploymentFixture(t)
	f.executor.installStarted=make(chan struct{},1)
	f.executor.installRelease=make(chan struct{})
	firstDone:=make(chan error,1)
	go func(){_,err:=f.service.Install(context.Background(),f.toolID,f.oldVersionID,testActorID);firstDone<-err}()
	select{case <-f.executor.installStarted:case <-time.After(5*time.Second):t.Fatal("first install did not reach the Executor")}
	if _,err:=f.service.Install(context.Background(),f.toolID,f.oldVersionID,testActorID);!errors.Is(err,ErrDeploymentBusy){
		t.Fatalf("concurrent install error=%v, want ErrDeploymentBusy",err)
	}
	close(f.executor.installRelease)
	if err:=<-firstDone;err!=nil{t.Fatalf("first install failed: %v",err)}
	if f.status(t,f.oldVersionID)!="INSTALLED"{t.Fatalf("serialized install state=%s",f.status(t,f.oldVersionID))}

	f.executor.installStarted=nil
	f.executor.installRelease=nil
	f.executor.installErr=nil
	ctx,cancel:=context.WithCancel(context.Background())
	f.executor.installResult=dockerexec.ToolDeploymentResult{}
	f.executor.installErr=nil
	f.executor.installCancel=cancel
	_,err:=f.service.Install(ctx,f.toolID,f.oldVersionID,testActorID)
	cancel()
	f.executor.mu.Lock()
	f.executor.installCancel=nil
	f.executor.mu.Unlock()
	if err==nil||f.status(t,f.oldVersionID)!="FAILED"{t.Fatalf("cancelled request did not persist terminal failure: err=%v status=%s",err,f.status(t,f.oldVersionID))}
}

func TestDeploymentServiceSerializesHealthcheckAgainstInstallAndUninstall(t *testing.T) {
	f:=newDeploymentFixture(t)
	ctx:=context.Background()
	if _,err:=f.service.Install(ctx,f.toolID,f.oldVersionID,testActorID);err!=nil{t.Fatal(err)}
	f.executor.healthcheckStarted=make(chan struct{},1)
	f.executor.healthcheckRelease=make(chan struct{})
	healthDone:=make(chan error,1)
	go func(){_,err:=f.service.Healthcheck(context.Background(),f.toolID,f.oldVersionID,testActorID);healthDone<-err}()
	select{case <-f.executor.healthcheckStarted:case <-time.After(5*time.Second):t.Fatal("healthcheck did not reach Executor")}
	if _,err:=f.service.Install(ctx,f.toolID,f.oldVersionID,testActorID);!errors.Is(err,ErrDeploymentBusy){t.Fatalf("concurrent install error=%v, want busy",err)}
	if _,err:=f.service.Uninstall(ctx,f.toolID,f.oldVersionID,testActorID);!errors.Is(err,ErrDeploymentBusy){t.Fatalf("concurrent uninstall error=%v, want busy",err)}
	close(f.executor.healthcheckRelease)
	if err:=<-healthDone;err!=nil{t.Fatalf("healthcheck operation failed: %v",err)}
	if f.status(t,f.oldVersionID)!="INSTALLED"{t.Fatalf("deployment status after healthcheck=%s, want INSTALLED",f.status(t,f.oldVersionID))}
}

func TestDeploymentServiceReconcilesAbandonedLifecycleOperations(t *testing.T) {
	f:=newDeploymentFixture(t)
	ctx:=context.Background()
	if _,err:=f.pool.Exec(ctx,`
		INSERT INTO tool_deployments(tool_id,tool_version_id,status,image_digest,updated_at)
		VALUES($1,$2,'UNINSTALLING',$3,NOW()-INTERVAL '10 minutes'),
		      ($1,$4,'HEALTHCHECKING',$5,NOW()-INTERVAL '10 minutes')
	`,f.toolID,f.oldVersionID,f.oldDigest,f.newVersionID,f.newDigest);err!=nil{t.Fatal(err)}
	if _,err:=f.service.List(ctx);err!=nil{t.Fatalf("List stale deployment state: %v",err)}
	if f.status(t,f.oldVersionID)!="FAILED"{t.Fatalf("stale UNINSTALLING deployment was not reconciled: %s",f.status(t,f.oldVersionID))}
	if f.status(t,f.newVersionID)!="FAILED"{t.Fatalf("stale HEALTHCHECKING deployment was not reconciled: %s",f.status(t,f.newVersionID))}
	if f.eventCount(t,f.oldVersionID)!=1{t.Fatalf("stale uninstall event count=%d, want 1",f.eventCount(t,f.oldVersionID))}
	if f.eventCount(t,f.newVersionID)!=1{t.Fatalf("stale healthcheck event count=%d, want 1",f.eventCount(t,f.newVersionID))}
	var uninstallEvent, healthcheckEvent string
	if err:=f.pool.QueryRow(ctx,`SELECT event_type FROM tool_deployment_events e JOIN tool_deployments d ON d.id=e.deployment_id WHERE d.tool_version_id=$1`,f.oldVersionID).Scan(&uninstallEvent);err!=nil{t.Fatal(err)}
	if err:=f.pool.QueryRow(ctx,`SELECT event_type FROM tool_deployment_events e JOIN tool_deployments d ON d.id=e.deployment_id WHERE d.tool_version_id=$1`,f.newVersionID).Scan(&healthcheckEvent);err!=nil{t.Fatal(err)}
	if uninstallEvent!="UNINSTALL_FAILED"||healthcheckEvent!="HEALTHCHECK_FAILED"{t.Fatalf("stale operation events were misclassified: uninstall=%s healthcheck=%s",uninstallEvent,healthcheckEvent)}
}


func TestDeploymentServiceFencesLateCompletionAfterStaleOperationRecovery(t *testing.T) {
	f:=newDeploymentFixture(t)
	f.executor.installStarted=make(chan struct{},2)
	f.executor.installRelease=make(chan struct{})
	firstDone:=make(chan error,1)
	go func(){_,err:=f.service.Install(context.Background(),f.toolID,f.oldVersionID,testActorID);firstDone<-err}()
	select{case <-f.executor.installStarted:case <-time.After(5*time.Second):t.Fatal("first install did not reach Executor")}
	if _,err:=f.pool.Exec(context.Background(),"UPDATE tool_deployments SET updated_at=NOW()-INTERVAL '10 minutes' WHERE tool_version_id=$1",f.oldVersionID);err!=nil{t.Fatal(err)}
	if _,err:=f.service.List(context.Background());err!=nil{t.Fatalf("reconcile abandoned install: %v",err)}
	if f.status(t,f.oldVersionID)!="FAILED"{t.Fatalf("stale install status=%s, want FAILED",f.status(t,f.oldVersionID))}
	secondDone:=make(chan error,1)
	go func(){_,err:=f.service.Install(context.Background(),f.toolID,f.oldVersionID,testActorID);secondDone<-err}()
	select{case <-f.executor.installStarted:case <-time.After(5*time.Second):t.Fatal("replacement install did not reach Executor")}
	close(f.executor.installRelease)
	firstErr,secondErr:=<-firstDone,<-secondDone
	if !errors.Is(firstErr,ErrDeploymentSuperseded){t.Fatalf("late first operation error=%v, want ErrDeploymentSuperseded",firstErr)}
	if secondErr!=nil{t.Fatalf("replacement operation failed: %v",secondErr)}
	if got:=f.status(t,f.oldVersionID);got!="INSTALLED"{t.Fatalf("replacement deployment state=%s, want INSTALLED",got)}
	if got:=f.eventCount(t,f.oldVersionID);got!=4{t.Fatalf("deployment event count=%d, want 4",got)}
}
