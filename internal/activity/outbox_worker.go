package activity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const NotificationChannel = "guiche_activity_events"

type OutboxWorker struct {
	pool         *pgxpool.Pool
	workerID     string
	batchSize    int
	pollInterval time.Duration
	logger       *slog.Logger
}

func NewOutboxWorker(pool *pgxpool.Pool, workerID string, pollInterval time.Duration, logger *slog.Logger) (*OutboxWorker, error) {
	if pool == nil || workerID == "" {
		return nil, errors.New("Activity Outbox Worker requires PostgreSQL and a worker ID")
	}
	if pollInterval <= 0 {
		pollInterval = time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &OutboxWorker{
		pool: pool, workerID: workerID, batchSize: 100,
		pollInterval: pollInterval, logger: logger,
	}, nil
}

// Run publishes committed activity events through PostgreSQL NOTIFY. Notifications
// are emitted in the same transaction that marks outbox rows PUBLISHED, so a
// rollback leaves the events available for a later delivery attempt.
func (w *OutboxWorker) Run(ctx context.Context) error {
	ticker := time.NewTicker(w.pollInterval)
	defer ticker.Stop()
	for {
		published, err := w.RunOnce(ctx)
		if err != nil && !errors.Is(err, context.Canceled) {
			w.logger.ErrorContext(ctx, "Activity Outbox iteration failed",
				slog.String("worker_id", w.workerID), slog.Any("error", err))
		}
		if published > 0 {
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (w *OutboxWorker) RunOnce(ctx context.Context) (int, error) {
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin Activity Outbox publish transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	rows, err := tx.Query(ctx, `
		SELECT outbox.id::text, outbox.project_id::text, outbox.event_id::text,
		       event.sequence_no, event.event_type
		FROM event_outbox outbox
		JOIN activity_events event
		  ON event.id = outbox.event_id AND event.project_id = outbox.project_id
		WHERE (
			(outbox.status IN ('PENDING', 'FAILED') AND outbox.available_at <= NOW())
			OR (outbox.status = 'PUBLISHING' AND outbox.locked_at < NOW() - INTERVAL '1 minute')
		)
		ORDER BY outbox.created_at, outbox.id
		LIMIT $1
		FOR UPDATE OF outbox SKIP LOCKED
	`, w.batchSize)
	if err != nil {
		return 0, fmt.Errorf("claim Activity Outbox events: %w", err)
	}
	type pendingEvent struct {
		outboxID string
		projectID string
		eventID string
		sequence int64
		eventType string
	}
	pending := make([]pendingEvent, 0, w.batchSize)
	for rows.Next() {
		var item pendingEvent
		if err := rows.Scan(&item.outboxID, &item.projectID, &item.eventID, &item.sequence, &item.eventType); err != nil {
			rows.Close()
			return 0, fmt.Errorf("scan Activity Outbox event: %w", err)
		}
		pending = append(pending, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, fmt.Errorf("iterate Activity Outbox events: %w", err)
	}
	rows.Close()

	for _, item := range pending {
		if _, err := tx.Exec(ctx, `
			UPDATE event_outbox
			SET status = 'PUBLISHING', attempts = attempts + 1,
			    locked_at = NOW(), locked_by = $2
			WHERE id = $1
		`, item.outboxID, w.workerID); err != nil {
			return 0, fmt.Errorf("mark Activity Outbox event as publishing: %w", err)
		}
		payload, err := json.Marshal(map[string]any{
			"event_id": item.eventID, "project_id": item.projectID,
			"sequence": item.sequence, "event_type": item.eventType,
		})
		if err != nil {
			return 0, fmt.Errorf("encode Activity Outbox notification: %w", err)
		}
		if _, err := tx.Exec(ctx, "SELECT pg_notify($1, $2)", NotificationChannel, string(payload)); err != nil {
			return 0, fmt.Errorf("publish Activity Outbox notification: %w", err)
		}
		command, err := tx.Exec(ctx, `
			UPDATE event_outbox
			SET status = 'PUBLISHED', published_at = NOW(),
			    locked_at = NULL, locked_by = NULL,
			    last_error_code = NULL, last_error_summary = NULL
			WHERE id = $1 AND status = 'PUBLISHING' AND locked_by = $2
		`, item.outboxID, w.workerID)
		if err != nil {
			return 0, fmt.Errorf("finalize Activity Outbox event: %w", err)
		}
		if command.RowsAffected() != 1 {
			return 0, fmt.Errorf("Activity Outbox event %s lost its publish lock", item.outboxID)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit Activity Outbox notifications: %w", err)
	}
	return len(pending), nil
}
