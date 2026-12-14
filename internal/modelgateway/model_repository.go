package modelgateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shihao101/guiche/internal/identity"
)

func (r *PostgresRepository) CreateModel(ctx context.Context, item Model) error {
	capabilities, err := json.Marshal(item.Capabilities)
	if err != nil {
		return fmt.Errorf("encode model capabilities: %w", err)
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO model_configs (
			id, provider_id, model_name, display_name, capabilities,
			context_window, max_output_tokens, routing_priority, enabled, capability_source
		) VALUES ($1, $2, $3, $4, $5, NULLIF($6, 0), NULLIF($7, 0), $8, $9, $10)
	`, item.ID, item.ProviderID, item.Name, item.DisplayName, capabilities,
		item.ContextWindow, item.MaxOutputTokens, item.RoutingPriority, item.Enabled, item.CapabilitySource)
	if err != nil {
		return fmt.Errorf("create model configuration: %w", err)
	}
	return nil
}

func (r *PostgresRepository) ListModels(ctx context.Context, providerID string) ([]Model, error) {
	rows, err := r.pool.Query(ctx, modelSelect+`
		WHERE ($1::text = '' OR provider_id::text = $1::text)
		ORDER BY routing_priority DESC, display_name, id
	`, providerID)
	if err != nil {
		return nil, fmt.Errorf("list model configurations: %w", err)
	}
	defer rows.Close()
	items := make([]Model, 0)
	for rows.Next() {
		item, err := scanModel(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate model configurations: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) GetModel(ctx context.Context, modelID string) (Model, error) {
	item, err := scanModel(r.pool.QueryRow(ctx, modelSelect+` WHERE m.id = $1`, modelID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Model{}, ErrModelNotFound
	}
	if err != nil {
		return Model{}, fmt.Errorf("get model configuration: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) UpdateModel(ctx context.Context, item Model) error {
	capabilities, err := json.Marshal(item.Capabilities)
	if err != nil {
		return fmt.Errorf("encode model capabilities: %w", err)
	}
	command, err := r.pool.Exec(ctx, `
		UPDATE model_configs
		SET display_name = $2, capabilities = $3, context_window = NULLIF($4, 0),
		    max_output_tokens = NULLIF($5, 0), routing_priority = $6,
		    enabled = $7, capability_source = $8, updated_at = NOW()
		WHERE id = $1
	`, item.ID, item.DisplayName, capabilities, item.ContextWindow,
		item.MaxOutputTokens, item.RoutingPriority, item.Enabled, item.CapabilitySource)
	if err != nil {
		return fmt.Errorf("update model configuration: %w", err)
	}
	if command.RowsAffected() == 0 {
		return ErrModelNotFound
	}
	return nil
}

func (r *PostgresRepository) DeleteModel(ctx context.Context, modelID string) error {
	command, err := r.pool.Exec(ctx, "DELETE FROM model_configs WHERE id = $1", modelID)
	if err != nil {
		return fmt.Errorf("delete model configuration: %w", err)
	}
	if command.RowsAffected() == 0 {
		return ErrModelNotFound
	}
	return nil
}

const modelSelect = `
	SELECT m.id::text, m.provider_id::text, m.model_name, m.display_name, m.capabilities,
	       COALESCE(m.context_window, 0), COALESCE(m.max_output_tokens, 0),
	       m.routing_priority, m.enabled, m.capability_source, m.capability_verified_at,
	       m.created_at, m.updated_at
	FROM model_configs m
`

func scanModel(row interface{ Scan(...any) error }) (Model, error) {
	var item Model
	var capabilities []byte
	err := row.Scan(&item.ID, &item.ProviderID, &item.Name, &item.DisplayName, &capabilities,
		&item.ContextWindow, &item.MaxOutputTokens, &item.RoutingPriority, &item.Enabled,
		&item.CapabilitySource, &item.CapabilityVerifiedAt, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return Model{}, err
	}
	if err := json.Unmarshal(capabilities, &item.Capabilities); err != nil {
		return Model{}, fmt.Errorf("decode model capabilities: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) RecordInvocation(ctx context.Context, item InvocationRecord) error {
	_, err := r.pool.Exec(ctx, `
		INSERT INTO llm_invocations (
			id, request_id, project_id, run_id, turn_id, task_id, agent_execution_id,
			provider_id, model_config_id, task_profile, routing_policy_version,
			capability_snapshot, invocation_status, started_at, finished_at,
			input_tokens, output_tokens, total_tokens, latency_ms, error_code, error_summary
		) VALUES (
			$1, $2, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid,
			NULLIF($5, '')::uuid, NULLIF($6, '')::uuid, NULLIF($7, '')::uuid,
			$8, $9, $10, 'routing-v1', '{}'::jsonb, $11, $12, $13,
			$14, $15, $16, $17, NULLIF($18, ''), NULLIF($19, '')
		)
	`, item.ID, item.RequestID, item.ProjectID, item.RunID, item.TurnID, item.TaskID,
		item.AgentExecutionID, item.ProviderID, item.ModelID, item.TaskProfile,
		item.Status, item.StartedAt, nullableTime(item.FinishedAt),
		nullableToken(item.InputTokens), nullableToken(item.OutputTokens),
		nullableToken(item.TotalTokens), nullableInt(item.LatencyMillis),
		item.ErrorCode, item.ErrorSummary)
	if err != nil {
		return fmt.Errorf("record model invocation: %w", err)
	}
	return nil
}

func (r *PostgresRepository) RecordUsage(ctx context.Context, item UsageRecord) error {
	usageID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO model_usage (
			id, project_id, model_config_id, runtime_run_id, runtime_turn_id,
			task_id, agent_run_id, operation_type, input_tokens,
			output_tokens, duration_ms, status
		) VALUES (
			$1, $2, $3, NULLIF($4, '')::uuid, NULLIF($5, '')::uuid,
			NULLIF($6, '')::uuid, NULLIF($7, '')::uuid, 'GENERATE',
			$8, $9, $10, $11
		)
	`, usageID, item.ProjectID, item.ModelID, item.RunID, item.TurnID,
		item.TaskID, item.AgentRunID, item.InputTokens, item.OutputTokens,
		item.DurationMS, item.Status)
	if err != nil {
		return fmt.Errorf("record model token usage: %w", err)
	}
	return nil
}

func nullableToken(value int64) any {
	if value == 0 {
		return nil
	}
	return value
}
func nullableInt(value int64) any {
	if value == 0 {
		return nil
	}
	return value
}

func nullableTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}
