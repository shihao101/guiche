package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shihao101/guiche/internal/identity"
)

func (r *PostgresRepository) ClaimNextTask(ctx context.Context, workerID string, leaseTTLSeconds int) (*TaskLease, error) {
	if workerID == "" || leaseTTLSeconds < 1 {
		return nil, errors.New("worker ID and task lease TTL between 5 and 300 seconds are required")
	}
	token, err := identity.NewOpaqueToken(32)
	if err != nil {
		return nil, fmt.Errorf("generate task lease token: %w", err)
	}
	tokenHash := sha256.Sum256([]byte(token))
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin task claim: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var lease TaskLease
	var profileVersion string
	var targetsJSON, capabilitiesJSON, agentCapabilitiesJSON, profileSnapshotJSON, profileBudgetJSON []byte
	budgetDefaultsJSON, budgetErr := json.Marshal(r.defaultAgentBudget)
	if budgetErr != nil { return nil, fmt.Errorf("encode configured Agent budget defaults: %w", budgetErr) }
	err = tx.QueryRow(ctx, `
		SELECT task.id::text, COALESCE(task.parent_task_id::text,''), COALESCE(parent_agent.id::text,''),
		       task.task_type, task.project_id::text, task.runtime_run_id::text,
		       task.engagement_id::text, COALESCE(run.source_control_turn_id::text, ''), run.owner_user_id::text,
		       task.title, COALESCE(task.domain, ''), COALESCE(task.suggested_agent_role, ''),
		       task.target_refs, task.required_capabilities,
		       CASE WHEN profile.is_dynamic THEN profile.requested_capabilities ELSE task.required_capabilities END,
		       profile.id::text, profile.version,
		       jsonb_build_object(
				'id', profile.id::text, 'name', profile.name, 'version', profile.version,
				'description', profile.description, 'dynamic_instructions', profile.dynamic_instructions,
				'input_schema', profile.input_schema, 'output_schema', profile.output_schema,
				'budget_defaults', jsonb_build_object(
				'max_duration_seconds', COALESCE(($1::jsonb->>'max_duration_seconds')::bigint, budget.max_duration_seconds),
				'max_iterations', COALESCE(($1::jsonb->>'max_iterations')::bigint, budget.max_iterations),
				'max_tool_calls', COALESCE(($1::jsonb->>'max_tool_calls')::bigint, budget.max_tool_calls),
				'max_model_calls', COALESCE(($1::jsonb->>'max_model_calls')::bigint, budget.max_model_calls),
				'max_retries', COALESCE(($1::jsonb->>'max_retries')::bigint, budget.max_retries),
				'max_concurrency', COALESCE(($1::jsonb->>'max_concurrency')::bigint, budget.max_concurrency),
				'max_output_bytes', COALESCE(($1::jsonb->>'max_output_bytes')::bigint, budget.max_output_bytes),
				'max_cpu_millis', COALESCE(($1::jsonb->>'max_cpu_millis')::bigint, budget.max_cpu_millis),
				'max_memory_bytes', COALESCE(($1::jsonb->>'max_memory_bytes')::bigint, budget.max_memory_bytes),
				'max_disk_bytes', COALESCE(($1::jsonb->>'max_disk_bytes')::bigint, budget.max_disk_bytes),
				'max_model_tokens_per_call', ($1::jsonb->>'max_model_tokens_per_call')::bigint,
				'max_plan_output_tokens', ($1::jsonb->>'max_plan_output_tokens')::bigint,
				'max_analysis_output_tokens', ($1::jsonb->>'max_analysis_output_tokens')::bigint
			), 'is_dynamic', profile.is_dynamic,
				'base_profile_id', profile.base_profile_id,
				'base_definition', COALESCE(base_profile.name, profile.name),
				'base_definition_version', COALESCE(base_profile.version, profile.version),
				'required_capabilities', CASE WHEN profile.is_dynamic THEN profile.requested_capabilities ELSE task.required_capabilities END,
				'allowed_skills', profile.allowed_skills
			), jsonb_build_object(
				'max_duration_seconds', COALESCE(($1::jsonb->>'max_duration_seconds')::bigint, budget.max_duration_seconds),
				'max_iterations', COALESCE(($1::jsonb->>'max_iterations')::bigint, budget.max_iterations),
				'max_tool_calls', COALESCE(($1::jsonb->>'max_tool_calls')::bigint, budget.max_tool_calls),
				'max_model_calls', COALESCE(($1::jsonb->>'max_model_calls')::bigint, budget.max_model_calls),
				'max_retries', COALESCE(($1::jsonb->>'max_retries')::bigint, budget.max_retries),
				'max_concurrency', COALESCE(($1::jsonb->>'max_concurrency')::bigint, budget.max_concurrency),
				'max_output_bytes', COALESCE(($1::jsonb->>'max_output_bytes')::bigint, budget.max_output_bytes),
				'max_cpu_millis', COALESCE(($1::jsonb->>'max_cpu_millis')::bigint, budget.max_cpu_millis),
				'max_memory_bytes', COALESCE(($1::jsonb->>'max_memory_bytes')::bigint, budget.max_memory_bytes),
				'max_disk_bytes', COALESCE(($1::jsonb->>'max_disk_bytes')::bigint, budget.max_disk_bytes),
				'max_model_tokens_per_call', ($1::jsonb->>'max_model_tokens_per_call')::bigint,
				'max_plan_output_tokens', ($1::jsonb->>'max_plan_output_tokens')::bigint,
				'max_analysis_output_tokens', ($1::jsonb->>'max_analysis_output_tokens')::bigint
			)
		FROM tasks task
		JOIN runtime_runs run ON run.id = task.runtime_run_id
			AND run.project_id = task.project_id AND run.status = 'RUNNING'
		JOIN engagements engagement ON engagement.id = task.engagement_id
			AND engagement.project_id = task.project_id AND engagement.status IN ('READY', 'RUNNING')
		JOIN authorizations authz ON authz.id = engagement.authorization_id
			AND authz.project_id = engagement.project_id
			AND authz.status = 'ACTIVE'
			AND authz.confirmed_at IS NOT NULL
			AND authz.confirmed_by_user_id IS NOT NULL
			AND authz.valid_from <= NOW()
			AND (authz.valid_until IS NULL OR authz.valid_until > NOW())
		JOIN agent_profiles profile ON profile.name = task.suggested_agent_role
			AND profile.enabled = TRUE
			AND profile.domain IN (task.domain, 'GENERAL')
			AND (
				(profile.is_dynamic = FALSE AND profile.requested_capabilities @> task.required_capabilities)
				OR
				(profile.is_dynamic = TRUE AND task.required_capabilities @> profile.requested_capabilities)
			)
			AND (profile.project_id IS NULL OR
			     (profile.project_id = task.project_id AND profile.created_by_run_id = task.runtime_run_id))
		LEFT JOIN agent_profiles base_profile ON base_profile.id = profile.base_profile_id
			AND base_profile.project_id IS NULL AND base_profile.is_dynamic = FALSE
		LEFT JOIN task_budgets budget ON budget.task_id = task.id AND budget.project_id = task.project_id
		LEFT JOIN LATERAL (
			SELECT parent_agent.id
			FROM agent_runs parent_agent
			WHERE parent_agent.task_id=task.parent_task_id
			  AND parent_agent.project_id=task.project_id
			  AND parent_agent.runtime_run_id=task.runtime_run_id
			  AND parent_agent.status IN ('RUNNING','WAITING_MODEL','WAITING_TOOL')
			ORDER BY parent_agent.created_at DESC
			LIMIT 1
		) parent_agent ON TRUE
		WHERE task.runtime_run_id IS NOT NULL
		  AND task.next_attempt_at <= NOW()
		  AND (
			COALESCE(($1::jsonb->>'max_retries')::bigint, budget.max_retries, 0) <= 0
			OR task.attempt_count <= COALESCE(($1::jsonb->>'max_retries')::bigint, budget.max_retries, 0)
		  )
		  AND (
			task.status IN ('READY', 'CREATED')
			OR (
				task.status = 'RUNNING'
				AND EXISTS (
					SELECT 1 FROM task_leases expired_lease
					WHERE expired_lease.task_id = task.id
					  AND expired_lease.project_id = task.project_id
					  AND expired_lease.leased_until <= NOW()
				)
			)
		  )
		  AND NOT EXISTS (
			SELECT 1 FROM task_dependencies dependency
			JOIN tasks prerequisite ON prerequisite.id = dependency.depends_on_task_id
				AND prerequisite.project_id = dependency.project_id
			WHERE dependency.task_id = task.id
			  AND dependency.project_id = task.project_id
			  AND prerequisite.status <> 'COMPLETED'
		  )
		  AND NOT EXISTS (
			SELECT 1 FROM task_leases active_lease
			WHERE active_lease.task_id = task.id
			  AND active_lease.project_id = task.project_id
			  AND active_lease.leased_until > NOW()
		  )
		ORDER BY task.priority DESC, task.created_at, task.id
		LIMIT 1
		FOR UPDATE OF task SKIP LOCKED
	`, budgetDefaultsJSON).Scan(
		&lease.TaskID, &lease.ParentTaskID, &lease.ParentAgentRunID, &lease.TaskType,
		&lease.ProjectID, &lease.RuntimeRunID, &lease.EngagementID,
		&lease.ControlTurnID, &lease.OwnerUserID, &lease.TaskTitle, &lease.TaskDomain, &lease.TaskRole,
		&targetsJSON, &capabilitiesJSON, &agentCapabilitiesJSON, &lease.AgentProfileID, &profileVersion,
		&profileSnapshotJSON, &profileBudgetJSON,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("select ready authorized Task: %w", err)
	}
	if err := json.Unmarshal(targetsJSON, &lease.TaskTargets); err != nil {
		return nil, fmt.Errorf("decode Task target references: %w", err)
	}
	if err := json.Unmarshal(capabilitiesJSON, &lease.RequiredCapabilities); err != nil {
		return nil, fmt.Errorf("decode required Task capabilities: %w", err)
	}
	if err := json.Unmarshal(agentCapabilitiesJSON, &lease.AgentAllowedCapabilities); err != nil {
		return nil, fmt.Errorf("decode immutable Agent Capability subset: %w", err)
	}
	if len(lease.AgentAllowedCapabilities) == 0 {
		return nil, errors.New("Agent Profile snapshot has no effective Capability permissions")
	}
	var profileBudgetDefaults map[string]int64
	if err := json.Unmarshal(profileBudgetJSON, &profileBudgetDefaults); err != nil {
		return nil, fmt.Errorf("decode Agent execution budget snapshot: %w", err)
	}
	lease.AgentBudget = executionBudgetFromProfile(profileBudgetDefaults)

	var previousAgentRunID string
	oldLeaseErr := tx.QueryRow(ctx, `
		SELECT COALESCE(agent_run_id::text, '')
		FROM task_leases
		WHERE task_id = $1 AND project_id = $2 AND leased_until <= NOW()
		FOR UPDATE
	`, lease.TaskID, lease.ProjectID).Scan(&previousAgentRunID)
	if oldLeaseErr != nil && !errors.Is(oldLeaseErr, pgx.ErrNoRows) {
		return nil, fmt.Errorf("load expired Task lease generation: %w", oldLeaseErr)
	}
	if previousAgentRunID != "" {
		var previousParentAgentRunID string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(parent_agent_run_id::text,'') FROM agent_runs WHERE id=$1 AND project_id=$2`, previousAgentRunID, lease.ProjectID).Scan(&previousParentAgentRunID); err != nil {
			return nil, fmt.Errorf("load previous Agent parent lineage: %w", err)
		}
		if lease.ParentAgentRunID == "" { lease.ParentAgentRunID = previousParentAgentRunID }
		lease.ResumeFromAgentRunID = previousAgentRunID
		if err := releaseAgentConcurrencyInTx(ctx, tx, lease.RuntimeRunID, lease.ProjectID, previousAgentRunID); err != nil {
			return nil, err
		}
		_, err := tx.Exec(ctx, `
			UPDATE agent_runs
			SET status = 'TIMED_OUT', error_code = 'TASK_LEASE_EXPIRED',
			    error_summary = 'The prior Agent lease expired before task completion.',
			    completed_at = NOW()
			WHERE id = $1 AND project_id = $2
			  AND status IN ('INITIALIZING', 'RUNNING', 'WAITING_MODEL', 'WAITING_TOOL')
		`, previousAgentRunID, lease.ProjectID)
		if err != nil {
			return nil, fmt.Errorf("mark previous Agent Run timed out: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE control_agent_dispatches
			SET status = 'FAILED', completed_at = COALESCE(completed_at, NOW())
			WHERE agent_execution_id = $1 AND project_id = $2
			  AND status IN ('CREATED', 'QUEUED', 'RUNNING')
		`, previousAgentRunID, lease.ProjectID); err != nil {
			return nil, fmt.Errorf("close expired Agent Console Dispatch: %w", err)
		}
	}

	err = tx.QueryRow(ctx, `
		UPDATE tasks
		SET status = 'RUNNING',
		    attempt_count = attempt_count + 1,
		    lease_generation = lease_generation + 1,
		    started_at = COALESCE(started_at, NOW()),
		    updated_at = NOW()
		WHERE id = $1 AND project_id = $2
		  AND status IN ('READY', 'CREATED', 'RUNNING')
		RETURNING lease_generation
	`, lease.TaskID, lease.ProjectID).Scan(&lease.Generation)
	if err != nil {
		return nil, fmt.Errorf("advance Task lease fencing generation: %w", err)
	}

	agentRunID, err := identity.NewUUID()
	if err != nil {
		return nil, err
	}
	inputSnapshot, _ := json.Marshal(map[string]any{
		"runtime_run_id": lease.RuntimeRunID,
		"task_id": lease.TaskID,
		"target_refs": lease.TaskTargets,
		"required_capabilities": lease.RequiredCapabilities,
		"domain": lease.TaskDomain,
	})
	_, err = tx.Exec(ctx, `
		INSERT INTO agent_runs (
			id, project_id, engagement_id, task_id, parent_agent_run_id, resumes_agent_run_id, agent_profile_id,
			status, input_snapshot, prompt_version, runtime_run_id,
			definition_version, profile_snapshot, capability_snapshot, budget_snapshot,
			lease_generation, started_at
		) VALUES (
			$1, $2, $3, $4, NULLIF($5,'')::uuid, NULLIF($6,'')::uuid, $7, 'INITIALIZING', $8, $9, $10,
			$9, $11::jsonb, $12::jsonb, $13::jsonb, $14, NOW()
		)
	`, agentRunID, lease.ProjectID, lease.EngagementID, lease.TaskID,
		lease.ParentAgentRunID, lease.ResumeFromAgentRunID, lease.AgentProfileID, inputSnapshot, profileVersion, lease.RuntimeRunID,
		profileSnapshotJSON, agentCapabilitiesJSON, profileBudgetJSON, lease.Generation)
	if err != nil {
		return nil, fmt.Errorf("create Agent Run: %w", err)
	}
	if err := reserveAgentBudgetsInTx(ctx, tx, lease.RuntimeRunID, lease.ProjectID, lease.TaskID, agentRunID); err != nil {
		return nil, err
	}
	if lease.TaskType == "AGENT_DELEGATION" {
		if lease.ParentAgentRunID == "" {
			return nil, ErrAgentMessageUnavailable
		}
		var rowsAffected int64
		if lease.ResumeFromAgentRunID != "" {
			// Advance the current child execution pointer only along the direct
			// resumes_agent_run_id chain. The database trigger verifies that the
			// new Agent Run belongs to this exact child Task and Runtime.
			command, updateErr := tx.Exec(ctx, `
				UPDATE agent_delegations SET child_agent_run_id=$1,status='RUNNING'
				WHERE child_task_id=$2 AND child_agent_run_id=$3
				  AND project_id=$4 AND runtime_run_id=$5 AND status='RUNNING'
			`, agentRunID, lease.TaskID, lease.ResumeFromAgentRunID, lease.ProjectID, lease.RuntimeRunID)
			err = updateErr
			if updateErr == nil { rowsAffected = command.RowsAffected() }
		} else {
			command, updateErr := tx.Exec(ctx, `
				UPDATE agent_delegations SET child_agent_run_id=$1,status='RUNNING'
				WHERE child_task_id=$2 AND project_id=$3 AND runtime_run_id=$4 AND status='ACCEPTED'
			`, agentRunID, lease.TaskID, lease.ProjectID, lease.RuntimeRunID)
			err = updateErr
			if updateErr == nil { rowsAffected = command.RowsAffected() }
		}
		if err != nil { return nil, fmt.Errorf("bind delegated child Agent Run: %w", err) }
		if rowsAffected != 1 { return nil, ErrAgentMessageUnavailable }
	}
	if lease.ControlTurnID != "" {
		dispatchID, err := identity.NewUUID()
		if err != nil {
			return nil, err
		}
		command, err := tx.Exec(ctx, `
			INSERT INTO control_agent_dispatches (
				id, conversation_id, command_turn_id, project_id,
				agent_execution_id, agent_type, agent_name,
				assigned_objective, status
			)
			SELECT $1, turn.conversation_id, turn.id, $2,
			       $3, $4, $5, $6, 'QUEUED'
			FROM control_turns turn
			WHERE turn.id = $7
			  AND turn.project_id = $2
			  AND turn.status IN ('PLANNING', 'DISPATCHING', 'RUNNING')
		`, dispatchID, lease.ProjectID, agentRunID, lease.TaskDomain,
			lease.TaskRole, lease.TaskTitle, lease.ControlTurnID)
		if err != nil {
			return nil, fmt.Errorf("persist human-console Agent Dispatch: %w", err)
		}
		if command.RowsAffected() != 1 {
			return nil, ErrAuthorizationLost
		}
		if _, err := tx.Exec(ctx, `
			UPDATE control_turns SET status = 'DISPATCHING'
			WHERE id = $1 AND status IN ('PLANNING', 'DISPATCHING')
		`, lease.ControlTurnID); err != nil {
			return nil, fmt.Errorf("advance Control Turn to DISPATCHING: %w", err)
		}
		if err := appendControlTurnEventInTx(ctx, tx, lease.ControlTurnID,
			"AGENT_DISPATCH_QUEUED", map[string]any{
				"dispatch_id": dispatchID, "agent_run_id": agentRunID,
				"task_id": lease.TaskID, "agent_name": lease.TaskRole,
				"domain": lease.TaskDomain,
			}); err != nil {
			return nil, err
		}
		if lease.ResumeFromAgentRunID != "" {
			if err := appendControlTurnEventInTx(ctx, tx, lease.ControlTurnID,
				"AGENT_ATTEMPT_RESUMED", map[string]any{
					"task_id": lease.TaskID,
					"previous_agent_run_id": lease.ResumeFromAgentRunID,
					"agent_run_id": agentRunID,
					"lease_generation": lease.Generation,
				}); err != nil {
				return nil, err
			}
		}
	}

	var expiresAt time.Time
	if err := tx.QueryRow(ctx, `
		INSERT INTO task_leases (
			task_id, project_id, worker_id, lease_token_hash,
			lease_generation, leased_until, heartbeat_at, agent_run_id
		) VALUES ($1, $2, $3, $4, $5,
		          NOW() + ($6 * INTERVAL '1 second'), NOW(), $7)
		ON CONFLICT (task_id) DO UPDATE
		SET project_id = EXCLUDED.project_id,
		    worker_id = EXCLUDED.worker_id,
		    lease_token_hash = EXCLUDED.lease_token_hash,
		    lease_generation = EXCLUDED.lease_generation,
		    leased_until = EXCLUDED.leased_until,
		    heartbeat_at = NOW(),
		    agent_run_id = EXCLUDED.agent_run_id
		RETURNING leased_until
	`, lease.TaskID, lease.ProjectID, workerID, tokenHash[:], lease.Generation,
		leaseTTLSeconds, agentRunID).Scan(&expiresAt); err != nil {
		return nil, fmt.Errorf("persist fenced Task lease: %w", err)
	}

	lease.AgentRunID = agentRunID
	lease.WorkerID = workerID
	lease.Token = token
	lease.ExpiresAt = expiresAt
	if err := appendRuntimeEvent(ctx, tx, lease.ProjectID, lease.EngagementID, lease.TaskID,
		"AGENT_RUN_STARTED", "Agent 已领取 Task 并进入执行阶段。",
		map[string]any{
			"runtime_run_id": lease.RuntimeRunID, "task_id": lease.TaskID,
			"agent_run_id": agentRunID, "agent_role": lease.TaskRole,
			"worker_id": workerID, "lease_generation": lease.Generation,
		}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit Agent Run claim: %w", err)
	}
	return &lease, nil
}

func reserveAgentBudgetsInTx(
	ctx context.Context,
	tx pgx.Tx,
	runID, projectID, taskID, agentRunID string,
) error {
	var countID, concurrencyID string
	for _, item := range []struct {
		resource string
		target   *string
	}{
		{resource: "AGENT_COUNT", target: &countID},
		{resource: "CONCURRENCY", target: &concurrencyID},
	} {
		_, err := tx.Exec(ctx, `
			INSERT INTO runtime_budget_counters (runtime_run_id, project_id, resource_type, max_amount)
			VALUES ($1, $2, $3, 0)
			ON CONFLICT DO NOTHING
		`, runID, projectID, item.resource)
		if err != nil {
			return fmt.Errorf("initialize unlimited Agent %s counter: %w", item.resource, err)
		}
		id, err := identity.NewUUID()
		if err != nil {
			return err
		}
		command, err := tx.Exec(ctx, `
			UPDATE runtime_budget_counters
			SET used_amount = CASE WHEN $3 = 'AGENT_COUNT' THEN used_amount + 1 ELSE used_amount END,
			    reserved_amount = CASE WHEN $3 = 'CONCURRENCY' THEN reserved_amount + 1 ELSE reserved_amount END,
			    updated_at = NOW()
			WHERE runtime_run_id = $1 AND project_id = $2 AND resource_type = $3
			  AND (max_amount = 0 OR used_amount + reserved_amount + 1 <= max_amount)
		`, runID, projectID, item.resource)
		if err != nil {
			return fmt.Errorf("reserve Agent %s budget: %w", item.resource, err)
		}
		if command.RowsAffected() != 1 {
			return fmt.Errorf("%w: %s", ErrBudgetExhausted, item.resource)
		}
		status := "COMMITTED"
		var actual any = 1
		if item.resource == "CONCURRENCY" {
			status = "RESERVED"
			actual = nil
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO runtime_budget_reservations (
				id, runtime_run_id, project_id, task_id, agent_run_id,
				resource_type, reserved_amount, actual_amount, status, idempotency_key
			) VALUES ($1, $2, $3, $4, $5, $6, 1, $7, $8, $9)
		`, id, runID, projectID, taskID, agentRunID, item.resource, actual, status,
			"agent:"+agentRunID+":"+strings.ToLower(item.resource))
		if err != nil {
			return fmt.Errorf("persist Agent %s budget reservation: %w", item.resource, err)
		}
		*item.target = id
	}
	return nil
}

func releaseAgentConcurrencyInTx(ctx context.Context, tx pgx.Tx, runID, projectID, agentRunID string) error {
	rows, err := tx.Query(ctx, `
		SELECT id::text, reserved_amount
		FROM runtime_budget_reservations
		WHERE runtime_run_id = $1 AND project_id = $2 AND agent_run_id = $3
		  AND resource_type = 'CONCURRENCY' AND status = 'RESERVED'
		FOR UPDATE
	`, runID, projectID, agentRunID)
	if err != nil {
		return fmt.Errorf("load Agent concurrency reservations: %w", err)
	}
	type reservation struct {
		id string
		amount int64
	}
	reservations := make([]reservation, 0)
	for rows.Next() {
		var item reservation
		if err := rows.Scan(&item.id, &item.amount); err != nil {
			rows.Close()
			return err
		}
		reservations = append(reservations, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, item := range reservations {
		if _, err := tx.Exec(ctx, `
			UPDATE runtime_budget_counters
			SET reserved_amount = reserved_amount - $3, updated_at = NOW()
			WHERE runtime_run_id = $1 AND project_id = $2
			  AND resource_type = 'CONCURRENCY' AND reserved_amount >= $3
		`, runID, projectID, item.amount); err != nil {
			return fmt.Errorf("release Agent concurrency counter: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE runtime_budget_reservations
			SET status = 'RELEASED', updated_at = NOW()
			WHERE id = $1 AND status = 'RESERVED'
		`, item.id); err != nil {
			return fmt.Errorf("release Agent concurrency reservation: %w", err)
		}
	}
	return nil
}
func (r *PostgresRepository) HeartbeatTask(ctx context.Context, lease TaskLease, leaseTTLSeconds int) (TaskLease, error) {
	if leaseTTLSeconds < 1 {
		return TaskLease{}, errors.New("task heartbeat TTL must be between 5 and 300 seconds")
	}
	hash := sha256.Sum256([]byte(lease.Token))
	var expiresAt time.Time
	err := r.pool.QueryRow(ctx, `
		UPDATE task_leases
		SET leased_until = NOW() + ($6 * INTERVAL '1 second'), heartbeat_at = NOW()
		WHERE task_id = $1 AND project_id = $2
		  AND worker_id = $3 AND lease_token_hash = $4
		  AND lease_generation = $5 AND leased_until > NOW()
		  AND EXISTS (
			SELECT 1 FROM tasks task
			JOIN runtime_runs run ON run.id = task.runtime_run_id
			WHERE task.id = $1 AND task.project_id = $2
			  AND task.lease_generation = $5
			  AND task.status = 'RUNNING' AND run.status = 'RUNNING'
		  )
		RETURNING leased_until
	`, lease.TaskID, lease.ProjectID, lease.WorkerID, hash[:], lease.Generation, leaseTTLSeconds).Scan(&expiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return TaskLease{}, ErrTaskLeaseLost
	}
	if err != nil {
		return TaskLease{}, fmt.Errorf("heartbeat Task lease: %w", err)
	}
	lease.ExpiresAt = expiresAt
	return lease, nil
}

func (r *PostgresRepository) GetAgentTaskContext(ctx context.Context, lease TaskLease) (AgentTaskContext, error) {
	hash := sha256.Sum256([]byte(lease.Token))
	var valid bool
	err := r.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM task_leases lease
			JOIN tasks task ON task.id = lease.task_id AND task.project_id = lease.project_id
			JOIN runtime_runs run ON run.id = task.runtime_run_id AND run.project_id = task.project_id
			WHERE lease.task_id = $1 AND lease.project_id = $2
			  AND lease.worker_id = $3 AND lease.lease_token_hash = $4
			  AND lease.lease_generation = $5 AND lease.leased_until > NOW()
			  AND task.lease_generation = lease.lease_generation
			  AND task.status = 'RUNNING' AND run.status = 'RUNNING'
		)
	`, lease.TaskID, lease.ProjectID, lease.WorkerID, hash[:], lease.Generation).Scan(&valid)
	if err != nil {
		return AgentTaskContext{}, fmt.Errorf("verify Task lease before loading context: %w", err)
	}
	if !valid {
		return AgentTaskContext{}, ErrTaskLeaseLost
	}

	run, err := scanRuntimeRun(r.pool.QueryRow(ctx, runtimeRunSelect+`
		WHERE rr.id = $1 AND rr.project_id = $2
	`, lease.RuntimeRunID, lease.ProjectID))
	if err != nil {
		return AgentTaskContext{}, fmt.Errorf("load Agent Runtime Run: %w", err)
	}
	var result AgentTaskContext
	result.Run = run
	if run.CurrentPlanRevisionID != "" {
		if err := r.pool.QueryRow(ctx, `
			SELECT runtime_turn_id::text FROM plan_revisions
			WHERE id = $1 AND runtime_run_id = $2 AND project_id = $3
		`, run.CurrentPlanRevisionID, run.ID, run.ProjectID).Scan(&result.TurnID); err != nil {
			return AgentTaskContext{}, fmt.Errorf("load Agent plan turn lineage: %w", err)
		}
	}
	result.OwnerUserID = lease.OwnerUserID
	result.AgentRunID = lease.AgentRunID
	result.AgentProfileID = lease.AgentProfileID

	var targetRefs, requiredCapabilities, criteria, profileBudget, profileSnapshotJSON, capabilitySnapshotJSON, budgetSnapshotJSON []byte
	err = r.pool.QueryRow(ctx, `
		SELECT task.id::text, task.runtime_run_id::text, task.plan_revision_id::text,
		       task.project_id::text, task.engagement_id::text, task.title, task.description,
		       task.domain, task.task_type, task.priority, task.suggested_agent_role,
		       task.target_refs, task.required_capabilities, task.completion_criteria,
		       profile.name, profile.version, profile.description, profile.dynamic_instructions,
		       profile.input_schema, profile.output_schema, profile.budget_defaults,
		       agent_run.profile_snapshot, agent_run.capability_snapshot, agent_run.budget_snapshot,
		       engagement.authorization_id::text
		FROM tasks task
		JOIN agent_runs agent_run ON agent_run.id = $3
			AND agent_run.task_id = task.id AND agent_run.project_id = task.project_id
		JOIN agent_profiles profile ON profile.id = agent_run.agent_profile_id
		JOIN engagements engagement ON engagement.id = task.engagement_id
			AND engagement.project_id = task.project_id
		WHERE task.id = $1 AND task.project_id = $2 AND task.status = 'RUNNING'
	`, lease.TaskID, lease.ProjectID, lease.AgentRunID).Scan(
		&result.Task.ID, &result.Task.RuntimeRunID, &result.Task.PlanRevisionID,
		&result.Task.ProjectID, &result.Task.EngagementID, &result.Task.Title,
		&result.Task.Description, &result.Task.Domain, &result.Task.TaskType,
		&result.Task.Priority, &result.Task.AgentRole, &targetRefs,
		&requiredCapabilities, &criteria, &result.AgentProfileName,
		&result.AgentProfileVersion, &result.AgentProfileDescription, &result.AgentProfileInstructions,
		&result.AgentInputSchema, &result.AgentOutputSchema, &profileBudget,
		&profileSnapshotJSON, &capabilitySnapshotJSON, &budgetSnapshotJSON, &result.AuthorizationID,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return AgentTaskContext{}, ErrTaskNotFound
	}
	if err != nil {
		return AgentTaskContext{}, fmt.Errorf("load Agent Task snapshot: %w", err)
	}
	result.Task.ParentTaskID = lease.ParentTaskID
	if err := json.Unmarshal(targetRefs, &result.Task.TargetRefs); err != nil {
		return AgentTaskContext{}, err
	}
	if err := json.Unmarshal(requiredCapabilities, &result.Task.RequiredCapabilities); err != nil {
		return AgentTaskContext{}, err
	}
	if err := json.Unmarshal(criteria, &result.Task.CompletionCriteria); err != nil {
		return AgentTaskContext{}, err
	}
	result.Task.Dependencies = []string{}
	if len(profileSnapshotJSON) > 0 && string(profileSnapshotJSON) != "{}" {
		var snapshot agentProfileSnapshot
		if err := json.Unmarshal(profileSnapshotJSON, &snapshot); err != nil {
			return AgentTaskContext{}, fmt.Errorf("decode immutable Agent Profile snapshot: %w", err)
		}
		if snapshot.ID != lease.AgentProfileID || snapshot.Version == "" || snapshot.Name == "" {
			return AgentTaskContext{}, errors.New("immutable Agent Profile snapshot identity is invalid")
		}
		result.AgentProfileName = snapshot.Name
		result.AgentProfileVersion = snapshot.Version
		result.AgentProfileDescription = snapshot.Description
		result.AgentProfileInstructions = snapshot.DynamicInstructions
		result.AgentInputSchema = snapshot.InputSchema
		result.AgentOutputSchema = snapshot.OutputSchema
		if err := decodeDynamicAgentMetadata(&snapshot); err != nil {
			return AgentTaskContext{}, fmt.Errorf("decode dynamic Agent Profile metadata: %w", err)
		}
		result.AgentProfileSnapshot = AgentProfileSnapshot{
			BaseDefinition: snapshot.BaseDefinition,
			DefinitionVersion: snapshot.BaseDefinitionVersion,
			ProposedRole: snapshot.ProposedRole,
			Objective: snapshot.Objective,
			InputRequirements: snapshot.InputRequirements,
			RequiredCapabilities: snapshot.RequiredCapabilities,
			OutputSchema: snapshot.OutputSchema,
		}
		result.AgentAllowedCapabilities = append([]string(nil), snapshot.RequiredCapabilities...)
		result.AllowedSkills = append([]string(nil), snapshot.AllowedSkills...)
		capabilitySnapshot, err := decodeCapabilitySet(capabilitySnapshotJSON)
		if err != nil {
			return AgentTaskContext{}, fmt.Errorf("decode immutable Agent Capability snapshot: %w", err)
		}
		if !equalStringSets(result.AgentAllowedCapabilities, capabilitySnapshot) {
			return AgentTaskContext{}, errors.New("Agent Capability snapshot does not match the immutable profile snapshot")
		}
		result.ExecutionLimits = make(map[string]int64, len(snapshot.BudgetDefaults))
		for key, value := range snapshot.BudgetDefaults {
			result.ExecutionLimits[key] = value
		}
		if len(budgetSnapshotJSON) > 0 && string(budgetSnapshotJSON) != "{}" {
			if err := json.Unmarshal(budgetSnapshotJSON, &result.BudgetDefaults); err != nil {
				return AgentTaskContext{}, fmt.Errorf("decode immutable Agent budget snapshot: %w", err)
			}
		} else {
			result.BudgetDefaults = snapshot.BudgetDefaults
		}
	} else if err := json.Unmarshal(profileBudget, &result.BudgetDefaults); err != nil {
		return AgentTaskContext{}, fmt.Errorf("decode Agent budget defaults: %w", err)
	}
	if len(result.AgentAllowedCapabilities) == 0 {
		if err := json.Unmarshal(capabilitySnapshotJSON, &result.AgentAllowedCapabilities); err != nil {
			return AgentTaskContext{}, fmt.Errorf("decode immutable Agent Capability snapshot: %w", err)
		}
	}
	if len(result.ExecutionLimits) == 0 {
		result.ExecutionLimits = make(map[string]int64)
		for key, value := range result.BudgetDefaults {
			result.ExecutionLimits[key] = value
		}
	}
	result.AgentBudget = executionBudgetFromProfile(result.BudgetDefaults)

	rows, err := r.pool.Query(ctx, `
		SELECT target_type, target_value, normalized_value, constraints, scope_action
		FROM authorization_scopes
		WHERE project_id = $1 AND authorization_id = $2
		ORDER BY target_type, normalized_value, scope_action
	`, lease.ProjectID, result.AuthorizationID)
	if err != nil {
		return AgentTaskContext{}, fmt.Errorf("load Agent active authorization scopes: %w", err)
	}
	defer rows.Close()
	includeCount := 0
	for rows.Next() {
		var target AuthorizationTarget
		var constraints []byte
		var action string
		if err := rows.Scan(&target.TargetType, &target.TargetValue, &target.NormalizedValue, &constraints, &action); err != nil {
			return AgentTaskContext{}, err
		}
		if err := json.Unmarshal(constraints, &target.Constraints); err != nil {
			return AgentTaskContext{}, err
		}
		if action == "INCLUDE" {
			result.AuthorizationScopes = append(result.AuthorizationScopes, target)
			includeCount++
		} else {
			result.ExcludedScopes = append(result.ExcludedScopes, target)
		}
	}
	if err := rows.Err(); err != nil {
		return AgentTaskContext{}, err
	}
	if includeCount == 0 {
		return AgentTaskContext{}, ErrAuthorizationLost
	}
	if err := r.markAgentRunRunning(ctx, lease); err != nil {
		return AgentTaskContext{}, err
	}
	if lease.ResumeFromAgentRunID != "" {
		checkpoint, checkpointErr := r.LatestAgentCheckpoint(ctx, lease.ProjectID, lease.RuntimeRunID, lease.ResumeFromAgentRunID)
		if checkpointErr == nil {
			result.ResumeCheckpoint = &checkpoint
		} else if !errors.Is(checkpointErr, ErrTaskNotFound) {
			return AgentTaskContext{}, fmt.Errorf("restore previous Agent checkpoint: %w", checkpointErr)
		}
	}
	return result, nil
}

func (r *PostgresRepository) CompleteTask(ctx context.Context, lease TaskLease, output TaskExecutionOutput) error {
	hash := sha256.Sum256([]byte(lease.Token))
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Task completion: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := verifyTaskLease(ctx, tx, lease, hash[:]); err != nil {
		return err
	}
	// Serialize completion/failure with ProposeAgentDelegation, which locks
	// these same parent rows before checking that the Task and Agent Run are active.
	if err := lockAgentTaskRunTx(ctx, tx, lease); err != nil {
		return err
	}
	if err := verifyTaskLease(ctx, tx, lease, hash[:]); err != nil {
		return err
	}
	if err := settleAgentInboxForTaskCompletionTx(ctx, tx, lease); err != nil {
		return err
	}
	var unresolvedDelegations int
	err = tx.QueryRow(ctx, `
		WITH RECURSIVE parent_lineage(id,resumes_agent_run_id,depth,path) AS (
			SELECT id,resumes_agent_run_id,0,ARRAY[id]
			FROM agent_runs
			WHERE id=$3 AND project_id=$1 AND runtime_run_id=$2
			UNION ALL
			SELECT previous.id,previous.resumes_agent_run_id,parent_lineage.depth+1,parent_lineage.path || previous.id
			FROM agent_runs previous
			JOIN parent_lineage ON previous.id=parent_lineage.resumes_agent_run_id
			WHERE previous.project_id=$1 AND previous.runtime_run_id=$2 AND NOT previous.id=ANY(parent_lineage.path)
		),
		delegation_tree(id,depth,path) AS (
			SELECT id,0,ARRAY[id] FROM agent_delegations
			WHERE project_id=$1 AND runtime_run_id=$2
			  AND parent_agent_run_id IN (SELECT id FROM parent_lineage)
			UNION ALL
			SELECT child.id,parent.depth+1,parent.path || child.id
			FROM agent_delegations child
			JOIN delegation_tree parent ON child.parent_delegation_id=parent.id
			WHERE child.project_id=$1 AND child.runtime_run_id=$2
			  AND NOT child.id=ANY(parent.path)
		)
		SELECT COUNT(*)
		FROM agent_delegations delegation
		WHERE delegation.project_id=$1 AND delegation.runtime_run_id=$2
		  AND delegation.id IN (SELECT id FROM delegation_tree)
		  AND delegation.status NOT IN ('COMPLETED','FAILED','BLOCKED','CANCELLED','REJECTED')
	`, lease.ProjectID, lease.RuntimeRunID, lease.AgentRunID).Scan(&unresolvedDelegations)
	if err != nil {
		return fmt.Errorf("verify child Agent delegations before Task completion: %w", err)
	}
	if unresolvedDelegations > 0 {
		return fmt.Errorf("%w: %d child delegation(s) remain non-terminal",
			ErrAgentDelegationPending, unresolvedDelegations)
	}
	resultJSON, err := json.Marshal(output)
	if err != nil {
		return fmt.Errorf("encode Agent Task output: %w", err)
	}
	findingCount, coverageCount, err := persistTaskAgentResults(ctx, tx, lease, output)
	if err != nil {
		return fmt.Errorf("persist Agent findings, coverage and execution lineage: %w", err)
	}
	if lease.ControlTurnID != "" {
		if err := appendControlTurnEventInTx(ctx, tx, lease.ControlTurnID,
			"AGENT_EVIDENCE_AND_FINDINGS_PERSISTED", map[string]any{
				"task_id": lease.TaskID,
				"agent_run_id": lease.AgentRunID,
				"evidence_count": len(output.EvidenceIDs),
				"candidate_finding_count": findingCount,
				"coverage_update_count": coverageCount,
				"output_status": output.Status,
			}); err != nil {
			return fmt.Errorf("publish Agent Evidence and Finding persistence to Console: %w", err)
		}
	}
	_, err = tx.Exec(ctx, `
		UPDATE tasks
		SET status = 'COMPLETED', result_summary = $3, completed_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND project_id = $2 AND status = 'RUNNING'
	`, lease.TaskID, lease.ProjectID, resultJSON)
	if err != nil {
		return fmt.Errorf("persist completed Task result: %w", err)
	}
	_, err = tx.Exec(ctx, `
		UPDATE agent_runs
		SET status = 'COMPLETED', output_summary = $2, completed_at = NOW()
		WHERE id = $1 AND project_id = $3 AND status IN ('INITIALIZING', 'RUNNING', 'COMPLETING')
	`, lease.AgentRunID, resultJSON, lease.ProjectID)
	if err != nil {
		return fmt.Errorf("persist completed Agent Run: %w", err)
	}
	if lease.TaskType == "AGENT_DELEGATION" {
		taskEvidenceIDs, evidenceErr := listTaskEvidenceIDsTx(ctx, tx, lease.ProjectID, lease.TaskID)
		if evidenceErr != nil {
			return fmt.Errorf("load child Task Evidence for delegation result: %w", evidenceErr)
		}
		delegationEvidenceIDs := appendUnique(appendUnique(nil, output.EvidenceIDs...), taskEvidenceIDs...)
		delegationSummary, marshalErr := json.Marshal(map[string]any{
			"status": "COMPLETED", "task_output_status": output.Status, "summary": output.Summary,
			"candidate_finding_count": findingCount, "coverage_update_count": coverageCount,
			"evidence_ids": delegationEvidenceIDs,
		})
		if marshalErr != nil { return marshalErr }
		command, updateErr := tx.Exec(ctx, `
			UPDATE agent_delegations
			SET status='COMPLETED',result_summary=$1::jsonb,completed_at=NOW(),reserved_budget='{}'::jsonb
			WHERE child_task_id=$2 AND project_id=$3 AND runtime_run_id=$4
			  AND status IN ('ACCEPTED','QUEUED','RUNNING')
		`, delegationSummary, lease.TaskID, lease.ProjectID, lease.RuntimeRunID)
		if updateErr != nil { return fmt.Errorf("complete parent Agent delegation: %w", updateErr) }
		if command.RowsAffected() != 1 { return ErrAgentMessageUnavailable }
		var delegationID, childRole, parentTaskID string
		if err := tx.QueryRow(ctx, `
			SELECT id::text,child_role,parent_task_id::text
			FROM agent_delegations
			WHERE child_task_id=$1 AND project_id=$2 AND runtime_run_id=$3
		`, lease.TaskID, lease.ProjectID, lease.RuntimeRunID).Scan(&delegationID, &childRole, &parentTaskID); err != nil {
			return fmt.Errorf("load completed Agent delegation lineage: %w", err)
		}
		delegationEventPayload := map[string]any{
			"delegation_id": delegationID,
			"child_task_id": lease.TaskID,
			"parent_task_id": parentTaskID,
			"child_role": childRole,
			"agent_run_id": lease.AgentRunID,
			"candidate_finding_count": findingCount,
			"coverage_update_count": coverageCount,
			"summary": safeControlInstruction(output.Summary),
		}
		if err := appendRuntimeEvent(ctx, tx, lease.ProjectID, lease.EngagementID, lease.TaskID,
			"AGENT_DELEGATION_COMPLETED", "专家 Agent 已完成委派并返回结果。", delegationEventPayload, lease.AgentRunID); err != nil {
			return err
		}
		if lease.ControlTurnID != "" {
			if err := appendControlTurnEventInTx(ctx, tx, lease.ControlTurnID,
				"AGENT_DELEGATION_COMPLETED", delegationEventPayload); err != nil {
				return fmt.Errorf("publish completed Agent delegation to Console: %w", err)
			}
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE control_agent_dispatches
		SET status = 'COMPLETED', completed_at = NOW()
		WHERE agent_execution_id = $1 AND project_id = $2
		  AND status IN ('CREATED', 'QUEUED', 'RUNNING')
	`, lease.AgentRunID, lease.ProjectID); err != nil {
		return fmt.Errorf("complete Control Agent Dispatch: %w", err)
	}
	if lease.ControlTurnID != "" {
		if err := appendControlTurnEventInTx(ctx, tx, lease.ControlTurnID,
			"AGENT_RUN_COMPLETED", map[string]any{
				"runtime_run_id": lease.RuntimeRunID,
				"task_id": lease.TaskID,
				"agent_run_id": lease.AgentRunID,
				"candidate_finding_count": findingCount,
				"coverage_update_count": coverageCount,
			}); err != nil {
			return err
		}
	}
	if err := releaseAgentConcurrencyInTx(ctx, tx, lease.RuntimeRunID, lease.ProjectID, lease.AgentRunID); err != nil {
		return err
	}
	stepID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	var stepNumber int
	if err := tx.QueryRow(ctx, "SELECT COALESCE(MAX(step_number), 0) + 1 FROM agent_execution_steps WHERE agent_run_id = $1", lease.AgentRunID).Scan(&stepNumber); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO agent_execution_steps (
			id, agent_run_id, project_id, step_number, step_type, status,
			output_reference, started_at, completed_at
		) VALUES ($1, $2, $3, $4, 'OUTPUT_PERSISTED', 'COMPLETED', $5, NOW(), NOW())
	`, stepID, lease.AgentRunID, lease.ProjectID, stepNumber, resultJSON)
	if err != nil {
		return fmt.Errorf("persist Agent output step: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM task_leases WHERE task_id = $1 AND project_id = $2
		 AND worker_id = $3 AND lease_token_hash = $4 AND lease_generation = $5
	`, lease.TaskID, lease.ProjectID, lease.WorkerID, hash[:], lease.Generation); err != nil {
		return fmt.Errorf("release completed Task lease: %w", err)
	}

	if err := finalizeRuntimeRunAfterTaskCompletionInTx(ctx, tx, lease); err != nil {
		return fmt.Errorf("evaluate Runtime completion and Coverage-driven re-plan: %w", err)
	}
	if findingCount > 0 {
		if err := appendRuntimeEvent(ctx, tx, lease.ProjectID, lease.EngagementID, lease.TaskID,
			"FINDING_CANDIDATE_CREATED", "Agent 已提交候选漏洞，等待独立 Finding Judge 审核。",
			map[string]any{"runtime_run_id": lease.RuntimeRunID, "task_id": lease.TaskID,
				"agent_run_id": lease.AgentRunID, "candidate_finding_count": findingCount},
			lease.AgentRunID); err != nil {
			return err
		}
	}
	if coverageCount > 0 {
		if err := appendRuntimeEvent(ctx, tx, lease.ProjectID, lease.EngagementID, lease.TaskID,
			"COVERAGE_UPDATED", "Agent 已更新测试覆盖矩阵。",
			map[string]any{"runtime_run_id": lease.RuntimeRunID, "task_id": lease.TaskID,
				"agent_run_id": lease.AgentRunID, "coverage_update_count": coverageCount},
			lease.AgentRunID); err != nil {
			return err
		}
	}
	if err := appendRuntimeEvent(ctx, tx, lease.ProjectID, lease.EngagementID, lease.TaskID,
		"AGENT_TASK_COMPLETED", "Agent 已完成 Task 并持久化分析结果。",
		map[string]any{"runtime_run_id": lease.RuntimeRunID, "task_id": lease.TaskID,
			"agent_run_id": lease.AgentRunID, "status": output.Status,
			"candidate_finding_count": findingCount, "coverage_update_count": coverageCount}, lease.AgentRunID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Agent Task completion: %w", err)
	}
	return nil
}

func (r *PostgresRepository) FailTask(ctx context.Context, lease TaskLease, errorCode, errorSummary string) error {
	hash := sha256.Sum256([]byte(lease.Token))
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Task failure: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := verifyTaskLease(ctx, tx, lease, hash[:]); err != nil {
		return err
	}
	if err := lockAgentTaskRunTx(ctx, tx, lease); err != nil {
		return err
	}
	if err := verifyTaskLease(ctx, tx, lease, hash[:]); err != nil {
		return err
	}
	if shouldRetryTaskFailure(lease.TaskType, errorCode) {
		var attemptCount, maxRetries int
		if err := tx.QueryRow(ctx, `
			SELECT task.attempt_count, COALESCE(budget.max_retries, $3)
			FROM tasks task
			LEFT JOIN task_budgets budget ON budget.task_id=task.id AND budget.project_id=task.project_id
			WHERE task.id=$1 AND task.project_id=$2
			FOR UPDATE OF task
		`, lease.TaskID, lease.ProjectID, lease.AgentBudget.MaxRetries).Scan(&attemptCount, &maxRetries); err != nil {
			return fmt.Errorf("load Task retry budget: %w", err)
		}
		if maxRetries <= 0 || attemptCount <= maxRetries {
			_, err = tx.Exec(ctx, `
				UPDATE tasks SET status='READY',
					result_summary=jsonb_build_object('error_code',$3::text,'summary',$4::text,'retry_scheduled',TRUE),
					completed_at=NULL,
					next_attempt_at=NOW()+make_interval(secs => LEAST(30, POWER(2, LEAST($5::int,5))::int)),
					updated_at=NOW()
				WHERE id=$1 AND project_id=$2 AND status='RUNNING'
			`, lease.TaskID, lease.ProjectID, errorCode, errorSummary, attemptCount)
			if err != nil { return fmt.Errorf("schedule transient Task retry: %w", err) }
			if _, err := tx.Exec(ctx, `
				UPDATE agent_runs SET status='FAILED',error_code=$2,error_summary=$3,completed_at=NOW()
				WHERE id=$1 AND project_id=$4
			`, lease.AgentRunID, errorCode, errorSummary, lease.ProjectID); err != nil {
				return fmt.Errorf("persist failed Agent attempt before retry: %w", err)
			}
			if _, err := tx.Exec(ctx, `
				UPDATE control_agent_dispatches SET status='FAILED',completed_at=NOW()
				WHERE agent_execution_id=$1 AND project_id=$2 AND status IN ('CREATED','QUEUED','RUNNING')
			`, lease.AgentRunID, lease.ProjectID); err != nil {
				return fmt.Errorf("fail Control Agent Dispatch before retry: %w", err)
			}
			if err := releaseAgentConcurrencyInTx(ctx, tx, lease.RuntimeRunID, lease.ProjectID, lease.AgentRunID); err != nil { return err }
			if _, err := tx.Exec(ctx, `
				UPDATE task_leases SET leased_until=NOW()
				WHERE task_id=$1 AND project_id=$2 AND worker_id=$3 AND lease_token_hash=$4 AND lease_generation=$5
			`, lease.TaskID, lease.ProjectID, lease.WorkerID, hash[:], lease.Generation); err != nil {
				return fmt.Errorf("expire failed Task attempt lease for retry: %w", err)
			}
			if err := appendRuntimeEvent(ctx, tx, lease.ProjectID, lease.EngagementID, lease.TaskID,
				"AGENT_TASK_RETRY_SCHEDULED", "Agent 遇到可重试的模型服务故障，Runtime 已按 Task Retry Budget 安排延迟重试。",
				map[string]any{"runtime_run_id":lease.RuntimeRunID,"task_id":lease.TaskID,"agent_run_id":lease.AgentRunID,
					"error_code":errorCode,"attempt_count":attemptCount,"max_retries":maxRetries}); err != nil {
				return err
			}
			if lease.ControlTurnID != "" {
				if err := appendControlTurnEventInTx(ctx, tx, lease.ControlTurnID,
					"AGENT_TASK_RETRY_SCHEDULED", map[string]any{
						"task_id": lease.TaskID, "agent_run_id": lease.AgentRunID,
						"error_code": errorCode, "attempt_count": attemptCount, "max_retries": maxRetries,
					}); err != nil {
					return err
				}
			}
			if err := tx.Commit(ctx); err != nil { return fmt.Errorf("commit scheduled Task retry: %w", err) }
			return nil
		}
	}
	_, err = tx.Exec(ctx, `
		UPDATE tasks SET status = 'FAILED',
			result_summary = jsonb_build_object('error_code', $3::text, 'summary', $4::text),
			completed_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND project_id = $2 AND status = 'RUNNING'
	`, lease.TaskID, lease.ProjectID, errorCode, errorSummary)
	if err != nil {
		return fmt.Errorf("persist failed Task: %w", err)
	}
	_, err = tx.Exec(ctx, `
		UPDATE agent_runs
		SET status = 'FAILED', error_code = $2, error_summary = $3, completed_at = NOW()
		WHERE id = $1 AND project_id = $4
	`, lease.AgentRunID, errorCode, errorSummary, lease.ProjectID)
	if err != nil {
		return fmt.Errorf("persist failed Agent Run: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE control_agent_dispatches
		SET status = 'FAILED', completed_at = NOW()
		WHERE agent_execution_id = $1 AND project_id = $2
		  AND status IN ('CREATED', 'QUEUED', 'RUNNING')
	`, lease.AgentRunID, lease.ProjectID); err != nil {
		return fmt.Errorf("fail Control Agent Dispatch: %w", err)
	}
	if lease.TaskType == "AGENT_DELEGATION" {
		// A failed intermediate Agent cannot leave an unaccepted proposed
		// specialist orphaned; accepted descendants remain visible to the
		// ancestor's recursive wait and can still return useful Evidence.
		if _, err := tx.Exec(ctx, `
			WITH RECURSIVE lineage(id,resumes_agent_run_id,depth,path) AS (
				SELECT id,resumes_agent_run_id,0,ARRAY[id] FROM agent_runs
				WHERE id=$3 AND project_id=$1 AND runtime_run_id=$2
				UNION ALL
				SELECT previous.id,previous.resumes_agent_run_id,lineage.depth+1,lineage.path || previous.id
				FROM agent_runs previous JOIN lineage ON previous.id=lineage.resumes_agent_run_id
				WHERE previous.project_id=$1 AND previous.runtime_run_id=$2 AND NOT previous.id=ANY(lineage.path)
			)
			UPDATE agent_delegations delegation
			SET status='CANCELLED',
			    result_summary=jsonb_build_object('status','CANCELLED',
			        'summary','Parent Agent failed before accepting the proposed specialist work.',
			        'evidence_ids','[]'::jsonb),
			    error_code='PARENT_AGENT_FAILED',
			    error_summary='Parent Agent failed before accepting the proposed specialist work.',
			    completed_at=NOW(),reserved_budget='{}'::jsonb
			WHERE delegation.project_id=$1 AND delegation.runtime_run_id=$2
			  AND delegation.parent_agent_run_id IN (SELECT id FROM lineage)
			  AND delegation.status='PROPOSED'
		`, lease.ProjectID, lease.RuntimeRunID, lease.AgentRunID); err != nil {
			return fmt.Errorf("cancel unaccepted child delegations after Agent failure: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			WITH RECURSIVE lineage(id,resumes_agent_run_id,depth,path) AS (
				SELECT id,resumes_agent_run_id,0,ARRAY[id] FROM agent_runs
				WHERE id=$3 AND project_id=$1 AND runtime_run_id=$2
				UNION ALL
				SELECT previous.id,previous.resumes_agent_run_id,lineage.depth+1,lineage.path || previous.id
				FROM agent_runs previous JOIN lineage ON previous.id=lineage.resumes_agent_run_id
				WHERE previous.project_id=$1 AND previous.runtime_run_id=$2 AND NOT previous.id=ANY(lineage.path)
			)
			UPDATE agent_messages
			SET status='EXPIRED',lease_owner=NULL,lease_until=NULL,
			    last_error_code='AGENT_RUN_FAILED',
			    last_error_summary='The receiving or sending Agent Run failed.'
			WHERE project_id=$1 AND runtime_run_id=$2
			  AND status IN ('PENDING','PROCESSING')
			  AND (sender_agent_run_id IN (SELECT id FROM lineage)
			       OR receiver_agent_run_id IN (SELECT id FROM lineage))
		`, lease.ProjectID, lease.RuntimeRunID, lease.AgentRunID); err != nil {
			return fmt.Errorf("expire messages for failed Agent Run lineage: %w", err)
		}
		_, err = tx.Exec(ctx, `
			UPDATE agent_delegations AS delegation
			SET status='FAILED',
			    result_summary=jsonb_build_object(
			        'status','FAILED','error_code',$1::text,'summary',$2::text,
			        'evidence_ids',COALESCE((
			            SELECT jsonb_agg(child_evidence.id)
			            FROM (
			                SELECT evidence_record.id::text AS id
			                FROM evidence evidence_record
			                WHERE evidence_record.project_id=delegation.project_id
			                  AND evidence_record.task_id=delegation.child_task_id
			                ORDER BY evidence_record.collected_at,evidence_record.id
			            ) child_evidence
			        ),'[]'::jsonb)
			    ),
			    error_code=$1,error_summary=$2,completed_at=NOW(),reserved_budget='{}'::jsonb
			WHERE delegation.child_task_id=$3 AND delegation.project_id=$4 AND delegation.runtime_run_id=$5
			  AND delegation.status IN ('ACCEPTED','QUEUED','RUNNING')
		`, errorCode, errorSummary, lease.TaskID, lease.ProjectID, lease.RuntimeRunID)
		if err != nil { return fmt.Errorf("fail parent Agent delegation: %w", err) }
		if err := releaseAgentConcurrencyInTx(ctx, tx, lease.RuntimeRunID, lease.ProjectID, lease.AgentRunID); err != nil { return err }
		if _, err := tx.Exec(ctx, `DELETE FROM task_leases WHERE task_id=$1 AND project_id=$2 AND worker_id=$3 AND lease_token_hash=$4 AND lease_generation=$5`, lease.TaskID, lease.ProjectID, lease.WorkerID, hash[:], lease.Generation); err != nil { return err }
		if err := appendRuntimeEvent(ctx, tx, lease.ProjectID, lease.EngagementID, lease.TaskID,
			"AGENT_DELEGATION_FAILED", "Delegated specialist Agent failed; the parent Agent may adjust its strategy.",
			map[string]any{"runtime_run_id": lease.RuntimeRunID, "task_id": lease.TaskID, "agent_run_id": lease.AgentRunID, "error_code": errorCode}, lease.AgentRunID); err != nil { return err }
		if lease.ControlTurnID != "" {
			if err := appendControlTurnEventInTx(ctx, tx, lease.ControlTurnID,
				"AGENT_DELEGATION_FAILED", map[string]any{
					"task_id": lease.TaskID, "agent_run_id": lease.AgentRunID,
					"error_code": errorCode, "summary": safeControlInstruction(errorSummary),
				}); err != nil {
				return err
			}
		}
		if err := tx.Commit(ctx); err != nil { return fmt.Errorf("commit delegated Agent failure: %w", err) }
		return nil
	}
	_, err = tx.Exec(ctx, `
		UPDATE runtime_runs
		SET status = 'FAILED', last_error_code = $2,
			last_error_summary = $3, completed_at = NOW(), updated_at = NOW()
		WHERE id = $1 AND project_id = $4 AND status = 'RUNNING'
	`, lease.RuntimeRunID, errorCode, errorSummary, lease.ProjectID)
	if err != nil {
		return fmt.Errorf("mark Runtime Run failed: %w", err)
	}
	var cancelledWork map[string]int
	if lease.ControlTurnID != "" {
		var agentRuns, tasks, delegations, messages, toolRuns, approvals int
		if err := tx.QueryRow(ctx, `
			SELECT
			 (SELECT COUNT(*) FROM agent_runs WHERE runtime_run_id=$1 AND project_id=$2
			  AND status NOT IN ('COMPLETED','FAILED','CANCELLED','QUARANTINED','TIMED_OUT')),
			 (SELECT COUNT(*) FROM tasks WHERE runtime_run_id=$1 AND project_id=$2
			  AND id<>$3 AND status NOT IN ('COMPLETED','FAILED','CANCELLED')),
			 (SELECT COUNT(*) FROM agent_delegations WHERE runtime_run_id=$1 AND project_id=$2
			  AND status IN ('PROPOSED','ACCEPTED','QUEUED','RUNNING')),
			 (SELECT COUNT(*) FROM agent_messages WHERE runtime_run_id=$1 AND project_id=$2
			  AND status IN ('PENDING','PROCESSING')),
			 (SELECT COUNT(*) FROM tool_runs WHERE project_id=$2 AND task_id IN
			  (SELECT id FROM tasks WHERE runtime_run_id=$1 AND project_id=$2 AND id<>$3)
			  AND status IN ('REQUESTED','POLICY_CHECKING','WAITING_APPROVAL','QUEUED','RUNNING')),
			 (SELECT COUNT(*) FROM approval_requests WHERE project_id=$2 AND status='PENDING'
			  AND task_id IN (SELECT id FROM tasks WHERE runtime_run_id=$1 AND project_id=$2 AND id<>$3))
		`, lease.RuntimeRunID, lease.ProjectID, lease.TaskID).Scan(
			&agentRuns, &tasks, &delegations, &messages, &toolRuns, &approvals); err != nil {
			return fmt.Errorf("count remaining Agent work before failure propagation: %w", err)
		}
		cancelledWork = map[string]int{
			"agent_run_count": agentRuns, "task_count": tasks,
			"delegation_count": delegations, "message_count": messages,
			"tool_run_count": toolRuns, "approval_count": approvals,
		}
	}
	if err := cancelRuntimeAgentTasksInTx(ctx, tx, lease.RuntimeRunID, lease.ProjectID, lease.TaskID,
		"RUNTIME_RUN_ABORTED", "Another task failed; remaining Agent work was cancelled."); err != nil {
		return err
	}
	if lease.ControlTurnID != "" {
		if err := appendControlTurnEventInTx(ctx, tx, lease.ControlTurnID,
			"AGENT_WORK_CANCELLED", map[string]any{
				"agent_run_count": cancelledWork["agent_run_count"],
				"task_count": cancelledWork["task_count"],
				"delegation_count": cancelledWork["delegation_count"],
				"message_count": cancelledWork["message_count"],
				"tool_run_count": cancelledWork["tool_run_count"],
				"approval_count": cancelledWork["approval_count"],
				"cause": "RUNTIME_RUN_ABORTED",
			}); err != nil {
			return err
		}
		if err := appendControlTurnEventInTx(ctx, tx, lease.ControlTurnID,
			"AGENT_TASK_FAILED", map[string]any{
				"task_id": lease.TaskID, "agent_run_id": lease.AgentRunID,
				"error_code": errorCode, "summary": safeControlInstruction(errorSummary),
			}); err != nil {
			return err
		}
	}
	if err := completeManualConsoleTurnInTx(ctx, tx, lease.RuntimeRunID, lease.ProjectID,
		"FAILED", "人工指令执行失败："+safeControlInstruction(errorSummary)); err != nil {
		return fmt.Errorf("finalize failed Manual Console Control Turn: %w", err)
	}
	if err := appendRuntimeEvent(ctx, tx, lease.ProjectID, lease.EngagementID, lease.TaskID,
		"AGENT_TASK_FAILED", "Agent Task 执行失败，Runtime 已停止继续派发。",
		map[string]any{"runtime_run_id": lease.RuntimeRunID, "task_id": lease.TaskID,
			"agent_run_id": lease.AgentRunID, "error_code": errorCode}, lease.AgentRunID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Agent Task failure: %w", err)
	}
	return nil
}

func shouldRetryTaskFailure(taskType, errorCode string) bool {
	if !retryableTaskFailureCode(errorCode) {
		return false
	}
	// Delegated Agents normally report failures to their parent for AI
	// replanning; inbox races are different because the unprocessed message
	// may contain an instruction required to continue the child Task.
	return taskType != "AGENT_DELEGATION" || errorCode == "AGENT_INBOX_PENDING"
}

func retryableTaskFailureCode(code string) bool {
	switch code {
	case "AGENT_MODEL_UNAVAILABLE", "AGENT_PLAN_MODEL_FAILED", "AGENT_ANALYSIS_MODEL_FAILED", "AGENT_DELEGATION_WAIT_FAILED", "AGENT_INBOX_PENDING":
		return true
	default:
		return false
	}
}

func settleAgentInboxForTaskCompletionTx(ctx context.Context, tx pgx.Tx, lease TaskLease) error {
	// Inbox messages must be acknowledged by the decision loop through
	// AcknowledgeAgentMessage, which fences both the lease owner and generation.
	// A bulk completion-time ACK could consume a newer delivery this Agent never processed.
	var pending int
	err := tx.QueryRow(ctx, `
		WITH RECURSIVE lineage(id,resumes_agent_run_id,depth,path) AS (
			SELECT id,resumes_agent_run_id,0,ARRAY[id] FROM agent_runs
			WHERE id=$3 AND project_id=$1 AND runtime_run_id=$2
			UNION ALL
			SELECT previous.id,previous.resumes_agent_run_id,lineage.depth+1,lineage.path || previous.id
			FROM agent_runs previous JOIN lineage ON previous.id=lineage.resumes_agent_run_id
			WHERE previous.project_id=$1 AND previous.runtime_run_id=$2 AND NOT previous.id=ANY(lineage.path)
		)
		SELECT COUNT(*) FROM agent_messages message
		WHERE message.project_id=$1 AND message.runtime_run_id=$2
		  AND message.receiver_agent_run_id IN (SELECT id FROM lineage)
		  AND message.status IN ('PENDING','PROCESSING') AND message.expires_at>NOW()
	`, lease.ProjectID, lease.RuntimeRunID, lease.AgentRunID).Scan(&pending)
	if err != nil {
		return fmt.Errorf("check pending Agent inbox messages before Task completion: %w", err)
	}
	if pending > 0 {
		return fmt.Errorf("%w: %d message(s) remain pending or leased", ErrAgentInboxPending, pending)
	}
	return nil
}

func listTaskEvidenceIDsTx(ctx context.Context, tx pgx.Tx, projectID, taskID string) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT id::text
		FROM evidence
		WHERE project_id=$1 AND task_id=$2
		ORDER BY collected_at,id
	`, projectID, taskID)
	if err != nil {
		return nil, fmt.Errorf("query child Task Evidence IDs: %w", err)
	}
	defer rows.Close()
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return ids, nil
}

func lockAgentTaskRunTx(ctx context.Context, tx pgx.Tx, lease TaskLease) error {
	var lockedAgentRunID string
	err := tx.QueryRow(ctx, `
		SELECT agent.id::text
		FROM agent_runs agent
		JOIN tasks task ON task.id=agent.task_id AND task.project_id=agent.project_id
		JOIN runtime_runs run ON run.id=agent.runtime_run_id AND run.project_id=agent.project_id
		WHERE agent.id=$1 AND agent.project_id=$2 AND agent.runtime_run_id=$3 AND task.id=$4
		FOR UPDATE OF agent,task,run
	`, lease.AgentRunID, lease.ProjectID, lease.RuntimeRunID, lease.TaskID).Scan(&lockedAgentRunID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrTaskLeaseLost
	}
	if err != nil {
		return fmt.Errorf("lock Agent Task and Runtime Run: %w", err)
	}
	return nil
}

func verifyTaskLease(ctx context.Context, tx pgx.Tx, lease TaskLease, tokenHash []byte) error {
	var valid bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM task_leases lease
			JOIN tasks task ON task.id = lease.task_id AND task.project_id = lease.project_id
			WHERE lease.task_id = $1 AND lease.project_id = $2
			  AND lease.worker_id = $3 AND lease.lease_token_hash = $4
			  AND lease.lease_generation = $5 AND lease.leased_until > NOW()
			  AND task.lease_generation = lease.lease_generation AND task.status = 'RUNNING'
		)
	`, lease.TaskID, lease.ProjectID, lease.WorkerID, tokenHash, lease.Generation).Scan(&valid)
	if err != nil {
		return fmt.Errorf("verify Task lease: %w", err)
	}
	if !valid {
		return ErrTaskLeaseLost
	}
	return nil
}

var (
	ErrTaskNotFound  = errors.New("runtime Task not found")
	ErrTaskLeaseLost = errors.New("runtime Task lease is expired or no longer owned by this worker")
)
