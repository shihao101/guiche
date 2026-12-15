//go:build integration

package skillruntime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/internal/project"
	"github.com/shihao101/guiche/migrations"
)

func TestPostgres18ProjectSkillBindingsScopeManagedGuidance(t *testing.T) {
	databaseURL := os.Getenv("GQ_TEST_DATABASE_URL")
	if databaseURL == "" { t.Skip("GQ_TEST_DATABASE_URL is not configured") }
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil { t.Fatal(err) }
	defer adminPool.Close()
	schema := fmt.Sprintf("gq_project_skill_%d", time.Now().UnixNano())
	quotedSchema := pgx.Identifier{schema}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+quotedSchema); err != nil { t.Fatal(err) }
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = adminPool.Exec(cleanupCtx, "DROP SCHEMA "+quotedSchema+" CASCADE")
	}()

	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil { t.Fatal(err) }
	poolConfig.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	if err := migrate.Run(ctx, pool, migrations.Files); err != nil { t.Fatalf("apply migrations: %v", err) }

	authRepository, err := auth.NewPostgresRepository(pool)
	if err != nil { t.Fatal(err) }
	administrator, err := auth.BootstrapFirstAdministrator(ctx, authRepository, "project-skill-admin", "project-skill-password-123")
	if err != nil { t.Fatalf("bootstrap administrator: %v", err) }
	storage, err := project.NewStorageManager([]string{filepath.Join(t.TempDir(), "projects")})
	if err != nil { t.Fatal(err) }
	projectRepository, err := project.NewPostgresRepository(pool)
	if err != nil { t.Fatal(err) }
	projectService, err := project.NewService(projectRepository, storage)
	if err != nil { t.Fatal(err) }
	firstProject, err := projectService.CreateProject(ctx, administrator.User.ID, project.CreateProjectInput{
		WorkspaceID: administrator.WorkspaceID, Name: "Skill Scope One", Description: "First Project Skill binding scope.",
	})
	if err != nil { t.Fatalf("create first Project: %v", err) }
	secondProject, err := projectService.CreateProject(ctx, administrator.User.ID, project.CreateProjectInput{
		WorkspaceID: administrator.WorkspaceID, Name: "Skill Scope Two", Description: "Second Project Skill binding scope.",
	})
	if err != nil { t.Fatalf("create second Project: %v", err) }

	admin, err := NewAdmin(pool)
	if err != nil { t.Fatal(err) }
	document := []byte("---\nname: custom-project-review\ndescription: Project-scoped review guidance.\ndomain: WEB\ncapability: web.passive_surface_review\nversion: 1.0.0\n---\n\n# Project Scoped Review\n\nCUSTOM PROJECT REVIEW GUIDANCE: cite only evidence from this Project.\n")
	item, err := admin.Import(ctx, document)
	if err != nil { t.Fatalf("import managed Skill: %v", err) }
	if err := admin.SetProjectBinding(ctx, firstProject.ID, item.ID, administrator.User.ID, true); err != ErrSkillState {
		t.Fatalf("binding globally disabled Skill error=%v, want ErrSkillState", err)
	}
	if err := admin.SetEnabled(ctx, item.ID, true); err != nil { t.Fatalf("enable managed Skill globally: %v", err) }
	if err := admin.SetProjectBinding(ctx, firstProject.ID, item.ID, "99999999-9999-4999-8999-999999999999", true); !errors.Is(err,ErrProjectForbidden) {
		t.Fatalf("non-member Project Skill binding error=%v, want ErrProjectForbidden",err)
	}

	registry, err := NewPostgresRegistry(ctx, pool)
	if err != nil { t.Fatalf("load managed Skill Registry: %v", err) }
	allowed := []string{"custom-project-review", "web-passive-surface-review"}
	capabilities := []string{"web.passive_surface_review"}

	firstGuidance, err := registry.LoadForProjectAgent(ctx, firstProject.ID, allowed, "WEB", capabilities)
	if err != nil { t.Fatalf("load unbound first Project Skill guidance: %v", err) }
	if strings.Contains(firstGuidance, "CUSTOM PROJECT REVIEW GUIDANCE") {
		t.Fatal("globally active managed Skill was injected before an explicit Project binding")
	}
	if !strings.Contains(firstGuidance, "Web Passive Surface Review") {
		t.Fatal("source-controlled built-in Skill must remain governed by the Agent Profile allowlist")
	}

	if err := admin.SetProjectBinding(ctx, firstProject.ID, item.ID, administrator.User.ID, true); err != nil {
		t.Fatalf("bind managed Skill to first Project: %v", err)
	}
	bindings, err := admin.ListProjectBindings(ctx, firstProject.ID)
	if err != nil { t.Fatal(err) }
	foundEnabled := false
	for _, binding := range bindings {
		if binding.SkillID == item.ID && binding.Enabled && binding.GlobalStatus == "ACTIVE" {
			foundEnabled = true
		}
	}
	if !foundEnabled { t.Fatalf("Project Skill binding not reflected in catalog: %+v", bindings) }

	firstGuidance, err = registry.LoadForProjectAgent(ctx, firstProject.ID, allowed, "WEB", capabilities)
	if err != nil { t.Fatalf("load bound first Project Skill guidance: %v", err) }
	if !strings.Contains(firstGuidance, "CUSTOM PROJECT REVIEW GUIDANCE") {
		t.Fatal("explicitly bound managed Skill was not injected into its Project")
	}
	secondGuidance, err := registry.LoadForProjectAgent(ctx, secondProject.ID, allowed, "WEB", capabilities)
	if err != nil { t.Fatalf("load second Project Skill guidance: %v", err) }
	if strings.Contains(secondGuidance, "CUSTOM PROJECT REVIEW GUIDANCE") {
		t.Fatal("managed Skill binding leaked into another Project")
	}
	if !strings.Contains(secondGuidance, "Web Passive Surface Review") {
		t.Fatal("second Project lost its allowed source-controlled built-in Skill")
	}

	// Project bindings pin an immutable Skill Version. A global version upgrade
	// must not silently change guidance already approved for this Project.
	documentV2 := []byte(strings.Replace(string(document),
		"version: 1.0.0", "version: 2.0.0", 1))
	documentV2 = []byte(strings.Replace(string(documentV2),
		"CUSTOM PROJECT REVIEW GUIDANCE", "CUSTOM PROJECT REVIEW GUIDANCE V2", 1))
	if _, err := admin.Import(ctx, documentV2); err != nil {
		t.Fatalf("import Skill version 2: %v", err)
	}
	if err := admin.SetEnabled(ctx, item.ID, true); err != nil {
		t.Fatalf("activate Skill version 2: %v", err)
	}
	if err := registry.RefreshManagedSkills(ctx); err != nil {
		t.Fatalf("refresh Skill version 2: %v", err)
	}
	pinnedGuidance, err := registry.LoadForProjectAgent(ctx, firstProject.ID, allowed, "WEB", capabilities)
	if err != nil {
		t.Fatalf("load Project-pinned Skill version 1: %v", err)
	}
	if !strings.Contains(pinnedGuidance, "CUSTOM PROJECT REVIEW GUIDANCE") ||
		strings.Contains(pinnedGuidance, "CUSTOM PROJECT REVIEW GUIDANCE V2") {
		t.Fatal("global Skill upgrade silently changed the immutable Project-pinned version")
	}
	bindings, err = admin.ListProjectBindings(ctx, firstProject.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, binding := range bindings {
		if binding.SkillID == item.ID && binding.Version != "1.0.0" {
			t.Fatalf("Project binding version=%q, want pinned 1.0.0", binding.Version)
		}
	}
	if err := admin.SetProjectBinding(ctx, firstProject.ID, item.ID, administrator.User.ID, true); err != nil {
		t.Fatalf("explicitly approve updated Skill version for Project: %v", err)
	}
	pinnedGuidance, err = registry.LoadForProjectAgent(ctx, firstProject.ID, allowed, "WEB", capabilities)
	if err != nil {
		t.Fatalf("load newly approved Project Skill version: %v", err)
	}
	if !strings.Contains(pinnedGuidance, "CUSTOM PROJECT REVIEW GUIDANCE V2") {
		t.Fatal("explicit Project rebind did not move the immutable Skill version pin")
	}

	profileFiltered, err := registry.LoadForProjectAgent(ctx, firstProject.ID, []string{"web-passive-surface-review"}, "WEB", capabilities)
	if err != nil { t.Fatalf("load Profile-filtered Project guidance: %v", err) }
	if strings.Contains(profileFiltered, "CUSTOM PROJECT REVIEW GUIDANCE") {
		t.Fatal("Project binding bypassed the Agent Profile Skill allowlist")
	}

	if err := admin.SetEnabled(ctx, item.ID, false); err != nil { t.Fatalf("disable managed Skill globally: %v", err) }
	if err := registry.RefreshManagedSkills(ctx); err != nil { t.Fatalf("refresh globally disabled Skill: %v", err) }
	firstGuidance, err = registry.LoadForProjectAgent(ctx, firstProject.ID, allowed, "WEB", capabilities)
	if err != nil { t.Fatalf("load globally disabled Project Skill guidance: %v", err) }
	if strings.Contains(firstGuidance, "CUSTOM PROJECT REVIEW GUIDANCE") {
		t.Fatal("Project binding bypassed global Skill disablement")
	}
	if _, err := registry.LoadForProjectAgent(ctx, "not-a-project-id", allowed, "WEB", capabilities); err != ErrProjectNotFound {
		t.Fatalf("invalid Project ID error=%v, want ErrProjectNotFound", err)
	}
	if err := admin.SetProjectBinding(ctx, secondProject.ID, item.ID, administrator.User.ID, false); err != nil {
		t.Fatalf("persist explicit disabled binding: %v", err)
	}
}
