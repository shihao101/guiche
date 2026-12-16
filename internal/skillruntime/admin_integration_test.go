//go:build integration

package skillruntime

import (
	"encoding/json"
	"context"
	"errors"
	"strings"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/migrations"
)

func TestPostgres18ManagedSkillImportReviewAndLifecycle(t *testing.T) {
	databaseURL:=os.Getenv("GQ_TEST_DATABASE_URL")
	if databaseURL=="" { t.Skip("GQ_TEST_DATABASE_URL is not configured") }
	ctx,cancel:=context.WithTimeout(context.Background(),90*time.Second);defer cancel()
	adminPool,err:=pgxpool.New(ctx,databaseURL);if err!=nil{t.Fatal(err)};defer adminPool.Close()
	schema:=fmt.Sprintf("gq_skill_admin_%d",time.Now().UnixNano());quoted:=pgx.Identifier{schema}.Sanitize()
	if _,err:=adminPool.Exec(ctx,"CREATE SCHEMA "+quoted);err!=nil{t.Fatal(err)}
	defer func(){cleanup,cancel:=context.WithTimeout(context.Background(),5*time.Second);defer cancel();_,_=adminPool.Exec(cleanup,"DROP SCHEMA "+quoted+" CASCADE")}()
	cfg,err:=pgxpool.ParseConfig(databaseURL);if err!=nil{t.Fatal(err)}
	cfg.ConnConfig.RuntimeParams["search_path"]=schema
	pool,err:=pgxpool.NewWithConfig(ctx,cfg);if err!=nil{t.Fatal(err)};defer pool.Close()
	if err:=migrate.Run(ctx,pool,migrations.Files);err!=nil{t.Fatalf("apply migrations: %v",err)}
	const userID = "10000000-0000-4000-8000-000000000011"
	const workspaceID = "20000000-0000-4000-8000-000000000011"
	const projectID = "30000000-0000-4000-8000-000000000011"
	_,err=pool.Exec(ctx,"INSERT INTO user_accounts(id,username,password_hash) VALUES($1,'skill-admin-integration','test-hash')",userID)
	if err!=nil{t.Fatalf("insert Skill admin test user: %v",err)}
	_,err=pool.Exec(ctx,"INSERT INTO workspaces(id,name) VALUES($1,'skill-admin-workspace')",workspaceID)
	if err!=nil{t.Fatalf("insert Skill admin test workspace: %v",err)}
	_,err=pool.Exec(ctx,"INSERT INTO projects(id,workspace_id,name,storage_key) VALUES($1,$2,'skill-admin-project','projects/skill-admin-integration')",projectID,workspaceID)
	if err!=nil{t.Fatalf("insert Skill admin test project: %v",err)}
	_,err=pool.Exec(ctx,"INSERT INTO workspace_members(id,workspace_id,user_id,role_id) VALUES($1,$2,$3,$4)",
		"40000000-0000-4000-8000-000000000011",workspaceID,userID,"92000000-0000-4000-8000-000000000006")
	if err!=nil{t.Fatalf("grant Skill admin workspace-owner permission: %v",err)}
	admin,err:=NewAdmin(pool);if err!=nil{t.Fatal(err)}
	document:=[]byte("---\nname: custom-web-review\ndescription: Review authorized web evidence and coverage gaps.\ndomain: WEB\ncapability: web.passive_surface_review\nversion: 1.0.0\n---\n\n# Review\n\nUse only authorized evidence.\n")
	item,err:=admin.Import(ctx,document);if err!=nil{t.Fatalf("import valid Skill: %v",err)}
	if item.Status!="DISABLED" || item.ValidatorStatus!="VALID" || len(item.ContentHash)!=64 {t.Fatalf("import result=%+v; expected validated but disabled immutable version",item)}
	items,err:=admin.List(ctx);if err!=nil{t.Fatal(err)}
	if len(items)!=1 || items[0].ID!=item.ID {t.Fatalf("managed Skill list=%+v",items)}
	if err:=admin.SetEnabled(ctx,item.ID,true);err!=nil{t.Fatalf("activate reviewed Skill: %v",err)}
	items,err=admin.List(ctx);if err!=nil{t.Fatal(err)}
	if items[0].Status!="ACTIVE" {t.Fatalf("Skill status=%s, want ACTIVE",items[0].Status)}
	if err:=admin.SetEnabled(ctx,item.ID,false);err!=nil{t.Fatalf("disable Skill: %v",err)}
	if _,err:=admin.Import(ctx,document);!errors.Is(err,ErrSkillConflict){t.Fatalf("duplicate Skill import error=%v, want ErrSkillConflict",err)}
	versionTwo:=[]byte("---\nname: custom-web-review\ndescription: Review authorized web evidence and coverage gaps.\ndomain: WEB\ncapability: web.passive_surface_review\nversion: 1.0.1\n---\n\n# Review v2\n\nUse only authorized evidence and identify missing coverage.\n")
	updated,err:=admin.Import(ctx,versionTwo);if err!=nil{t.Fatalf("import immutable Skill version upgrade: %v",err)}
	if updated.ID!=item.ID||updated.Version!="1.0.1"||updated.Status!="DISABLED"{t.Fatalf("Skill upgrade result=%+v; expected same Skill ID, v1.0.1 and disabled",updated)}
	versions,err:=admin.ListVersions(ctx,item.ID);if err!=nil{t.Fatal(err)}
	if len(versions)!=2{t.Fatalf("Skill version history count=%d, want 2",len(versions))}
	if err:=admin.SetCurrentVersion(ctx,item.ID,versions[1].ID);err!=nil{t.Fatalf("rollback to previous valid version: %v",err)}
	items,err=admin.List(ctx);if err!=nil{t.Fatal(err)}
	if len(items)!=1||items[0].Version!="1.0.0"||items[0].Status!="DISABLED"{t.Fatalf("Skill rollback state=%+v; expected v1.0.0 disabled",items)}
	if err:=admin.SetEnabled(ctx,item.ID,true);err!=nil{t.Fatalf("enable Skill for runtime test: %v",err)}
	profiles,err:=admin.ListAgentProfiles(ctx);if err!=nil{t.Fatal(err)}
	var webProfile *AgentProfileAdminItem
	for i:=range profiles{if profiles[i].Name=="WEB_SECURITY_SPECIALIST"{webProfile=&profiles[i];break}}
	if webProfile==nil{t.Fatal("base WEB_SECURITY_SPECIALIST profile missing")}
	if err:=admin.SetAgentProfileSkills(ctx,webProfile.ID,[]string{"web-passive-surface-review","evidence-analysis","custom-web-review"});err!=nil{t.Fatalf("bind managed Skill to Agent Profile allowlist: %v",err)}
	if err:=admin.SetAgentProfileSkills(ctx,webProfile.ID,[]string{"custom-web-review","custom-web-review"});!errors.Is(err,ErrSkillState){t.Fatalf("duplicate Skill allowlist error=%v, want ErrSkillState",err)}
	if err:=admin.SetAgentProfileSkills(ctx,webProfile.ID,[]string{"unknown-managed-skill"});!errors.Is(err,ErrSkillState){t.Fatalf("unknown Skill allowlist error=%v, want ErrSkillState",err)}
	var apiProfile *AgentProfileAdminItem
	for i:=range profiles{if profiles[i].Name=="API_SECURITY_SPECIALIST"{apiProfile=&profiles[i];break}}
	if apiProfile==nil{t.Fatal("base API_SECURITY_SPECIALIST profile missing")}
	if err:=admin.SetAgentProfileSkills(ctx,apiProfile.ID,[]string{"custom-web-review"});!errors.Is(err,ErrSkillState){t.Fatalf("cross-domain Skill binding error=%v, want ErrSkillState",err)}
	registry,err:=NewPostgresRegistry(ctx,pool);if err!=nil{t.Fatalf("load built-in and managed Skill registry: %v",err)}
	guidance,err:=registry.LoadForAgent([]string{"custom-web-review"},"WEB",[]string{"web.passive_surface_review"})
	if err!=nil||!strings.Contains(guidance,"Use only authorized evidence"){t.Fatalf("managed Skill guidance=%q error=%v",guidance,err)}
	if err:=admin.SetEnabled(ctx,item.ID,false);err!=nil{t.Fatal(err)}
	if err:=registry.RefreshManagedSkills(ctx);err!=nil{t.Fatalf("refresh disabled managed Skill: %v",err)}
	if guidance,err:=registry.LoadForAgent([]string{"custom-web-review"},"WEB",[]string{"web.passive_surface_review"});err!=nil||guidance!=""{t.Fatalf("disabled managed Skill guidance=%q error=%v; want no guidance and no task failure",guidance,err)}



	archive := makeSkillArchive(t, map[string][]byte{
		"custom-zip-web-review/SKILL.md": []byte("---\nname: custom-zip-web-review\ndescription: Authorized web review guidance with lazy resources.\ndomain: WEB\ncapability: web.passive_surface_review\nversion: 1.0.0\n---\n\nRead the linked references only when they materially help answer the authorized testing objective. Scripts are supporting files and must not be run during import.\n"),
		"custom-zip-web-review/references/authentication.md": []byte("Review authentication boundaries, session ownership and token lifecycle."),
		"custom-zip-web-review/scripts/inventory.py": []byte("raise SystemExit('this script is stored only and must never execute during import')"),
	})
	archiveItem, err := admin.ImportArchive(ctx, archive)
	if err != nil {
		t.Fatalf("ImportArchive: %v", err)
	}
	if archiveItem.Status != "DISABLED" || archiveItem.ResourceCount != 2 || archiveItem.ContentHash == "" {
		t.Fatalf("ZIP Skill item metadata = %+v; want disabled version with two resources", archiveItem)
	}
	archiveVersions, err := admin.ListVersions(ctx, archiveItem.ID)
	if err != nil || len(archiveVersions) != 1 || archiveVersions[0].ResourceCount != 2 {
		t.Fatalf("ZIP Skill version resource count = %+v, error=%v", archiveVersions, err)
	}
	resourceFiles, err := admin.ListVersionResources(ctx, archiveItem.ID, archiveVersions[0].ID)
	if err != nil || len(resourceFiles) != 2 {
		t.Fatalf("ZIP Skill resources = %+v, error=%v", resourceFiles, err)
	}
	resourceKinds := make(map[string]bool)
	for _, resource := range resourceFiles {
		resourceKinds[resource.ResourceType] = true
		if resource.ContentHash == "" || resource.SizeBytes <= 0 {
			t.Fatalf("ZIP resource metadata is incomplete: %+v", resource)
		}
	}
	if !resourceKinds["REFERENCE"] || !resourceKinds["SCRIPT"] {
		t.Fatalf("ZIP resource types = %v; want REFERENCE and SCRIPT", resourceKinds)
	}

	// Verify progressive loading is project-, profile-, domain- and Capability-scoped.
	var profileID string
	var rawAllowed []byte
	err = pool.QueryRow(ctx, `
		SELECT id::text,allowed_skills
		FROM agent_profiles
		WHERE project_id IS NULL AND is_dynamic=FALSE AND domain='WEB'
		  AND requested_capabilities @> '["web.passive_surface_review"]'::jsonb
		ORDER BY name LIMIT 1
	`).Scan(&profileID,&rawAllowed)
	if err != nil { t.Fatalf("find Web Profile for lazy resource test: %v",err) }
	var allowedSkills []string
	if err:=json.Unmarshal(rawAllowed,&allowedSkills);err!=nil { t.Fatalf("decode Profile Skill allowlist: %v",err) }

	// A prior lifecycle check deliberately disabled custom-web-review. Do not
	// carry stale, disabled managed Skills from the persisted Profile allowlist
	// into this new configuration request; operators must explicitly re-enable
	// a managed Skill before it can be allowlisted again.
	builtinRegistry,err:=NewBuiltinRegistry()
	if err!=nil { t.Fatalf("load built-in Skills for Profile allowlist: %v",err) }
	eligibleNames:=make(map[string]struct{})
	for _,name:=range builtinRegistry.Names() { eligibleNames[name]=struct{}{} }
	managedSkills,err:=admin.List(ctx)
	if err!=nil { t.Fatalf("list managed Skills for Profile allowlist: %v",err) }
	for _,skill:=range managedSkills {
		if skill.Status=="ACTIVE" && skill.ValidatorStatus=="VALID" { eligibleNames[skill.Name]=struct{}{} }
	}
	filteredSkills:=make([]string,0,len(allowedSkills)+1)
	seenSkills:=make(map[string]struct{},len(allowedSkills)+1)
	for _,name:=range allowedSkills {
		if _,eligible:=eligibleNames[name];!eligible { continue }
		if _,duplicate:=seenSkills[name];duplicate { continue }
		seenSkills[name]=struct{}{}
		filteredSkills=append(filteredSkills,name)
	}
	allowedSkills=filteredSkills
	if _,exists:=seenSkills[archiveItem.Name];!exists { allowedSkills=append(allowedSkills,archiveItem.Name) }
	if err:=admin.SetEnabled(ctx,archiveItem.ID,true);err!=nil { t.Fatalf("enable ZIP Skill for explicit project binding: %v",err) }
	if err:=admin.SetProjectBinding(ctx,projectID,archiveItem.ID,userID,true);err!=nil { t.Fatalf("bind ZIP Skill to E2E Project: %v",err) }
	if err:=admin.SetAgentProfileSkills(ctx,profileID,allowedSkills);err!=nil { t.Fatalf("allow ZIP Skill on Web Agent Profile: %v",err) }

	registry,registryErr:=NewBuiltinRegistry()
	if registryErr!=nil { t.Fatalf("create Skill Registry for lazy resource test: %v",registryErr) }
	registry.pool=pool
	lazyCatalog,err:=registry.ListProjectAgentResources(ctx,projectID,profileID,"WEB",[]string{"web.passive_surface_review"})
	if err!=nil { t.Fatalf("list project-bound lazy Skill resource catalog: %v",err) }
	if len(lazyCatalog)!=2 { t.Fatalf("lazy Skill resource catalog count=%d, want 2: %+v",len(lazyCatalog),lazyCatalog) }
	loadedReference,err:=registry.ReadProjectAgentResource(ctx,projectID,profileID,archiveItem.Name,"references/authentication.md","WEB",[]string{"web.passive_surface_review"})
	if err!=nil { t.Fatalf("read explicitly requested Skill reference: %v",err) }
	if string(loadedReference.Content)!="Review authentication boundaries, session ownership and token lifecycle." || loadedReference.ResourceType!="REFERENCE" {
		t.Fatalf("lazy Skill reference content/type mismatch: %+v",loadedReference)
	}
	if _,err:=registry.ReadProjectAgentResource(ctx,projectID,profileID,archiveItem.Name,"../scripts/inventory.py","WEB",[]string{"web.passive_surface_review"});!errors.Is(err,ErrSkillInvalid) {
		t.Fatalf("path traversal read error=%v, want ErrSkillInvalid",err)
	}
	invalid:=[]byte("---\nname: invalid-skill\ndescription: invalid domain\ndomain: UNKNOWN\ncapability: web.passive_surface_review\nversion: 1.0.0\n---\n\ninvalid\n")
	if _,err:=admin.Import(ctx,invalid);!errors.Is(err,ErrSkillInvalid){t.Fatalf("invalid Skill import error=%v, want ErrSkillInvalid",err)}
}
