package skillruntime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/identity"
)

var (
	ErrSkillNotFound = errors.New("Skill not found")
	ErrSkillInvalid = errors.New("Skill document is invalid")
	ErrSkillConflict = errors.New("Skill name or version already exists")
	ErrSkillState = errors.New("Skill state transition is invalid")
	ErrProjectNotFound = errors.New("Project not found")
	ErrProjectForbidden = errors.New("Project Skill administration is forbidden")
	projectIDPattern = regexp.MustCompile("^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$")
)

type AdminItem struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Domain string `json:"domain"`
	Description string `json:"description"`
	SourceType string `json:"source_type"`
	TrustLevel string `json:"trust_level"`
	Status string `json:"status"`
	Version string `json:"version"`
	ValidatorStatus string `json:"validator_status"`
	ContentHash string `json:"content_hash"`
	ResourceCount int `json:"resource_count"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type ProjectSkillBinding struct {
 SkillID string `json:"skill_id"`
 Name string `json:"name"`
 Domain string `json:"domain"`
 GlobalStatus string `json:"global_status"`
 Version string `json:"version"`
 ContentHash string `json:"content_hash"`
 Enabled bool `json:"enabled"`
 BoundBy string `json:"bound_by,omitempty"`
 UpdatedAt *time.Time `json:"updated_at,omitempty"`
}

type Admin struct { pool *pgxpool.Pool; limits RegistryLimits }

// Limits returns the effective Operator-configured Skill Registry limits. Zero means unlimited.
func (a *Admin) Limits() RegistryLimits {
	if a == nil {
		return RegistryLimits{}
	}
	return a.limits
}

func NewAdmin(pool *pgxpool.Pool) (*Admin,error) {
	if pool == nil { return nil, errors.New("Skill administration requires PostgreSQL") }
	limits, err := RegistryLimitsFromEnvironment()
	if err != nil { return nil, err }
	return &Admin{pool:pool, limits:limits},nil
}

func (a *Admin) List(ctx context.Context) ([]AdminItem,error) {
	rows,err:=a.pool.Query(ctx,`
		SELECT s.id::text,s.name,s.domain,s.description,s.source_type,s.trust_level,s.status,
		       COALESCE(v.version,''),COALESCE(v.validator_status,''),COALESCE(v.content_hash,''),
		       COALESCE((SELECT COUNT(*) FROM skill_version_files file WHERE file.skill_version_id=v.id),0),
		       s.created_at,s.updated_at
		FROM skills s LEFT JOIN skill_versions v ON v.id=s.current_version_id
		ORDER BY s.domain,s.name
	`)
	if err!=nil{return nil,fmt.Errorf("list managed Skills: %w",err)}
	defer rows.Close()
	items:=make([]AdminItem,0)
	for rows.Next(){var item AdminItem
		if err:=rows.Scan(&item.ID,&item.Name,&item.Domain,&item.Description,&item.SourceType,&item.TrustLevel,&item.Status,&item.Version,&item.ValidatorStatus,&item.ContentHash,&item.ResourceCount,&item.CreatedAt,&item.UpdatedAt);err!=nil{return nil,fmt.Errorf("scan managed Skill: %w",err)}
		items=append(items,item)
	}
	if err:=rows.Err();err!=nil{return nil,fmt.Errorf("iterate managed Skills: %w",err)}
	return items,nil
}

// Import validates a complete SKILL.md document before persisting an immutable,
// content-addressed version. Imported guidance starts disabled until an operator
// explicitly activates it; Skill text never grants Tool or Policy permissions.
func (a *Admin) Import(ctx context.Context, raw []byte) (AdminItem, error) {
	skill, err := ParseSkillDocument(raw)
	if err != nil {
		return AdminItem{}, fmt.Errorf("%w: %v", ErrSkillInvalid, err)
	}
	return a.persistSkillVersion(ctx, skill, raw, contentHash(raw), map[string]any{
		"status": "VALID",
		"checks": []string{"front_matter", "domain", "capability", "size", "utf8"},
	}, nil)
}

// ImportArchive validates a complete package and atomically persists its
// immutable document and resources. Scripts are never executed.
func (a *Admin) ImportArchive(ctx context.Context, raw []byte) (AdminItem, error) {
	parsed, err := ParseSkillArchive(raw, a.limits)
	if err != nil {
		return AdminItem{}, fmt.Errorf("%w: %v", ErrSkillInvalid, err)
	}
	return a.persistSkillVersion(ctx, parsed.Skill, parsed.Document, parsed.PackageHash,
		parsed.ValidationReport, parsed.Resources)
}

func (a *Admin) persistSkillVersion(ctx context.Context, skill Skill, document []byte, packageHash string, validationReport map[string]any, resources []SkillArchiveResource) (AdminItem, error) {
	builtin, err := NewBuiltinRegistry()
	if err != nil { return AdminItem{}, err }
	if _, exists := builtin.skills[skill.Name]; exists { return AdminItem{}, ErrSkillConflict }
	versionID, err := identity.NewUUID()
	if err != nil { return AdminItem{}, err }
	manifest, err := json.Marshal(map[string]string{
		"name": skill.Name, "description": skill.Description, "domain": skill.Domain,
		"capability": skill.Capability, "version": skill.Version,
	})
	if err != nil { return AdminItem{}, err }
	reportJSON, err := json.Marshal(validationReport)
	if err != nil { return AdminItem{}, err }
	tx, err := a.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil { return AdminItem{}, fmt.Errorf("begin Skill import: %w", err) }
	defer func() { _ = tx.Rollback(ctx) }()

	var skillID, sourceType string
	err = tx.QueryRow(ctx, "SELECT id::text,source_type FROM skills WHERE name=$1 FOR UPDATE", skill.Name).Scan(&skillID, &sourceType)
	if errors.Is(err, pgx.ErrNoRows) {
		skillID, err = identity.NewUUID()
		if err != nil { return AdminItem{}, err }
		_, err = tx.Exec(ctx, "INSERT INTO skills(id,name,domain,description,source_type,trust_level,status) VALUES($1,$2,$3,$4,'USER_GLOBAL','T3','DISABLED')",
			skillID, skill.Name, skill.Domain, skill.Description)
		if err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "unique") { return AdminItem{}, ErrSkillConflict }
			return AdminItem{}, fmt.Errorf("create managed Skill: %w", err)
		}
	} else if err != nil {
		return AdminItem{}, fmt.Errorf("lock Skill name for version import: %w", err)
	} else if sourceType != "USER_GLOBAL" {
		return AdminItem{}, ErrSkillConflict
	}

	_, err = tx.Exec(ctx, "INSERT INTO skill_versions(id,skill_id,version,content_hash,manifest,directory_key,validator_status,validation_report,content) VALUES($1,$2,$3,$4,$5::jsonb,$6,'VALID',$7::jsonb,$8)",
		versionID, skillID, skill.Version, packageHash, string(manifest), "db://skill-version/"+versionID, string(reportJSON), document)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") { return AdminItem{}, ErrSkillConflict }
		return AdminItem{}, fmt.Errorf("persist immutable Skill version: %w", err)
	}
	for _, resource := range resources {
		fileID, idErr := identity.NewUUID()
		if idErr != nil { return AdminItem{}, idErr }
		_, err = tx.Exec(ctx, "INSERT INTO skill_version_files(id,skill_version_id,relative_path,resource_type,media_type,size_bytes,content_hash,content) VALUES($1,$2,$3,$4,$5,$6,$7,$8)",
			fileID, versionID, resource.RelativePath, resource.ResourceType, resource.MediaType,
			resource.SizeBytes, resource.ContentHash, resource.Content)
		if err != nil { return AdminItem{}, fmt.Errorf("persist Skill resource %q: %w", resource.RelativePath, err) }
	}
	_, err = tx.Exec(ctx, "UPDATE skills SET current_version_id=$2,domain=$3,description=$4,status='DISABLED',updated_at=NOW() WHERE id=$1",
		skillID, versionID, skill.Domain, skill.Description)
	if err != nil { return AdminItem{}, fmt.Errorf("set current Skill version: %w", err) }
	if err := tx.Commit(ctx); err != nil { return AdminItem{}, fmt.Errorf("commit Skill import: %w", err) }
	now := time.Now().UTC()
	return AdminItem{
		ID: skillID, Name: skill.Name, Domain: skill.Domain, Description: skill.Description,
		SourceType: "USER_GLOBAL", TrustLevel: "T3", Status: "DISABLED",
		Version: skill.Version, ValidatorStatus: "VALID", ContentHash: packageHash,
		ResourceCount: len(resources), CreatedAt: now, UpdatedAt: now,
	}, nil
}

func (a *Admin) SetEnabled(ctx context.Context,id string,enabled bool) error {
	status:="DISABLED";if enabled{status="ACTIVE"}
	tag,err:=a.pool.Exec(ctx,`UPDATE skills s SET status=$2,updated_at=NOW()
		WHERE s.id=$1 AND s.source_type <> 'BUILTIN'
		  AND EXISTS(SELECT 1 FROM skill_versions v WHERE v.id=s.current_version_id AND v.validator_status='VALID')`,id,status)
	if err!=nil{return fmt.Errorf("change managed Skill state: %w",err)}
	if tag.RowsAffected()==0 {
		var exists bool
		if err:=a.pool.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM skills WHERE id=$1)`,id).Scan(&exists);err!=nil{return err}
		if !exists{return ErrSkillNotFound}
		return ErrSkillState
	}
	return nil
}

// ParseSkillDocument exposes the exact same strict parser used for embedded Skills.
func ParseSkillDocument(raw []byte) (Skill,error) {
	limits, err := RegistryLimitsFromEnvironment()
	if err != nil { return Skill{}, err }
	return parseSkill("uploaded/SKILL.md", raw, limits.MaxSkillFileBytes)
}

func contentHash(raw []byte) string { sum:=sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

type AdminVersion struct {
	ID string `json:"id"`
	Version string `json:"version"`
	ValidatorStatus string `json:"validator_status"`
	ContentHash string `json:"content_hash"`
	ResourceCount int `json:"resource_count"`
	CreatedAt time.Time `json:"created_at"`
}

type AdminResource struct {
	RelativePath string `json:"relative_path"`
	ResourceType string `json:"resource_type"`
	MediaType string `json:"media_type"`
	SizeBytes int64 `json:"size_bytes"`
	ContentHash string `json:"content_hash"`
}

func (a *Admin) ListVersions(ctx context.Context,skillID string) ([]AdminVersion,error) {
	var exists bool
	if err:=a.pool.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM skills WHERE id=$1)`,skillID).Scan(&exists);err!=nil{return nil,err}
	if !exists{return nil,ErrSkillNotFound}
	rows,err:=a.pool.Query(ctx,`SELECT version.id::text,version.version,version.validator_status,version.content_hash,COALESCE((SELECT COUNT(*) FROM skill_version_files file WHERE file.skill_version_id=version.id),0),version.created_at FROM skill_versions version WHERE version.skill_id=$1 ORDER BY version.created_at DESC,version.version DESC`,skillID)
	if err!=nil{return nil,fmt.Errorf("list Skill versions: %w",err)}
	defer rows.Close()
	items:=make([]AdminVersion,0)
	for rows.Next(){var item AdminVersion
		if err:=rows.Scan(&item.ID,&item.Version,&item.ValidatorStatus,&item.ContentHash,&item.ResourceCount,&item.CreatedAt);err!=nil{return nil,fmt.Errorf("scan Skill version: %w",err)}
		items=append(items,item)
	}
	if err:=rows.Err();err!=nil{return nil,fmt.Errorf("iterate Skill versions: %w",err)}
	return items,nil
}


func (a *Admin) ListVersionResources(ctx context.Context, skillID, versionID string) ([]AdminResource, error) {
	var exists bool
	err := a.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM skill_versions v JOIN skills s ON s.id=v.skill_id WHERE s.id=$1 AND v.id=$2)", skillID, versionID).Scan(&exists)
	if err != nil { return nil, err }
	if !exists { return nil, ErrSkillNotFound }
	rows, err := a.pool.Query(ctx, "SELECT relative_path,resource_type,media_type,size_bytes,content_hash FROM skill_version_files WHERE skill_version_id=$1 ORDER BY relative_path", versionID)
	if err != nil { return nil, fmt.Errorf("list Skill version resources: %w", err) }
	defer rows.Close()
	items := make([]AdminResource, 0)
	for rows.Next() {
		var item AdminResource
		if err := rows.Scan(&item.RelativePath,&item.ResourceType,&item.MediaType,&item.SizeBytes,&item.ContentHash); err != nil {
			return nil, fmt.Errorf("scan Skill version resource: %w", err)
		}
		items = append(items,item)
	}
	if err := rows.Err(); err != nil { return nil, fmt.Errorf("iterate Skill version resources: %w", err) }
	return items,nil
}

// SetCurrentVersion rolls back or selects an immutable, validated version. Every
// version switch disables the Skill so an operator must explicitly re-enable it.
func (a *Admin) SetCurrentVersion(ctx context.Context,skillID,versionID string) error {
	tx,err:=a.pool.BeginTx(ctx,pgx.TxOptions{});if err!=nil{return err}
	defer func(){_ = tx.Rollback(ctx)}()
	var sourceType string
	err=tx.QueryRow(ctx,`SELECT source_type FROM skills WHERE id=$1 FOR UPDATE`,skillID).Scan(&sourceType)
	if errors.Is(err,pgx.ErrNoRows){return ErrSkillNotFound}
	if err!=nil{return fmt.Errorf("lock Skill for version switch: %w",err)}
	if sourceType!="USER_GLOBAL"{return ErrSkillState}
	var valid bool
	err=tx.QueryRow(ctx,`SELECT EXISTS(SELECT 1 FROM skill_versions WHERE id=$1 AND skill_id=$2 AND validator_status='VALID')`,versionID,skillID).Scan(&valid)
	if err!=nil{return err}
	if !valid{return ErrSkillState}
	if _,err:=tx.Exec(ctx,`UPDATE skills SET current_version_id=$2,status='DISABLED',updated_at=NOW() WHERE id=$1`,skillID,versionID);err!=nil{return fmt.Errorf("switch Skill current version: %w",err)}
	if err:=tx.Commit(ctx);err!=nil{return fmt.Errorf("commit Skill version switch: %w",err)}
	return nil
}


type AgentProfileAdminItem struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Domain string `json:"domain"`
	AllowedSkills []string `json:"allowed_skills"`
}

func (a *Admin) ListAgentProfiles(ctx context.Context) ([]AgentProfileAdminItem,error) {
	rows,err:=a.pool.Query(ctx,`SELECT id::text,name,domain,allowed_skills FROM agent_profiles WHERE project_id IS NULL AND is_dynamic=FALSE ORDER BY domain,name`)
	if err!=nil{return nil,fmt.Errorf("list base Agent Profiles: %w",err)}
	defer rows.Close()
	items:=make([]AgentProfileAdminItem,0)
	for rows.Next(){var item AgentProfileAdminItem;var raw []byte
		if err:=rows.Scan(&item.ID,&item.Name,&item.Domain,&raw);err!=nil{return nil,fmt.Errorf("scan Agent Profile Skill allowlist: %w",err)}
		if err:=json.Unmarshal(raw,&item.AllowedSkills);err!=nil{return nil,fmt.Errorf("decode Agent Profile Skill allowlist: %w",err)}
		items=append(items,item)
	}
	if err:=rows.Err();err!=nil{return nil,fmt.Errorf("iterate Agent Profiles: %w",err)}
	return items,nil
}

func (a *Admin) SetAgentProfileSkills(ctx context.Context,profileID string,names []string) error {
	if a.limits.MaxSkillsPerAgent > 0 && len(names) > a.limits.MaxSkillsPerAgent { return ErrSkillState }
	builtin,err:=NewBuiltinRegistry();if err!=nil{return err}
	available:=make(map[string]Skill,len(builtin.skills))
	for name,skill:=range builtin.skills{available[name]=skill}
	rows,err:=a.pool.Query(ctx,`SELECT s.name,s.domain,v.content FROM skills s JOIN skill_versions v ON v.id=s.current_version_id WHERE s.source_type='USER_GLOBAL' AND s.status='ACTIVE' AND v.validator_status='VALID'`)
	if err!=nil{return fmt.Errorf("load active Skill allowlist candidates: %w",err)}
	for rows.Next(){var name,domain string;var raw []byte
		if err:=rows.Scan(&name,&domain,&raw);err!=nil{rows.Close();return err}
		skill,parseErr:=parseSkill("postgres://managed-skill/"+name,raw,a.limits.MaxSkillFileBytes)
		if parseErr!=nil{rows.Close();return fmt.Errorf("validate active Skill %q: %w",name,parseErr)}
		if skill.Name!=name||skill.Domain!=strings.ToUpper(domain){rows.Close();return fmt.Errorf("managed Skill %q metadata mismatch",name)}
		available[name]=skill
	}
	if err:=rows.Err();err!=nil{rows.Close();return err};rows.Close()
	normalized:=make([]string,0,len(names));seen:=make(map[string]struct{},len(names))
	for _,name:=range names{name=strings.TrimSpace(name);if name==""{return ErrSkillState};if _,ok:=seen[name];ok{return ErrSkillState};seen[name]=struct{}{};normalized=append(normalized,name)}
	tx,err:=a.pool.BeginTx(ctx,pgx.TxOptions{});if err!=nil{return err}
	defer func(){_ = tx.Rollback(ctx)}()
	var domain string
	var requestedRaw []byte
	err=tx.QueryRow(ctx,`SELECT domain,requested_capabilities FROM agent_profiles WHERE id=$1 AND project_id IS NULL AND is_dynamic=FALSE FOR UPDATE`,profileID).Scan(&domain,&requestedRaw)
	if errors.Is(err,pgx.ErrNoRows){return ErrSkillNotFound};if err!=nil{return err}
	domain=strings.ToUpper(domain)
	var requested []string
	if err:=json.Unmarshal(requestedRaw,&requested);err!=nil{return fmt.Errorf("decode Agent Profile requested Capabilities: %w",err)}
	requestedSet:=make(map[string]struct{},len(requested));for _,capability:=range requested{requestedSet[capability]=struct{}{}}
	for _,name:=range normalized{skill,ok:=available[name];if !ok{return fmt.Errorf("%w: unknown or disabled Skill %q",ErrSkillState,name)};if skill.Domain!="GENERAL"&&skill.Domain!=domain{return fmt.Errorf("%w: Skill %q domain %s does not match profile %s",ErrSkillState,name,skill.Domain,domain)};if _,ok:=requestedSet[skill.Capability];!ok{return fmt.Errorf("%w: Skill %q requires Capability %q not requested by Profile",ErrSkillState,name,skill.Capability)}}
	raw,err:=json.Marshal(normalized);if err!=nil{return err}
	if _,err:=tx.Exec(ctx,`UPDATE agent_profiles SET allowed_skills=$2::jsonb,updated_at=NOW() WHERE id=$1`,profileID,string(raw));err!=nil{return fmt.Errorf("update Agent Profile Skill allowlist: %w",err)}
	if err:=tx.Commit(ctx);err!=nil{return fmt.Errorf("commit Agent Profile Skill allowlist: %w",err)}
	return nil
}

func (a *Admin) ListProjectBindings(ctx context.Context, projectID string) ([]ProjectSkillBinding, error) {
	if !projectIDPattern.MatchString(projectID) {
		return nil, ErrProjectNotFound
	}
	var exists bool
	if err := a.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM projects WHERE id=$1)", projectID).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrProjectNotFound
	}
	rows, err := a.pool.Query(ctx, `
		SELECT s.id::text, s.name, s.domain, s.status,
		       COALESCE(bound_version.version, current_version.version, ''),
		       COALESCE(bound_version.content_hash, current_version.content_hash, ''),
		       COALESCE(binding.enabled, FALSE), COALESCE(binding.bound_by::text, ''),
		       binding.updated_at
		FROM skills s
		LEFT JOIN skill_versions current_version ON current_version.id=s.current_version_id
		LEFT JOIN project_skill_bindings binding
		       ON binding.skill_id=s.id AND binding.project_id=$1
		LEFT JOIN skill_versions bound_version ON bound_version.id=binding.skill_version_id
		WHERE s.source_type='USER_GLOBAL'
		ORDER BY s.domain,s.name
	`, projectID)
	if err != nil {
		return nil, fmt.Errorf("list Project Skill bindings: %w", err)
	}
	defer rows.Close()
	items := make([]ProjectSkillBinding, 0)
	for rows.Next() {
		var item ProjectSkillBinding
		if err := rows.Scan(&item.SkillID, &item.Name, &item.Domain, &item.GlobalStatus,
			&item.Version, &item.ContentHash, &item.Enabled, &item.BoundBy, &item.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan Project Skill binding: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Project Skill bindings: %w", err)
	}
	return items, nil
}

func (a *Admin) SetProjectBinding(ctx context.Context, projectID, skillID, actorUserID string, enabled bool) error {
	if !projectIDPattern.MatchString(projectID) {
		return ErrProjectNotFound
	}
	if !projectIDPattern.MatchString(skillID) || !projectIDPattern.MatchString(actorUserID) {
		return ErrSkillState
	}
	tx, err := a.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM projects WHERE id=$1)", projectID).Scan(&exists)
	if err != nil {
		return fmt.Errorf("check Project for Skill binding: %w", err)
	}
	if !exists {
		return ErrProjectNotFound
	}
	var canManage bool
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM projects p
			WHERE p.id=$2 AND (
				EXISTS (
					SELECT 1 FROM workspace_members wm
					JOIN role_permissions rp ON rp.role_id=wm.role_id
					JOIN permissions permission ON permission.id=rp.permission_id
					WHERE wm.workspace_id=p.workspace_id AND wm.user_id=$1
					  AND wm.status='ACTIVE' AND permission.permission_key='project.manage'
				)
				OR EXISTS (
					SELECT 1 FROM project_members pm
					JOIN role_permissions rp ON rp.role_id=pm.role_id
					JOIN permissions permission ON permission.id=rp.permission_id
					WHERE pm.project_id=p.id AND pm.user_id=$1
					  AND pm.status='ACTIVE' AND permission.permission_key='project.manage'
				)
			)
		)
	`, actorUserID, projectID).Scan(&canManage)
	if err != nil {
		return fmt.Errorf("verify Project Skill management permission: %w", err)
	}
	if !canManage {
		return ErrProjectForbidden
	}

	var sourceType, status, validatorStatus, currentVersionID string
	err = tx.QueryRow(ctx, `
		SELECT s.source_type, s.status, COALESCE(v.validator_status, ''),
		       COALESCE(s.current_version_id::text, '')
		FROM skills s
		LEFT JOIN skill_versions v ON v.id=s.current_version_id
		WHERE s.id=$1
		FOR UPDATE OF s
	`, skillID).Scan(&sourceType, &status, &validatorStatus, &currentVersionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrSkillNotFound
	}
	if err != nil {
		return fmt.Errorf("lock Skill for Project binding: %w", err)
	}
	if sourceType != "USER_GLOBAL" {
		return ErrSkillState
	}
	if currentVersionID == "" {
		return ErrSkillState
	}
	if enabled && (status != "ACTIVE" || validatorStatus != "VALID") {
		return ErrSkillState
	}
	bindingID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO project_skill_bindings (
			id, project_id, skill_id, skill_version_id, binding_type, enabled, bound_by
		) VALUES ($1, $2, $3, $4, 'ENABLED', $5, $6)
		ON CONFLICT (project_id, skill_id) DO UPDATE
		SET skill_version_id = CASE
		        WHEN EXCLUDED.enabled THEN EXCLUDED.skill_version_id
		        ELSE project_skill_bindings.skill_version_id
		    END,
		    binding_type='ENABLED',
		    enabled=EXCLUDED.enabled,
		    bound_by=EXCLUDED.bound_by,
		    updated_at=NOW()
	`, bindingID, projectID, skillID, currentVersionID, enabled, actorUserID)
	if err != nil {
		return fmt.Errorf("persist Project Skill binding: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Project Skill binding: %w", err)
	}
	return nil
}
