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
 "github.com/shihao101/guiche/internal/platform/config"
 "github.com/shihao101/guiche/internal/project"
 "github.com/shihao101/guiche/internal/skillruntime"
)

const projectName = "Guiche Project Skill E2E"
const skillName = "e2e-project-scoped-review"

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

func main() {
 if os.Getenv("GQ_ENV") != "test" { panic("E2E seed command requires GQ_ENV=test") }
 databaseURL, username, password := os.Getenv("GQ_DATABASE_URL"), os.Getenv("GQ_E2E_USERNAME"), os.Getenv("GQ_E2E_PASSWORD")
 if databaseURL == "" || username == "" || password == "" { panic("GQ_DATABASE_URL, GQ_E2E_USERNAME and GQ_E2E_PASSWORD are required") }
 ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
 defer cancel()
 cfg, err := config.Load()
 if err != nil { panic(fmt.Errorf("load E2E configuration: %w",err)) }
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
  if err := pool.QueryRow(ctx,"SELECT id::text FROM user_accounts WHERE username=$1",username).Scan(&userID); err != nil { panic(fmt.Errorf("load E2E administrator: %w",err)) }
  if err := pool.QueryRow(ctx,"SELECT workspace_id::text FROM workspace_members WHERE user_id=$1 LIMIT 1",userID).Scan(&workspaceID); err != nil { panic(fmt.Errorf("load E2E workspace: %w",err)) }
 } else { panic(fmt.Errorf("bootstrap E2E administrator: %w",err)) }

 storage, err := project.NewStorageManager(cfg.ProjectStorageRoots)
 if err != nil { panic(fmt.Errorf("initialize E2E Project storage: %w",err)) }
 projectRepository, err := project.NewPostgresRepository(pool)
 if err != nil { panic(err) }
 projectService, err := project.NewService(projectRepository,storage)
 if err != nil { panic(err) }
 projects, err := projectService.ListProjects(ctx,userID,workspaceID)
 if err != nil { panic(fmt.Errorf("list E2E Projects: %w",err)) }
 var target project.Project
 for _, item := range projects { if item.Name == projectName { target=item; break } }
 if target.ID == "" {
  target,err = projectService.CreateProject(ctx,userID,project.CreateProjectInput{
   WorkspaceID:workspaceID,Name:projectName,Description:"Synthetic Project used by the real API project Skill binding browser test.",
  })
  if err != nil { panic(fmt.Errorf("create E2E Project: %w",err)) }
 }

 admin, err := skillruntime.NewAdmin(pool)
 if err != nil { panic(err) }
	items, err := admin.List(ctx)
	if err != nil { panic(fmt.Errorf("list managed Skills: %w",err)) }
	var managed skillruntime.AdminItem
	for _, item := range items { if item.Name == skillName { managed=item; break } }
	if managed.ID == "" {
		managed,err = admin.Import(ctx,[]byte(skillDocument))
		if err != nil { panic(fmt.Errorf("import project Skill fixture: %w",err)) }
	}
	if managed.Status != "ACTIVE" {
		if err := admin.SetEnabled(ctx,managed.ID,true); err != nil { panic(fmt.Errorf("activate project Skill fixture: %w",err)) }
	}
	fmt.Printf("E2E Project Skill fixture ready: project=%s skill=%s actor=%s\n",target.ID,managed.ID,userID)
}
