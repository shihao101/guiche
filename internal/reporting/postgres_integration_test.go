//go:build integration

package reporting

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/internal/identity"
	"github.com/shihao101/guiche/internal/project"
	"github.com/shihao101/guiche/migrations"

	"errors"
)

func TestPostgres18ReportGenerationWorkerProducesImmutableArtifacts(t *testing.T) {
	databaseURL := os.Getenv("GQ_TEST_DATABASE_URL")
	if databaseURL == "" { t.Skip("GQ_TEST_DATABASE_URL is not configured") }
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()

	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil { t.Fatalf("connect to PostgreSQL test service: %v", err) }
	defer adminPool.Close()

	schema := fmt.Sprintf("gq_reporting_test_%d", time.Now().UnixNano())
	quotedSchema := pgx.Identifier{schema}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+quotedSchema); err != nil { t.Fatalf("create isolated schema: %v", err) }
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = adminPool.Exec(cleanupCtx, "DROP SCHEMA "+quotedSchema+" CASCADE")
	}()

	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil { t.Fatalf("parse PostgreSQL test URL: %v", err) }
	poolConfig.ConnConfig.RuntimeParams["search_path"] = schema
	poolConfig.MaxConns = 8
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil { t.Fatalf("create isolated pool: %v", err) }
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil { t.Fatalf("ping isolated pool: %v", err) }
	if err := migrate.Run(ctx, pool, migrations.Files); err != nil { t.Fatalf("run migrations: %v", err) }

	authRepository, err := auth.NewPostgresRepository(pool)
	if err != nil { t.Fatal(err) }
	admin, err := auth.BootstrapFirstAdministrator(ctx, authRepository, "report-admin", "report-password-123")
	if err != nil { t.Fatalf("bootstrap administrator: %v", err) }

	storageRoot := filepath.Join(t.TempDir(), "projects")
	storage, err := project.NewStorageManager([]string{storageRoot})
	if err != nil { t.Fatalf("create storage manager: %v", err) }
	projectRepository, err := project.NewPostgresRepository(pool)
	if err != nil { t.Fatal(err) }
	projectService, err := project.NewService(projectRepository, storage)
	if err != nil { t.Fatal(err) }
	createdProject, err := projectService.CreateProject(ctx, admin.User.ID, project.CreateProjectInput{
		WorkspaceID: admin.WorkspaceID, Name: "Report integration project", Description: "PostgreSQL-backed report worker test",
	})
	if err != nil { t.Fatalf("create project: %v", err) }

	repository, err := NewPostgresRepository(pool)
	if err != nil { t.Fatal(err) }
	service, err := NewService(repository, storage)
	if err != nil { t.Fatal(err) }
	report, err := service.CreateReport(ctx, createdProject.ID, admin.User.ID, CreateReportInput{
		ReportType: ReportProject, Title: "真实快照报告", Description: "集成测试", Language: "zh-CN",
	})
	if err != nil { t.Fatalf("create report: %v", err) }
	idempotencyKey, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	job, err := service.Generate(ctx, createdProject.ID, report.ID, admin.User.ID, GenerateInput{
		Formats: []Format{FormatMarkdown, FormatHTML}, IdempotencyKey: idempotencyKey,
		ChangeSummary: "初始报告",
	})
	if err != nil { t.Fatalf("queue report generation: %v", err) }
	if _, err := pool.Exec(ctx, `UPDATE report_generation_jobs SET formats='["PDF"]'::jsonb WHERE id=$1`, job.ID); err == nil {
		t.Fatal("report generation job accepted a non-Markdown/HTML format")
	}
	duplicate, err := service.Generate(ctx, createdProject.ID, report.ID, admin.User.ID, GenerateInput{
		Formats: []Format{FormatMarkdown, FormatHTML}, IdempotencyKey: idempotencyKey,
		ChangeSummary: "初始报告",
	})
	if err != nil || duplicate.ID != job.ID {
		t.Fatalf("identical idempotency retry = %+v, error=%v; want original job %s", duplicate, err, job.ID)
	}
	if _, err := service.Generate(ctx, createdProject.ID, report.ID, admin.User.ID, GenerateInput{
		Formats: []Format{FormatMarkdown}, IdempotencyKey: idempotencyKey,
		ChangeSummary: "初始报告",
	}); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("same key with different formats error=%v, want ErrIdempotencyConflict", err)
	}
	otherReport, err := service.CreateReport(ctx, createdProject.ID, admin.User.ID, CreateReportInput{
		ReportType: ReportProject, Title: "另一份报告", Description: "幂等冲突测试", Language: "zh-CN",
	})
	if err != nil { t.Fatalf("create second report: %v", err) }
	if _, err := service.Generate(ctx, createdProject.ID, otherReport.ID, admin.User.ID, GenerateInput{
		Formats: []Format{FormatMarkdown, FormatHTML}, IdempotencyKey: idempotencyKey,
		ChangeSummary: "初始报告",
	}); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("same key for another report error=%v, want ErrIdempotencyConflict", err)
	}

	worker, err := NewWorker(service, "integration-report-worker", time.Millisecond, slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err != nil { t.Fatalf("create report worker: %v", err) }
	worked, err := worker.RunOnce(ctx)
	if err != nil { t.Fatalf("process report generation job: %v", err) }
	if !worked { t.Fatal("report worker did not claim the queued job") }

	completed, err := service.GetJob(ctx, createdProject.ID, job.ID)
	if err != nil { t.Fatalf("load completed job: %v", err) }
	if completed.Status != "COMPLETED" || completed.Progress != 100 {
		t.Fatalf("unexpected report job completion: %+v", completed)
	}
	versions, err := service.ListVersions(ctx, createdProject.ID, report.ID)
	if err != nil || len(versions) != 1 { t.Fatalf("list report versions = %+v, error = %v", versions, err) }
	if versions[0].Status != "COMPLETED" || versions[0].SnapshotID == nil || versions[0].ContentHash == "" {
		t.Fatalf("report version lacks immutable snapshot metadata: %+v", versions[0])
	}
	artifacts, err := service.ListArtifacts(ctx, createdProject.ID, versions[0].ID)
	if err != nil || len(artifacts) != 2 { t.Fatalf("list report artifacts = %+v, error = %v", artifacts, err) }
	for _, artifact := range artifacts {
		if artifact.Status != "COMPLETED" || artifact.ContentHash == "" || artifact.SizeBytes <= 0 {
			t.Fatalf("artifact metadata is incomplete: %+v", artifact)
		}
		_, content, err := service.DownloadArtifact(ctx, createdProject.ID, artifact.ID)
		if err != nil { t.Fatalf("download artifact %s: %v", artifact.ID, err) }
		if int64(len(content)) != artifact.SizeBytes { t.Fatalf("artifact size mismatch for %s", artifact.ID) }
		if _, err := pool.Exec(ctx, `UPDATE artifacts SET file_format='PDF' WHERE id=$1`, artifact.ID); err == nil {
			t.Fatalf("report artifact %s accepted a non-Markdown/HTML format", artifact.ID)
		}
	}

	var currentVersionID string
	if err := pool.QueryRow(ctx, "SELECT current_version_id::text FROM reports WHERE id=$1", report.ID).Scan(&currentVersionID); err != nil {
		t.Fatalf("load current report version: %v", err)
	}
	if currentVersionID != versions[0].ID { t.Fatalf("current report version = %s, want %s", currentVersionID, versions[0].ID) }

	if _, err := pool.Exec(ctx, "UPDATE report_snapshots SET snapshot_payload='{}'::jsonb WHERE id=$1", *versions[0].SnapshotID); err == nil {
		t.Fatal("immutable report snapshot accepted an UPDATE")
	}
	var persistedJobCount int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM report_generation_jobs WHERE id=$1", job.ID).Scan(&persistedJobCount); err != nil || persistedJobCount != 1 {
		t.Fatalf("report job should remain queryable, count=%d error=%v", persistedJobCount, err)
	}
}
