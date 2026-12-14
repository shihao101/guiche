//go:build integration

package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/internal/identity"
	"github.com/shihao101/guiche/migrations"
)

func TestPostgres18WorkspaceProjectAndEngagementLifecycle(t *testing.T) {
	databaseURL := os.Getenv("GQ_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("GQ_TEST_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect to PostgreSQL test service: %v", err)
	}
	defer adminPool.Close()

	schema := fmt.Sprintf("gq_project_test_%d", time.Now().UnixNano())
	quotedSchema := pgx.Identifier{schema}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+quotedSchema); err != nil {
		t.Fatalf("create isolated test schema: %v", err)
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = adminPool.Exec(cleanupCtx, "DROP SCHEMA "+quotedSchema+" CASCADE")
	}()

	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatalf("parse PostgreSQL test URL: %v", err)
	}
	poolConfig.ConnConfig.RuntimeParams["search_path"] = schema
	poolConfig.MaxConns = 6
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		t.Fatalf("create isolated PostgreSQL pool: %v", err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping isolated PostgreSQL pool: %v", err)
	}
	if err := migrate.Run(ctx, pool, migrations.Files); err != nil {
		t.Fatalf("run PostgreSQL 18 migrations: %v", err)
	}

	authRepository, err := auth.NewPostgresRepository(pool)
	if err != nil {
		t.Fatal(err)
	}
	createdAdmin, err := auth.BootstrapFirstAdministrator(ctx, authRepository, "project-admin", "project-password-123")
	if err != nil {
		t.Fatalf("bootstrap initial administrator: %v", err)
	}

	root := filepath.Join(t.TempDir(), "project-storage")
	storage, err := NewStorageManager([]string{root})
	if err != nil {
		t.Fatalf("create project storage manager: %v", err)
	}
	repository, err := NewPostgresRepository(pool)
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(repository, storage)
	if err != nil {
		t.Fatal(err)
	}

	workspaces, err := service.ListWorkspaces(ctx, createdAdmin.User.ID)
	if err != nil {
		t.Fatalf("list administrator workspaces: %v", err)
	}
	if len(workspaces) != 1 || workspaces[0].ID != createdAdmin.WorkspaceID {
		t.Fatalf("unexpected administrator workspaces: %+v", workspaces)
	}

	created, err := service.CreateProject(ctx, createdAdmin.User.ID, CreateProjectInput{
		WorkspaceID: createdAdmin.WorkspaceID,
		Name:        "真实 PostgreSQL 项目",
		Description: "项目、目录、权限和审计必须真实持久化",
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	projectPath := filepath.Join(root, created.ID)
	if info, err := os.Stat(projectPath); err != nil || !info.IsDir() {
		t.Fatalf("project root directory was not initialized: %v", err)
	}
	if created.StorageKey == "" || created.Status != "ACTIVE" {
		t.Fatalf("unexpected project response: %+v", created)
	}

	var storedPath string
	var storedDevice, storedInode int64
	if err := pool.QueryRow(ctx, "SELECT root_path, root_device, root_inode FROM project_storage_locations WHERE project_id = $1", created.ID).Scan(&storedPath, &storedDevice, &storedInode); err != nil {
		t.Fatalf("load project storage identity: %v", err)
	}
	if storedPath != projectPath || storedDevice == 0 || storedInode == 0 {
		t.Fatalf("persisted project storage identity is invalid: path=%q device=%d inode=%d", storedPath, storedDevice, storedInode)
	}
	if _, err := pool.Exec(ctx, "UPDATE project_storage_locations SET root_path = root_path || '-moved' WHERE project_id = $1", created.ID); err == nil {
		t.Fatal("project storage root update should be rejected by database trigger")
	}

	listed, err := service.ListProjects(ctx, createdAdmin.User.ID, createdAdmin.WorkspaceID)
	if err != nil || len(listed) != 1 || listed[0].ID != created.ID {
		t.Fatalf("list project result = %+v, error = %v", listed, err)
	}
	loaded, err := service.GetProject(ctx, createdAdmin.User.ID, created.ID)
	if err != nil || loaded.Name != created.Name {
		t.Fatalf("load project result = %+v, error = %v", loaded, err)
	}

	updated, err := service.UpdateProject(ctx, UpdateProjectInput{
		ProjectID: created.ID, UserID: createdAdmin.User.ID,
		Name: "真实 PostgreSQL 项目（已更新）", Description: created.Description,
	})
	if err != nil || updated.Name != "真实 PostgreSQL 项目（已更新）" {
		t.Fatalf("update project result = %+v, error = %v", updated, err)
	}
	storedPathAfterUpdate := ""
	if err := pool.QueryRow(ctx, "SELECT root_path FROM project_storage_locations WHERE project_id = $1", created.ID).Scan(&storedPathAfterUpdate); err != nil {
		t.Fatal(err)
	}
	if storedPathAfterUpdate != storedPath {
		t.Fatalf("project update changed storage root: before=%q after=%q", storedPath, storedPathAfterUpdate)
	}

	engagement, err := service.CreateEngagement(ctx, createdAdmin.User.ID, CreateEngagementInput{
		ProjectID:   created.ID,
		Name:        "第一轮基线评估",
		Description: "只创建 DRAFT 测试活动，不自动发起主动测试。",
		Domains:     []string{"WEB", "API"},
	})
	if err != nil {
		t.Fatalf("create engagement: %v", err)
	}
	if engagement.Status != "DRAFT" || len(engagement.Domains) != 2 {
		t.Fatalf("unexpected engagement: %+v", engagement)
	}
	engagements, err := service.ListEngagements(ctx, createdAdmin.User.ID, created.ID)
	if err != nil || len(engagements) != 1 || engagements[0].ID != engagement.ID {
		t.Fatalf("list engagement result = %+v, error = %v", engagements, err)
	}

	unauthorizedUserID, err := identity.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.GetProject(ctx, unauthorizedUserID, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unauthorized project lookup error = %v, want ErrNotFound", err)
	}
	if err := repository.CanCreateProject(ctx, unauthorizedUserID, createdAdmin.WorkspaceID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("unauthorized project creation error = %v, want ErrForbidden", err)
	}
}
