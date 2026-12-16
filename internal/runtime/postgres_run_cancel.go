package runtime

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shihao101/guiche/internal/identity"
)

// CancelRun atomically cancels an active Run and all unfinished Task, Agent,
// delegation, mailbox and lease work beneath it. Completed evidence remains
// immutable and available for review.
func (r *PostgresRepository) CancelRun(ctx context.Context, userID, projectID, runID, reason string) (RuntimeRun, error) {
	reason = strings.TrimSpace(reason)
	if userID == "" || projectID == "" || runID == "" || reason == "" || len(reason) > 1200 {
		return RuntimeRun{}, ErrPlanInvalid
	}
	auditID, err := identity.NewUUID()
	if err != nil {
		return RuntimeRun{}, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return RuntimeRun{}, fmt.Errorf("begin Runtime Run cancellation: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var engagementID, status, sourceControlTurnID string
	if err := tx.QueryRow(ctx, `
		SELECT run.engagement_id::text,run.status,
		       COALESCE(run.source_control_turn_id::text,'')
		FROM runtime_runs run
		JOIN projects project ON project.id=run.project_id
		WHERE run.id=$1 AND run.project_id=$2
		  AND (
			run.owner_user_id=$3
			OR EXISTS (
				SELECT 1 FROM workspace_members member
				JOIN role_permissions mapping ON mapping.role_id=member.role_id
				JOIN permissions permission ON permission.id=mapping.permission_id
				WHERE member.workspace_id=project.workspace_id
				  AND member.user_id=$3 AND member.status='ACTIVE'
				  AND permission.permission_key='assessment.execute'
			)
			OR EXISTS (
				SELECT 1 FROM project_members member
				JOIN role_permissions mapping ON mapping.role_id=member.role_id
				JOIN permissions permission ON permission.id=mapping.permission_id
				WHERE member.project_id=run.project_id
				  AND member.user_id=$3 AND member.status='ACTIVE'
				  AND permission.permission_key='assessment.execute'
			)
		  )
		FOR UPDATE OF run
	`, runID, projectID, userID).Scan(&engagementID, &status, &sourceControlTurnID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return RuntimeRun{}, ErrRunNotFound
		}
		return RuntimeRun{}, fmt.Errorf("lock Runtime Run for user cancellation: %w", err)
	}
	switch RunStatus(status) {
	case RunCancelled:
		// A retry after a lost cancellation response returns the committed
		// terminal Run without duplicating cancellation events or audit rows.
		if err := tx.Commit(ctx); err != nil {
			return RuntimeRun{}, fmt.Errorf("commit idempotent Runtime Run cancellation lookup: %w", err)
		}
		return r.GetRun(ctx, userID, projectID, runID)
	case RunCreated, RunQueued, RunInitializing, RunPlanning, RunRunning,
		RunWaitingApproval, RunWaitingUser, RunPaused, RunCancelling:
	default:
		return RuntimeRun{}, ErrRunNotActive
	}

	summary := "Run cancelled by user: " + reason
	var cancelledWork struct {
		agentRuns int
		tasks int
		delegations int
		messages int
		toolRuns int
		approvals int
	}
	if sourceControlTurnID != "" {
		if err := tx.QueryRow(ctx, `
			SELECT
			 (SELECT COUNT(*) FROM agent_runs WHERE runtime_run_id=$1 AND project_id=$2
			  AND status NOT IN ('COMPLETED','FAILED','CANCELLED','QUARANTINED','TIMED_OUT')),
			 (SELECT COUNT(*) FROM tasks WHERE runtime_run_id=$1 AND project_id=$2
			  AND status NOT IN ('COMPLETED','FAILED','CANCELLED')),
			 (SELECT COUNT(*) FROM agent_delegations WHERE runtime_run_id=$1 AND project_id=$2
			  AND status IN ('PROPOSED','ACCEPTED','QUEUED','RUNNING')),
			 (SELECT COUNT(*) FROM agent_messages WHERE runtime_run_id=$1 AND project_id=$2
			  AND status IN ('PENDING','PROCESSING')),
			 (SELECT COUNT(*) FROM tool_runs WHERE project_id=$2 AND task_id IN
			  (SELECT id FROM tasks WHERE runtime_run_id=$1 AND project_id=$2)
			  AND status IN ('REQUESTED','POLICY_CHECKING','WAITING_APPROVAL','QUEUED','RUNNING')),
			 (SELECT COUNT(*) FROM approval_requests WHERE project_id=$2 AND status='PENDING'
			  AND task_id IN (SELECT id FROM tasks WHERE runtime_run_id=$1 AND project_id=$2))
		`, runID, projectID).Scan(&cancelledWork.agentRuns, &cancelledWork.tasks,
			&cancelledWork.delegations, &cancelledWork.messages, &cancelledWork.toolRuns,
			&cancelledWork.approvals); err != nil {
			return RuntimeRun{}, fmt.Errorf("count active work before Console Run cancellation: %w", err)
		}
	}
	if err := cancelRuntimeAgentTasksInTx(ctx, tx, runID, projectID, "",
		"USER_CANCELLED", summary); err != nil {
		return RuntimeRun{}, fmt.Errorf("cancel unfinished Runtime work: %w", err)
	}
	if sourceControlTurnID != "" {
		if err := appendControlTurnEventInTx(ctx, tx, sourceControlTurnID,
			"AGENT_WORK_CANCELLED", map[string]any{
				"agent_run_count": cancelledWork.agentRuns,
				"task_count": cancelledWork.tasks,
				"delegation_count": cancelledWork.delegations,
				"message_count": cancelledWork.messages,
				"tool_run_count": cancelledWork.toolRuns,
				"approval_count": cancelledWork.approvals,
				"reason": safeSummary(reason),
			}); err != nil {
			return RuntimeRun{}, fmt.Errorf("publish cancelled Agent work to Agent Console: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE runtime_runs
		SET status='CANCELLED',completed_at=NOW(),updated_at=NOW(),
		    last_error_code='USER_CANCELLED',last_error_summary=$3
		WHERE id=$1 AND project_id=$2
		  AND status NOT IN ('SUCCEEDED','FAILED','CANCELLED','BUDGET_EXHAUSTED')
	`, runID, projectID, summary); err != nil {
		return RuntimeRun{}, fmt.Errorf("mark Runtime Run cancelled: %w", err)
	}
	if err := completeManualConsoleTurnInTx(ctx, tx, runID, projectID, "CANCELLED", summary); err != nil {
		return RuntimeRun{}, fmt.Errorf("finalize cancelled Manual Console Turn: %w", err)
	}
	if err := appendRuntimeEvent(ctx, tx, projectID, engagementID, "",
		"RUNTIME_RUN_CANCELLED", summary, map[string]any{
			"runtime_run_id": runID, "actor_user_id": userID, "reason": reason,
		}); err != nil {
		return RuntimeRun{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO system_audit_events (
			id,actor_type,actor_id,action,subject_type,subject_id,
			project_id_snapshot,outcome,reason_code,metadata
		) VALUES (
			$1,'USER',$2,'RUNTIME_RUN_CANCELLED','RUNTIME_RUN',$3,
			$4,'SUCCESS','USER_CANCELLED',jsonb_build_object('reason',$5::text)
		)
	`, auditID, userID, runID, projectID, reason); err != nil {
		return RuntimeRun{}, fmt.Errorf("audit Runtime Run cancellation: %w", err)
	}
	cancelledRun, err := scanRuntimeRun(tx.QueryRow(ctx, runtimeRunSelect+`
		WHERE rr.id=$1 AND rr.project_id=$2
		  AND (
			rr.owner_user_id=$3
			OR EXISTS (
				SELECT 1 FROM workspace_members member
				JOIN role_permissions mapping ON mapping.role_id=member.role_id
				JOIN permissions permission ON permission.id=mapping.permission_id
				WHERE member.workspace_id=p.workspace_id
				  AND member.user_id=$3 AND member.status='ACTIVE'
				  AND permission.permission_key='assessment.execute'
			)
			OR EXISTS (
				SELECT 1 FROM project_members member
				JOIN role_permissions mapping ON mapping.role_id=member.role_id
				JOIN permissions permission ON permission.id=mapping.permission_id
				WHERE member.project_id=rr.project_id
				  AND member.user_id=$3 AND member.status='ACTIVE'
				  AND permission.permission_key='assessment.execute'
			)
		  )
	`, runID, projectID, userID))
	if err != nil {
		return RuntimeRun{}, fmt.Errorf("read cancelled Runtime Run inside transaction: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return RuntimeRun{}, fmt.Errorf("commit Runtime Run cancellation: %w", err)
	}
	return cancelledRun, nil
}

