package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/identity"
)

var (
	ErrRunNotFound               = errors.New("runtime run not found")
	ErrRunNotAuthorized          = errors.New("runtime run is not authorized")
	ErrRunNotReady               = errors.New("engagement is not ready for execution")
	ErrAuthorizationLost         = errors.New("active authorization or included target scope is missing")
	ErrRunLeaseLost              = errors.New("runtime run lease is expired or no longer owned by this worker")
	ErrInvalidTransition         = errors.New("runtime run state transition is invalid")
	ErrDuplicateRequest          = errors.New("idempotency key was already used for a different command")
	ErrPlanInvalid               = errors.New("AI plan proposal did not pass deterministic validation")
	ErrBudgetExhausted           = errors.New("runtime budget exhausted")
	ErrBudgetReservationNotFound = errors.New("runtime budget reservation not found")
	ErrBudgetSettlementInvalid   = errors.New("runtime budget settlement is invalid")
)

type PostgresRepository struct {
	pool *pgxpool.Pool
	defaultAgentBudget map[string]int64
	defaultRunBudget map[string]int64
}

func NewPostgresRepository(pool *pgxpool.Pool, configuredDefaults ...map[string]int64) (*PostgresRepository, error) {
	if pool == nil {
		return nil, errors.New("runtime PostgreSQL pool is required")
	}
	defaults := map[string]int64{
		"max_duration_seconds": 900, "max_iterations": 4, "max_tool_calls": 12,
		"max_model_calls": 8, "max_retries": 2, "max_concurrency": 1,
		"max_output_bytes": 8 << 20, "max_cpu_millis": 120000,
		"max_memory_bytes": 536870912, "max_disk_bytes": 104857600,
		"max_model_tokens_per_call": 12000, "max_plan_output_tokens": 4000, "max_analysis_output_tokens": 6000,
	}
	if len(configuredDefaults) > 0 {
		for key, value := range configuredDefaults[0] { defaults[key] = value }
	}
	runDefaults := defaultRunBudgets()
	if len(configuredDefaults) > 1 {
		for key, value := range configuredDefaults[1] { runDefaults[key] = value }
	}
	return &PostgresRepository{pool: pool, defaultAgentBudget: defaults, defaultRunBudget: runDefaults}, nil
}

func (r *PostgresRepository) StartUserRun(ctx context.Context, userID string, input StartRunInput) (RuntimeRun, error) {
	input.Objective = strings.TrimSpace(input.Objective)
	if userID == "" || input.ProjectID == "" || input.EngagementID == "" ||
		input.Objective == "" || len(input.Objective) > 12000 {
		return RuntimeRun{}, ErrPlanInvalid
	}
	if input.IdempotencyKey == "" {
		generated, err := identity.NewOpaqueToken(24)
		if err != nil {
			return RuntimeRun{}, err
		}
		input.IdempotencyKey = generated
	}
	if len(input.IdempotencyKey) > 128 {
		return RuntimeRun{}, ErrPlanInvalid
	}

	runID, err := identity.NewUUID()
	if err != nil {
		return RuntimeRun{}, err
	}
	commandID, err := identity.NewUUID()
	if err != nil {
		return RuntimeRun{}, err
	}
	turnID, err := identity.NewUUID()
	if err != nil {
		return RuntimeRun{}, err
	}
	auditID, err := identity.NewUUID()
	if err != nil {
		return RuntimeRun{}, err
	}

	budgets := mergeRunBudgets(defaultRunBudgets(), r.defaultRunBudget)
	budgetPolicy, _ := json.Marshal(budgets)
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return RuntimeRun{}, fmt.Errorf("begin runtime run creation: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var workspaceID, engagementName, authorizationID string
	err = tx.QueryRow(ctx, `
		SELECT p.workspace_id::text, e.name, e.authorization_id::text
		FROM projects p
		JOIN engagements e ON e.project_id = p.id
		JOIN authorizations a ON a.id = e.authorization_id AND a.project_id = e.project_id
		WHERE p.id = $1
		  AND e.id = $2
		  AND p.status = 'ACTIVE'
		  AND e.status = 'READY'
		  AND a.status = 'ACTIVE'
		  AND a.confirmed_by_user_id IS NOT NULL
		  AND a.confirmed_at IS NOT NULL
		  AND a.valid_from <= NOW()
		  AND (a.valid_until IS NULL OR a.valid_until > NOW())
		  AND EXISTS (
			SELECT 1 FROM authorization_scopes scope
			WHERE scope.authorization_id = a.id
			  AND scope.project_id = p.id
			  AND scope.scope_action = 'INCLUDE'
		  )
		  AND (
			EXISTS (
				SELECT 1 FROM workspace_members wm
				JOIN role_permissions rp ON rp.role_id = wm.role_id
				JOIN permissions permission ON permission.id = rp.permission_id
				WHERE wm.workspace_id = p.workspace_id
				  AND wm.user_id = $3
				  AND wm.status = 'ACTIVE'
				  AND permission.permission_key = 'assessment.execute'
			)
			OR EXISTS (
				SELECT 1 FROM project_members pm
				JOIN role_permissions rp ON rp.role_id = pm.role_id
				JOIN permissions permission ON permission.id = rp.permission_id
				WHERE pm.project_id = p.id
				  AND pm.user_id = $3
				  AND pm.status = 'ACTIVE'
				  AND permission.permission_key = 'assessment.execute'
			)
		  )
		FOR UPDATE OF p, e, a
	`, input.ProjectID, input.EngagementID, userID).Scan(&workspaceID, &engagementName, &authorizationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return RuntimeRun{}, ErrAuthorizationLost
	}
	if err != nil {
		return RuntimeRun{}, fmt.Errorf("validate runtime start permission and authorization: %w", err)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO commands (
			id, project_id, engagement_id, command_mode, input, status,
			idempotency_key, initiated_by_user_id
		) VALUES ($1, $2, $3, 'QUEUED', $4, 'ACCEPTED', $5, $6)
	`, commandID, input.ProjectID, input.EngagementID, input.Objective, input.IdempotencyKey, userID)
	if err != nil {
		return RuntimeRun{}, fmt.Errorf("persist human runtime command: %w", err)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO runtime_runs (
			id, project_id, engagement_id, owner_user_id, source_type,
			source_command_id, status, objective, budget_policy
		) VALUES ($1, $2, $3, $4, 'USER_COMMAND', $5, 'QUEUED', $6, $7)
	`, runID, input.ProjectID, input.EngagementID, userID, commandID, input.Objective, budgetPolicy)
	if err != nil {
		return RuntimeRun{}, fmt.Errorf("create runtime run with human provenance: %w", err)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO runtime_turns (
			id, runtime_run_id, project_id, turn_number, turn_type,
			source_command_id, initiating_user_id, status, input_summary
		) VALUES ($1, $2, $3, 1, 'USER_INSTRUCTION', $4, $5, 'RECEIVED', $6)
	`, turnID, runID, input.ProjectID, commandID, userID, input.Objective)
	if err != nil {
		return RuntimeRun{}, fmt.Errorf("create initial user instruction turn: %w", err)
	}

	for resource, maximum := range budgets {
		if resource == "PLANNING_MODEL_TOKENS_PER_CALL" || resource == "PLANNING_OUTPUT_TOKENS" {
			continue // Planner call settings are configuration, not cumulative Run counter resources.
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO runtime_budget_counters (runtime_run_id, project_id, resource_type, max_amount)
			VALUES ($1, $2, $3, $4)
		`, runID, input.ProjectID, resource, maximum); err != nil {
			return RuntimeRun{}, fmt.Errorf("initialize runtime budget %s: %w", resource, err)
		}
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO system_audit_events (
			id, actor_type, actor_id, action, subject_type, subject_id,
			project_id_snapshot, outcome, reason_code, metadata
		) VALUES (
			$1, 'USER', $2, 'RUNTIME_RUN_CREATED', 'RUNTIME_RUN', $3,
			$4, 'SUCCESS', 'HUMAN_COMMAND_AUTHORIZED',
			jsonb_build_object('engagement_id', $5::text, 'authorization_id', $6::text, 'command_id', $7::text)
		)
	`, auditID, userID, runID, input.ProjectID, input.EngagementID, authorizationID, commandID)
	if err != nil {
		return RuntimeRun{}, fmt.Errorf("audit runtime run creation: %w", err)
	}
	if err := appendRuntimeEvent(ctx, tx, input.ProjectID, input.EngagementID, "", "RUNTIME_RUN_CREATED",
		"已创建授权范围内的 AI 运行，等待 Orchestrator 规划。", map[string]any{
			"run_id": runID, "command_id": commandID, "engagement_name": engagementName,
		}); err != nil {
		return RuntimeRun{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return RuntimeRun{}, fmt.Errorf("commit runtime run creation: %w", err)
	}
	return r.GetRun(ctx, userID, input.ProjectID, runID)
}

func (r *PostgresRepository) GetRun(ctx context.Context, userID, projectID, runID string) (RuntimeRun, error) {
	item, err := scanRuntimeRun(r.pool.QueryRow(ctx, runtimeRunSelect+`
		WHERE rr.id = $1
		  AND rr.project_id = $2
		  AND (
			rr.owner_user_id = $3
			OR EXISTS (
				SELECT 1 FROM workspace_members wm
				JOIN role_permissions rp ON rp.role_id = wm.role_id
				JOIN permissions permission ON permission.id = rp.permission_id
				WHERE wm.workspace_id = p.workspace_id
				  AND wm.user_id = $3
				  AND wm.status = 'ACTIVE'
				  AND permission.permission_key = 'project.read'
			)
			OR EXISTS (
				SELECT 1 FROM project_members pm
				JOIN role_permissions rp ON rp.role_id = pm.role_id
				JOIN permissions permission ON permission.id = rp.permission_id
				WHERE pm.project_id = rr.project_id
				  AND pm.user_id = $3
				  AND pm.status = 'ACTIVE'
				  AND permission.permission_key = 'project.read'
			)
		  )
	`, runID, projectID, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return RuntimeRun{}, ErrRunNotFound
	}
	if err != nil {
		return RuntimeRun{}, fmt.Errorf("get runtime run: %w", err)
	}
	return item, nil
}

func defaultRunBudgets() map[string]int64 {
	return map[string]int64{
		"TOTAL_RUNTIME_SECONDS": 14400,
		"MODEL_CALLS":           100,
		"MODEL_TOKENS":          200000,
		"TOOL_CALLS":            80,
		"AGENT_COUNT":           12,
		"AGENT_DEPTH":           2,
		"REPLAN_COUNT":          3,
		"RETRY_COUNT":           5,
		"CONCURRENCY":           3,
		"OUTPUT_BYTES":          52428800,
		"PLANNING_MODEL_TOKENS_PER_CALL": 16000,
		"PLANNING_OUTPUT_TOKENS": 6000,
	}
}

func mergeRunBudgets(defaults, configured map[string]int64) map[string]int64 {
	merged := make(map[string]int64, len(defaults)+len(configured))
	for key, value := range defaults { merged[key] = value }
	for key, value := range configured { merged[key] = value }
	return merged
}

const runtimeRunSelect = `
	SELECT rr.id::text, rr.project_id::text, rr.engagement_id::text,
	       rr.owner_user_id::text, rr.source_type, rr.status, rr.objective,
	       COALESCE(rr.current_plan_revision_id::text, ''),
	       rr.budget_policy, rr.usage_summary, rr.created_at, rr.updated_at,
	       rr.started_at, rr.completed_at,
	       COALESCE(rr.last_error_code, ''), COALESCE(rr.last_error_summary, '')
	FROM runtime_runs rr
	JOIN projects p ON p.id = rr.project_id
`

func scanRuntimeRun(row interface{ Scan(...any) error }) (RuntimeRun, error) {
	var item RuntimeRun
	var budgetPolicy, usageSummary []byte
	err := row.Scan(
		&item.ID, &item.ProjectID, &item.EngagementID, &item.OwnerUserID,
		&item.SourceType, &item.Status, &item.Objective, &item.CurrentPlanRevisionID,
		&budgetPolicy, &usageSummary, &item.CreatedAt, &item.UpdatedAt,
		&item.StartedAt, &item.CompletedAt, &item.LastErrorCode, &item.LastErrorSummary,
	)
	if err != nil {
		return RuntimeRun{}, err
	}
	if err := json.Unmarshal(budgetPolicy, &item.BudgetPolicy); err != nil {
		return RuntimeRun{}, fmt.Errorf("decode runtime budget policy: %w", err)
	}
	if err := json.Unmarshal(usageSummary, &item.UsageSummary); err != nil {
		return RuntimeRun{}, fmt.Errorf("decode runtime usage summary: %w", err)
	}
	if item.BudgetPolicy == nil {
		item.BudgetPolicy = map[string]int64{}
	}
	if item.UsageSummary == nil {
		item.UsageSummary = map[string]int64{}
	}
	return item, nil
}

func appendRuntimeEvent(ctx context.Context, tx pgx.Tx, projectID, engagementID, taskID, eventType, summary string, detail map[string]any, references ...string) error {
	agentRunID, toolRunID := "", ""
	if len(references) > 0 {
		agentRunID = references[0]
	}
	if len(references) > 1 {
		toolRunID = references[1]
	}
	encoded, err := json.Marshal(detail)
	if err != nil {
		return fmt.Errorf("encode runtime activity event: %w", err)
	}
	eventID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	outboxID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	var sequence int64
	if err := tx.QueryRow(ctx, `
		UPDATE projects
		SET event_sequence = event_sequence + 1, updated_at = NOW()
		WHERE id = $1 AND status = 'ACTIVE'
		RETURNING event_sequence
	`, projectID).Scan(&sequence); err != nil {
		return fmt.Errorf("allocate project event sequence: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO activity_events (
			id, project_id, engagement_id, task_id, agent_run_id, tool_run_id,
			sequence_no, event_type, severity, summary, detail, occurred_at
		) VALUES ($1, $2, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid,
		          NULLIF($5, '')::uuid, NULLIF($6, '')::uuid,
		          $7, $8, 'NOTICE', $9, $10, NOW())
	`, eventID, projectID, engagementID, taskID, agentRunID, toolRunID, sequence, eventType, summary, encoded)
	if err != nil {
		return fmt.Errorf("persist runtime activity event: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO event_outbox (id, project_id, event_id, status)
		VALUES ($1, $2, $3, 'PENDING')
	`, outboxID, projectID, eventID)
	if err != nil {
		return fmt.Errorf("create runtime event outbox record: %w", err)
	}
	return nil
}

var _ Repository = (*PostgresRepository)(nil)
