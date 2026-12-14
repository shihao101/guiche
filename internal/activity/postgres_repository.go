package activity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) (*PostgresRepository, error) {
	if pool == nil {
		return nil, errors.New("Activity Repository PostgreSQL pool is required")
	}
	return &PostgresRepository{pool: pool}, nil
}

func (r *PostgresRepository) ListProjectEvents(
	ctx context.Context,
	projectID string,
	afterSequence int64,
	limit int,
) ([]Event, error) {
	if projectID == "" || afterSequence < 0 {
		return nil, ErrInvalidQuery
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id::text, project_id::text,
		       COALESCE(engagement_id::text, ''),
		       COALESCE(task_id::text, ''),
		       COALESCE(agent_run_id::text, ''),
		       COALESCE(tool_run_id::text, ''),
		       sequence_no, event_type, severity, summary, detail, occurred_at
		FROM activity_events
		WHERE project_id = $1 AND sequence_no > $2
		ORDER BY sequence_no
		LIMIT $3
	`, projectID, afterSequence, limit)
	if err != nil {
		return nil, fmt.Errorf("query Project activity events: %w", err)
	}
	defer rows.Close()
	items := make([]Event, 0)
	for rows.Next() {
		var item Event
		var raw []byte
		err := rows.Scan(
			&item.ID, &item.ProjectID, &item.EngagementID,
			&item.TaskID, &item.AgentRunID, &item.ToolRunID,
			&item.Sequence, &item.Type, &item.Severity, &item.Summary,
			&raw, &item.OccurredAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scan Project activity event: %w", err)
		}
		if err := json.Unmarshal(raw, &item.Detail); err != nil {
			return nil, fmt.Errorf("decode Project activity event detail: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Project activity events: %w", err)
	}
	return items, nil
}

var _ Repository = (*PostgresRepository)(nil)
var _ = pgx.ErrNoRows
