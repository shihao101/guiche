//go:build integration

package activity

import (
	"context"
	"encoding/json"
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
	"github.com/shihao101/guiche/internal/project"
	"github.com/shihao101/guiche/migrations"
)

type outboxNotificationPayload struct {
	EventID   string `json:"event_id"`
	ProjectID string `json:"project_id"`
	Sequence  int64  `json:"sequence"`
	EventType string `json:"event_type"`
}

func TestPostgres18OutboxPublishesCommittedNotificationsAndReclaimsExpiredLocks(t *testing.T) {
	databaseURL := os.Getenv("GQ_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("GQ_TEST_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect to PostgreSQL test service: %v", err)
	}
	defer adminPool.Close()

	schema := fmt.Sprintf("gq_activity_outbox_%d", time.Now().UnixNano())
	quotedSchema := pgx.Identifier{schema}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+quotedSchema); err != nil {
		t.Fatalf("create isolated schema: %v", err)
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = adminPool.Exec(cleanupCtx, "DROP SCHEMA "+quotedSchema+" CASCADE")
	}()

	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	poolConfig.ConnConfig.RuntimeParams["search_path"] = schema
	poolConfig.MaxConns = 6
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		t.Fatalf("create isolated application pool: %v", err)
	}
	defer pool.Close()
	if err := migrate.Run(ctx, pool, migrations.Files); err != nil {
		t.Fatalf("apply PostgreSQL migrations: %v", err)
	}

	authRepository, err := auth.NewPostgresRepository(pool)
	if err != nil {
		t.Fatal(err)
	}
	administrator, err := auth.BootstrapFirstAdministrator(ctx, authRepository, "outbox-admin", "outbox-password-123")
	if err != nil {
		t.Fatalf("bootstrap integration administrator: %v", err)
	}
	storage, err := project.NewStorageManager([]string{filepath.Join(t.TempDir(), "projects")})
	if err != nil {
		t.Fatalf("create project storage manager: %v", err)
	}
	projectRepository, err := project.NewPostgresRepository(pool)
	if err != nil {
		t.Fatal(err)
	}
	projectService, err := project.NewService(projectRepository, storage)
	if err != nil {
		t.Fatal(err)
	}
	createdProject, err := projectService.CreateProject(ctx, administrator.User.ID, project.CreateProjectInput{
		WorkspaceID: administrator.WorkspaceID,
		Name: "Outbox integration project",
		Description: "Fixture for PostgreSQL NOTIFY delivery.",
	})
	if err != nil {
		t.Fatalf("create event owner project: %v", err)
	}

	listenerConfig, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	listenerConfig.RuntimeParams["search_path"] = schema
	listener, err := pgx.ConnectConfig(ctx, listenerConfig)
	if err != nil {
		t.Fatalf("connect PostgreSQL notification listener: %v", err)
	}
	defer func() { _ = listener.Close(context.Background()) }()
	if _, err := listener.Exec(ctx, "LISTEN "+NotificationChannel); err != nil {
		t.Fatalf("subscribe to Activity Outbox channel: %v", err)
	}

	insertOutboxEvent := func(sequence int64, status string, expired bool) (string, string) {
		t.Helper()
		eventID, err := identity.NewUUID()
		if err != nil {
			t.Fatal(err)
		}
		outboxID, err := identity.NewUUID()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO activity_events(id,project_id,sequence_no,event_type,severity,summary,detail,occurred_at)
			VALUES($1,$2,$3,'OUTBOX_INTEGRATION_EVENT','INFO',$4,$5::jsonb,NOW())
		`, eventID, createdProject.ID, sequence, fmt.Sprintf("outbox event %d", sequence), fmt.Sprintf(`{"sequence":%d}`, sequence)); err != nil {
			t.Fatalf("insert Activity event %d: %v", sequence, err)
		}
		if expired {
			_, err = pool.Exec(ctx, `
				INSERT INTO event_outbox(id,project_id,event_id,status,attempts,locked_at,locked_by,available_at)
				VALUES($1,$2,$3,$4,1,NOW()-INTERVAL '2 minutes','expired-worker',NOW()-INTERVAL '2 minutes')
			`, outboxID, createdProject.ID, eventID, status)
		} else {
			_, err = pool.Exec(ctx, `
				INSERT INTO event_outbox(id,project_id,event_id,status)
				VALUES($1,$2,$3,$4)
			`, outboxID, createdProject.ID, eventID, status)
		}
		if err != nil {
			t.Fatalf("insert Event Outbox row %d: %v", sequence, err)
		}
		return eventID, outboxID
	}

	eventID, outboxID := insertOutboxEvent(1, "PENDING", false)
	worker, err := NewOutboxWorker(pool, "outbox-integration-worker", 10*time.Millisecond, nil)
	if err != nil {
		t.Fatal(err)
	}
	published, err := worker.RunOnce(ctx)
	if err != nil || published != 1 {
		t.Fatalf("RunOnce() published=%d error=%v, want one committed notification", published, err)
	}
	readNotification := func() outboxNotificationPayload {
		t.Helper()
		waitCtx, waitCancel := context.WithTimeout(ctx, 3*time.Second)
		defer waitCancel()
		notification, err := listener.WaitForNotification(waitCtx)
		if err != nil {
			t.Fatalf("wait for committed Activity notification: %v", err)
		}
		if notification.Channel != NotificationChannel {
			t.Fatalf("notification channel=%q, want %q", notification.Channel, NotificationChannel)
		}
		var payload outboxNotificationPayload
		if err := json.Unmarshal([]byte(notification.Payload), &payload); err != nil {
			t.Fatalf("decode notification payload %q: %v", notification.Payload, err)
		}
		return payload
	}
	first := readNotification()
	if first.EventID != eventID || first.ProjectID != createdProject.ID || first.Sequence != 1 || first.EventType != "OUTBOX_INTEGRATION_EVENT" {
		t.Fatalf("unexpected first notification payload: %+v", first)
	}
	var status string
	var attempts int
	var unlocked bool
	if err := pool.QueryRow(ctx, `
		SELECT status,attempts,locked_at IS NULL AND locked_by IS NULL
		FROM event_outbox WHERE id=$1
	`, outboxID).Scan(&status, &attempts, &unlocked); err != nil {
		t.Fatal(err)
	}
	if status != "PUBLISHED" || attempts != 1 || !unlocked {
		t.Fatalf("first Outbox row status=%s attempts=%d unlocked=%v", status, attempts, unlocked)
	}

	expiredEventID, expiredOutboxID := insertOutboxEvent(2, "PUBLISHING", true)
	published, err = worker.RunOnce(ctx)
	if err != nil || published != 1 {
		t.Fatalf("RunOnce() did not reclaim expired lock: published=%d error=%v", published, err)
	}
	second := readNotification()
	if second.EventID != expiredEventID || second.ProjectID != createdProject.ID || second.Sequence != 2 || second.EventType != "OUTBOX_INTEGRATION_EVENT" {
		t.Fatalf("unexpected recovered notification payload: %+v", second)
	}
	if err := pool.QueryRow(ctx, `
		SELECT status,attempts,locked_at IS NULL AND locked_by IS NULL
		FROM event_outbox WHERE id=$1
	`, expiredOutboxID).Scan(&status, &attempts, &unlocked); err != nil {
		t.Fatal(err)
	}
	if status != "PUBLISHED" || attempts != 2 || !unlocked {
		t.Fatalf("reclaimed Outbox row status=%s attempts=%d unlocked=%v", status, attempts, unlocked)
	}

	published, err = worker.RunOnce(ctx)
	if err != nil || published != 0 {
		t.Fatalf("empty Outbox pass published=%d error=%v, want zero", published, err)
	}
}
