package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shihao101/guiche/internal/identity"
)

func (r *PostgresRepository) StartManualConsoleRun(
	ctx context.Context,
	userID string,
	input StartManualConsoleRunInput,
) (RuntimeRun, error) {
	input.Objective = strings.TrimSpace(input.Objective)
	input.ControlTurnID = strings.TrimSpace(input.ControlTurnID)
	if userID == "" || input.ControlTurnID == "" || input.Objective == "" || len(input.Objective) > 12000 {
		return RuntimeRun{}, ErrPlanInvalid
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return RuntimeRun{}, fmt.Errorf("begin Manual Console Run creation: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var existingRunID, projectID, engagementID, sourceMessage string
	err = tx.QueryRow(ctx, `
		SELECT id::text, project_id::text, engagement_id::text
		FROM runtime_runs
		WHERE source_control_turn_id = $1
		FOR UPDATE
	`, input.ControlTurnID).Scan(&existingRunID, &projectID, &engagementID)
	if err == nil {
		if err := tx.Commit(ctx); err != nil {
			return RuntimeRun{}, fmt.Errorf("commit idempotent Manual Console lookup: %w", err)
		}
		return r.GetRun(ctx, userID, projectID, existingRunID)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return RuntimeRun{}, fmt.Errorf("check existing Manual Console Run: %w", err)
	}

	var turnProjectID, turnEngagementID, conversationOwnerID, conversationStatus string
	err = tx.QueryRow(ctx, `
		SELECT COALESCE(turn.project_id::text, ''),
		       COALESCE(turn.engagement_id::text, ''),
		       conversation.owner_user_id::text,
		       conversation.status,
		       message.content
		FROM control_turns turn
		JOIN control_conversations conversation
		  ON conversation.id = turn.conversation_id
		JOIN control_messages message
		  ON message.id = turn.source_message_id
		 AND message.conversation_id = turn.conversation_id
		WHERE turn.id = $1
		  AND turn.initiating_user_id = $2
		  AND turn.source_type = 'HUMAN_MESSAGE'
		  AND turn.status = 'RECEIVED'
		  AND message.role = 'USER_MESSAGE'
		  AND message.sender_user_id = $2
		FOR UPDATE OF turn
	`, input.ControlTurnID, userID).Scan(
		&turnProjectID, &turnEngagementID, &conversationOwnerID,
		&conversationStatus, &sourceMessage,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		// Another request with the same persisted human Turn may have won the
		// row-lock race and committed its Runtime Run while this request waited.
		// Re-read the durable association before treating the replay as lost.
		var replayRunID, replayProjectID string
		replayErr := tx.QueryRow(ctx, `
			SELECT id::text, project_id::text
			FROM runtime_runs
			WHERE source_control_turn_id = $1
			FOR UPDATE
		`, input.ControlTurnID).Scan(&replayRunID, &replayProjectID)
		if replayErr == nil {
			if err := tx.Commit(ctx); err != nil {
				return RuntimeRun{}, fmt.Errorf("commit concurrent Manual Console Run replay: %w", err)
			}
			return r.GetRun(ctx, userID, replayProjectID, replayRunID)
		}
		if !errors.Is(replayErr, pgx.ErrNoRows) {
			return RuntimeRun{}, fmt.Errorf("recheck concurrent Manual Console Run creation: %w", replayErr)
		}
		return RuntimeRun{}, ErrAuthorizationLost
	}
	if err != nil {
		return RuntimeRun{}, fmt.Errorf("validate human Control Turn source: %w", err)
	}
	if conversationOwnerID != userID || conversationStatus != "ACTIVE" ||
		turnProjectID == "" || turnEngagementID == "" ||
		strings.TrimSpace(sourceMessage) != input.Objective {
		return RuntimeRun{}, ErrAuthorizationLost
	}
	projectID, engagementID = turnProjectID, turnEngagementID

	var workspaceID, engagementName, authorizationID string
	err = tx.QueryRow(ctx, `
		SELECT project.workspace_id::text, engagement.name, authz.id::text
		FROM projects project
		JOIN engagements engagement
		  ON engagement.project_id = project.id
		JOIN authorizations authz
		  ON authz.id = engagement.authorization_id
		 AND authz.project_id = engagement.project_id
		WHERE project.id = $1
		  AND engagement.id = $2
		  AND project.status = 'ACTIVE'
		  AND engagement.status = 'READY'
		  AND authz.status = 'ACTIVE'
		  AND authz.confirmed_by_user_id = $3
		  AND authz.confirmed_at IS NOT NULL
		  AND authz.valid_from <= NOW()
		  AND (authz.valid_until IS NULL OR authz.valid_until > NOW())
		  AND EXISTS (
			SELECT 1 FROM authorization_scopes scope
			WHERE scope.authorization_id = authz.id
			  AND scope.project_id = project.id
			  AND scope.scope_action = 'INCLUDE'
		  )
		  AND (
			EXISTS (
				SELECT 1 FROM workspace_members member
				JOIN role_permissions mapping ON mapping.role_id = member.role_id
				JOIN permissions permission ON permission.id = mapping.permission_id
				WHERE member.workspace_id = project.workspace_id
				  AND member.user_id = $3
				  AND member.status = 'ACTIVE'
				  AND permission.permission_key = 'assessment.execute'
			)
			OR EXISTS (
				SELECT 1 FROM project_members member
				JOIN role_permissions mapping ON mapping.role_id = member.role_id
				JOIN permissions permission ON permission.id = mapping.permission_id
				WHERE member.project_id = project.id
				  AND member.user_id = $3
				  AND member.status = 'ACTIVE'
				  AND permission.permission_key = 'assessment.execute'
			)
		  )
		FOR UPDATE OF project, engagement, authz
	`, projectID, engagementID, userID).Scan(&workspaceID, &engagementName, &authorizationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return RuntimeRun{}, ErrAuthorizationLost
	}
	if err != nil {
		return RuntimeRun{}, fmt.Errorf("validate Manual Console Project permission and authorization: %w", err)
	}

	runID, err := identity.NewUUID()
	if err != nil {
		return RuntimeRun{}, err
	}
	runtimeTurnID, err := identity.NewUUID()
	if err != nil {
		return RuntimeRun{}, err
	}
	auditID, err := identity.NewUUID()
	if err != nil {
		return RuntimeRun{}, err
	}
	budgets := mergeRunBudgets(defaultRunBudgets(), r.defaultRunBudget)
	budgetPolicy, err := json.Marshal(budgets)
	if err != nil {
		return RuntimeRun{}, fmt.Errorf("encode Manual Console Run budgets: %w", err)
	}

	command, err := tx.Exec(ctx, `
		UPDATE control_turns
		SET status = 'PLANNING',
		    instruction_summary = $2,
		    started_at = COALESCE(started_at, NOW())
		WHERE id = $1 AND initiating_user_id = $3
		  AND source_type = 'HUMAN_MESSAGE' AND status = 'RECEIVED'
	`, input.ControlTurnID, safeControlInstruction(input.Objective), userID)
	if err != nil || command.RowsAffected() != 1 {
		return RuntimeRun{}, fmt.Errorf("advance human Control Turn to PLANNING: %w", err)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO runtime_runs (
			id, project_id, engagement_id, owner_user_id, source_type,
			source_control_turn_id, status, objective, budget_policy
		) VALUES ($1, $2, $3, $4, 'MANUAL_CONSOLE', $5, 'QUEUED', $6, $7)
	`, runID, projectID, engagementID, userID, input.ControlTurnID, input.Objective, budgetPolicy)
	if err != nil {
		return RuntimeRun{}, fmt.Errorf("create Runtime Run from HUMAN_MESSAGE Control Turn: %w", err)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO runtime_turns (
			id, runtime_run_id, project_id, turn_number, turn_type,
			source_command_id, initiating_user_id, status, input_summary
		) VALUES ($1, $2, $3, 1, 'USER_INSTRUCTION', NULL, $4, 'RECEIVED', $5)
	`, runtimeTurnID, runID, projectID, userID, input.Objective)
	if err != nil {
		return RuntimeRun{}, fmt.Errorf("persist Manual Console user instruction Runtime Turn: %w", err)
	}

	for resource, maximum := range budgets {
		if resource == "PLANNING_MODEL_TOKENS_PER_CALL" || resource == "PLANNING_OUTPUT_TOKENS" {
			continue // Planner call settings are configuration, not cumulative Run counter resources.
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO runtime_budget_counters (
				runtime_run_id, project_id, resource_type, max_amount
			) VALUES ($1, $2, $3, $4)
		`, runID, projectID, resource, maximum); err != nil {
			return RuntimeRun{}, fmt.Errorf("initialize Manual Console Runtime budget %s: %w", resource, err)
		}
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO system_audit_events (
			id, actor_type, actor_id, action, subject_type, subject_id,
			project_id_snapshot, outcome, reason_code, metadata
		) VALUES (
			$1, 'USER', $2, 'MANUAL_CONSOLE_TURN_STARTED', 'RUNTIME_RUN', $3,
			$4, 'SUCCESS', 'HUMAN_MESSAGE_ORIGIN',
			jsonb_build_object(
				'control_turn_id', $5::text,
				'engagement_id', $6::text,
				'authorization_id', $7::text,
				'workspace_id', $8::text
			)
		)
	`, auditID, userID, runID, projectID, input.ControlTurnID,
		engagementID, authorizationID, workspaceID); err != nil {
		return RuntimeRun{}, fmt.Errorf("audit Manual Console Run creation: %w", err)
	}

	if err := appendRuntimeEvent(ctx, tx, projectID, engagementID, "",
		"MANUAL_CONSOLE_RUN_CREATED",
		"人工指令已通过来源、项目权限和授权范围校验，Runtime 开始规划。",
		map[string]any{
			"runtime_run_id": runID,
			"control_turn_id": input.ControlTurnID,
			"engagement_name": engagementName,
			"source_type": "MANUAL_CONSOLE",
		}); err != nil {
		return RuntimeRun{}, err
	}
	if err := appendControlTurnEventInTx(ctx, tx, input.ControlTurnID,
		"RUNTIME_RUN_CREATED", map[string]any{
			"runtime_run_id": runID,
			"engagement_id": engagementID,
			"status": "QUEUED",
		}); err != nil {
		return RuntimeRun{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return RuntimeRun{}, fmt.Errorf("commit Manual Console Runtime Run: %w", err)
	}
	return r.GetRun(ctx, userID, projectID, runID)
}

func safeControlInstruction(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 1000 {
		value = value[:1000]
	}
	return value
}
