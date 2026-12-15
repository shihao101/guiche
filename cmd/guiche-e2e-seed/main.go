// This test-only bootstrap command refuses to run unless GQ_ENV=test.
package main

import (
 "context"
 "errors"
 "fmt"
 "os"
 "time"

 "github.com/jackc/pgx/v5/pgxpool"
 "github.com/shihao101/guiche/internal/auth"
 "github.com/shihao101/guiche/internal/evidence"
 "github.com/shihao101/guiche/internal/modelgateway"
 "github.com/shihao101/guiche/internal/platform/config"
 "github.com/shihao101/guiche/internal/project"
 "github.com/shihao101/guiche/internal/skillruntime"
)

const skillProjectName = "Guiche Project Skill E2E"
const runtimeProjectName = "Guiche Runtime E2E Project"
const runtimeEngagementName = "Guiche Runtime E2E Engagement"
const runtimeAuthorizationName = "Guiche Runtime E2E Authorization"
const skillName = "e2e-project-scoped-review"
const e2eProviderName = "Guiche Runtime E2E Ollama"
const e2eModelName = "guiche-e2e:latest"

const skillDocument = `---
name: e2e-project-scoped-review
description: Verify explicit project-scoped Skill binding in the real browser.
domain: WEB
capability: web.passive_surface_review
version: 1.0.0
---

# Project Scoped E2E Review

Use only evidence belonging to the current project. Preserve evidence references and never infer authorization from this Skill.
`

var openAPIFixture = []byte(`{
  "openapi": "3.0.3",
  "info": {"title": "Guiche Synthetic API", "version": "1.0.0"},
  "paths": {
    "/profile": {
      "get": {
        "operationId": "getProfile",
        "responses": {"200": {"description": "Synthetic profile response"}}
      }
    }
  },
  "components": {"securitySchemes": {}}
}`)

func main() {
 if os.Getenv("GQ_ENV") != "test" { panic("E2E seed command requires GQ_ENV=test") }
 databaseURL, username, password := os.Getenv("GQ_DATABASE_URL"), os.Getenv("GQ_E2E_USERNAME"), os.Getenv("GQ_E2E_PASSWORD")
 ollamaURL := os.Getenv("GQ_E2E_OLLAMA_URL")
 if databaseURL == "" || username == "" || password == "" || ollamaURL == "" {
  panic("GQ_DATABASE_URL, GQ_E2E_USERNAME, GQ_E2E_PASSWORD and GQ_E2E_OLLAMA_URL are required")
 }
 ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
 defer cancel()
 cfg, err := config.Load()
 if err != nil { panic(fmt.Errorf("load E2E configuration: %w",err)) }
 if len(cfg.ModelEncryptionKey) != 32 { panic("GQ_MODEL_ENCRYPTION_KEY_HEX must be configured with 32 bytes") }
 pool, err := pgxpool.New(ctx,databaseURL)
 if err != nil { panic(err) }
 defer pool.Close()
 if err := pool.Ping(ctx); err != nil { panic(err) }

 authRepository, err := auth.NewPostgresRepository(pool)
 if err != nil { panic(err) }
 bootstrap, err := auth.BootstrapFirstAdministrator(ctx,authRepository,username,password)
 var userID, workspaceID string
 if err == nil {
  userID,workspaceID = bootstrap.User.ID,bootstrap.WorkspaceID
 } else if errors.Is(err,auth.ErrBootstrapAlreadyInitialized) {
  if err := pool.QueryRow(ctx,"SELECT id::text FROM user_accounts WHERE username=$1",username).Scan(&userID); err != nil {
   panic(fmt.Errorf("load E2E administrator: %w",err))
  }
  if err := pool.QueryRow(ctx,"SELECT workspace_id::text FROM workspace_members WHERE user_id=$1 LIMIT 1",userID).Scan(&workspaceID); err != nil {
   panic(fmt.Errorf("load E2E workspace: %w",err))
  }
 } else { panic(fmt.Errorf("bootstrap E2E administrator: %w",err)) }

 storage, err := project.NewStorageManager(cfg.ProjectStorageRoots)
 if err != nil { panic(fmt.Errorf("initialize E2E Project storage: %w",err)) }
 projectRepository, err := project.NewPostgresRepository(pool)
 if err != nil { panic(err) }
 projectService, err := project.NewService(projectRepository,storage)
 if err != nil { panic(err) }

 ensureProject := func(name, description string) project.Project {
  projects, err := projectService.ListProjects(ctx,userID,workspaceID)
  if err != nil { panic(fmt.Errorf("list E2E Projects: %w",err)) }
  for _, item := range projects { if item.Name == name { return item } }
  created, err := projectService.CreateProject(ctx,userID,project.CreateProjectInput{
   WorkspaceID:workspaceID,Name:name,Description:description,
  })
  if err != nil { panic(fmt.Errorf("create E2E Project %q: %w",name,err)) }
  return created
 }

 skillProject := ensureProject(skillProjectName,"Synthetic Project used by the real API project Skill binding browser test.")
 runtimeProject := ensureProject(runtimeProjectName,"Synthetic API assessment Project used by the real Runtime browser E2E.")

 skillAdmin, err := skillruntime.NewAdmin(pool)
 if err != nil { panic(err) }
 managedSkills, err := skillAdmin.List(ctx)
 if err != nil { panic(fmt.Errorf("list managed Skills: %w",err)) }
 var managed skillruntime.AdminItem
 for _, item := range managedSkills { if item.Name == skillName { managed=item; break } }
 if managed.ID == "" {
  managed,err = skillAdmin.Import(ctx,[]byte(skillDocument))
  if err != nil { panic(fmt.Errorf("import project Skill fixture: %w",err)) }
 }
 if managed.Status != "ACTIVE" {
  if err := skillAdmin.SetEnabled(ctx,managed.ID,true); err != nil { panic(fmt.Errorf("activate project Skill fixture: %w",err)) }
 }

 authorizations, err := projectService.ListAuthorizations(ctx,userID,runtimeProject.ID)
 if err != nil { panic(fmt.Errorf("list E2E authorizations: %w",err)) }
 var authorization project.Authorization
 for _, item := range authorizations { if item.Name == runtimeAuthorizationName { authorization=item; break } }
 if authorization.ID == "" {
  authorization,err = projectService.CreateAuthorization(ctx,userID,project.CreateAuthorizationInput{
   ProjectID:runtimeProject.ID,
   Name:runtimeAuthorizationName,
   AuthorityName:"Synthetic CI Test Owner",
   AuthorizationSource:"USER_ATTESTATION",
   AuthorizationNote:"CI-only synthetic fixture. Only static review of the included OpenAPI file is permitted; no live endpoint is contacted.",
   ValidFrom:time.Now().UTC().Add(-time.Hour),
   Confirmed:true,
   Scopes:[]project.AuthorizationScopeInput{
    {TargetType:"API_ENDPOINT",TargetValue:"https://api.example.com/openapi.json",Action:"INCLUDE"},
    {TargetType:"SUBDOMAIN",TargetValue:"blocked.example.com",Action:"EXCLUDE"},
   },
  })
  if err != nil { panic(fmt.Errorf("create E2E authorization: %w",err)) }
 }
 if authorization.Status != "ACTIVE" {
  authorization,err = projectService.ActivateAuthorization(ctx,userID,runtimeProject.ID,authorization.ID)
  if err != nil { panic(fmt.Errorf("activate E2E authorization: %w",err)) }
 }

 engagements, err := projectService.ListEngagements(ctx,userID,runtimeProject.ID)
 if err != nil { panic(fmt.Errorf("list E2E Engagements: %w",err)) }
 var engagement project.Engagement
 for _, item := range engagements { if item.Name == runtimeEngagementName { engagement=item; break } }
 if engagement.ID == "" {
  engagement,err = projectService.CreateEngagement(ctx,userID,project.CreateEngagementInput{
   ProjectID:runtimeProject.ID,
   Name:runtimeEngagementName,
   Description:"AI Commander browser E2E using only the seeded OpenAPI schema Evidence.",
   AuthorizationID:authorization.ID,
   Domains:[]string{"API"},
  })
  if err != nil { panic(fmt.Errorf("create E2E Engagement: %w",err)) }
 }
 if engagement.Status != "READY" {
  engagement,err = projectService.SetEngagementReady(ctx,userID,runtimeProject.ID,engagement.ID,authorization.ID)
  if err != nil { panic(fmt.Errorf("mark E2E Engagement ready: %w",err)) }
 }

 evidenceRepository, err := evidence.NewPostgresRepository(pool)
 if err != nil { panic(err) }
 evidenceService, err := evidence.NewService(evidenceRepository)
 if err != nil { panic(err) }
 existingEvidence, err := evidenceService.ListForEngagement(ctx,runtimeProject.ID,engagement.ID,100)
 if err != nil { panic(fmt.Errorf("list E2E Evidence: %w",err)) }
 hasFixture := false
 for _, item := range existingEvidence { if item.SourceRef == "e2e://openapi.json" { hasFixture=true; break } }
 if !hasFixture {
  if _,err := evidenceService.Save(ctx,evidence.SaveInput{
   ProjectID:runtimeProject.ID,
   EngagementID:engagement.ID,
   SourceType:"USER_UPLOAD",
   SourceRef:"e2e://openapi.json",
   Title:"Seeded OpenAPI schema",
   Summary:"Deterministic synthetic OpenAPI schema; this fixture does not contact a live endpoint.",
   ContentType:"application/json",
   Content:openAPIFixture,
  }); err != nil { panic(fmt.Errorf("seed OpenAPI Evidence: %w",err)) }
 }

 modelRepository, err := modelgateway.NewPostgresRepository(pool)
 if err != nil { panic(err) }
 modelService, err := modelgateway.NewService(modelRepository,cfg.ModelEncryptionKey)
 if err != nil { panic(err) }
 providers, err := modelService.ListProviders(ctx)
 if err != nil { panic(err) }
 var provider modelgateway.Provider
 for _, item := range providers { if item.Name == e2eProviderName { provider=item; break } }
 if provider.ID == "" {
  provider,err = modelService.CreateProvider(ctx,modelgateway.ProviderInput{
   Name:e2eProviderName,Protocol:modelgateway.ProtocolOllama,BaseURL:ollamaURL,
  })
  if err != nil { panic(fmt.Errorf("create loopback E2E Ollama provider: %w",err)) }
 }
 models, err := modelService.ListModels(ctx,provider.ID)
 if err != nil { panic(err) }
 hasModel := false
 for _, item := range models { if item.Name == e2eModelName { hasModel=true; break } }
 if !hasModel {
  if _,err := modelService.CreateModel(ctx,modelgateway.ModelInput{
   ProviderID:provider.ID,
   Name:e2eModelName,
   DisplayName:"Guiche Deterministic E2E Model",
   Capabilities:map[string]bool{"TEXT_INPUT":true,"TEXT_OUTPUT":true},
   ContextWindow:32000,
   MaxOutputTokens:4096,
   RoutingPriority:100,
   Enabled:true,
   CapabilitySource:"ADMIN_DECLARED",
  }); err != nil { panic(fmt.Errorf("register deterministic E2E Model: %w",err)) }
 }

 fmt.Printf("E2E fixtures ready: SkillProject=%s RuntimeProject=%s Engagement=%s Skill=%s Model=%s\n",
  skillProject.ID,runtimeProject.ID,engagement.ID,managed.ID,e2eModelName)
}
