package runtime

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

func cancelRuntimeAgentTasksInTx(
	ctx context.Context,
	tx pgx.Tx,
	runID string,
	projectID string,
	failedTaskID string,
	causeCode string,
	causeSummary string,
) error {
	var lockedRunID string
	if err := tx.QueryRow(ctx, `
		SELECT id::text FROM runtime_runs WHERE id = $1 AND project_id = $2 FOR UPDATE
	`, runID, projectID).Scan(&lockedRunID); err != nil {
		return fmt.Errorf("lock Runtime Run before cancelling Agents: %w", err)
	}
	rows, err := tx.Query(ctx, `
		SELECT lease.agent_run_id::text
		FROM task_leases lease
		JOIN tasks task ON task.id = lease.task_id AND task.project_id = lease.project_id
		WHERE task.runtime_run_id = $1 AND task.project_id = $2
		  AND lease.agent_run_id IS NOT NULL
		FOR UPDATE OF lease
	`, runID, projectID)
	if err != nil {
		return fmt.Errorf("load Task Agent leases for cancellation: %w", err)
	}
	agentRunIDs := make([]string, 0)
	for rows.Next() {
		var agentRunID string
		if err := rows.Scan(&agentRunID); err != nil {
			rows.Close()
			return err
		}
		agentRunIDs = append(agentRunIDs, agentRunID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, agentRunID := range agentRunIDs {
		if err := releaseAgentConcurrencyInTx(ctx, tx, runID, projectID, agentRunID); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `
		UPDATE agent_runs
		SET status = 'CANCELLED',
		    error_code = $3,
		    error_summary = $4,
		    completed_at = NOW()
		WHERE runtime_run_id = $1 AND project_id = $2
		  AND status IN ('PROPOSED', 'VALIDATING', 'CREATED', 'QUEUED',
		                 'INITIALIZING', 'RUNNING', 'WAITING_MODEL', 'WAITING_TOOL',
		                 'WAITING_APPROVAL', 'WAITING_PARENT', 'PAUSED', 'COMPLETING',
		                 'CANCEL_REQUESTED')
	`, runID, projectID, causeCode, causeSummary)
	if err != nil {
		return fmt.Errorf("cancel Agent Runs during Runtime cancellation: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE control_agent_dispatches dispatch
		SET status = 'CANCELLED',
		    completed_at = COALESCE(dispatch.completed_at, NOW())
		FROM agent_runs agent
		WHERE dispatch.agent_execution_id = agent.id
		  AND dispatch.project_id = agent.project_id
		  AND agent.runtime_run_id = $1
		  AND agent.project_id = $2
		  AND dispatch.status IN ('CREATED', 'QUEUED', 'RUNNING')
	`, runID, projectID); err != nil {
		return fmt.Errorf("cancel Control Agent Dispatches with Runtime Run: %w", err)
	}
	var failedTaskFilter any
	if failedTaskID != "" {
		failedTaskFilter = failedTaskID
	}
	_, err = tx.Exec(ctx, `
		UPDATE tasks
		SET status = 'CANCELLED',
		    result_summary = jsonb_build_object(
		        'error_code', $4::text,
		        'summary', $5::text
		    ),
		    completed_at = NOW(), updated_at = NOW()
		WHERE runtime_run_id = $1 AND project_id = $2
		  AND ($3::uuid IS NULL OR id <> $3::uuid)
		  AND status NOT IN ('COMPLETED', 'FAILED', 'CANCELLED')
	`, runID, projectID, failedTaskFilter, causeCode, causeSummary)
	if err != nil {
		return fmt.Errorf("cancel unfinished Runtime Tasks: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE agent_delegations AS delegation
		SET status='CANCELLED',
		    result_summary=jsonb_build_object(
		        'status','CANCELLED',
		        'summary',$4::text,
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
		    error_code=$3,
		    error_summary=$4,
		    completed_at=NOW(),reserved_budget='{}'::jsonb
		WHERE delegation.runtime_run_id=$1 AND delegation.project_id=$2
		  AND delegation.status IN ('PROPOSED','ACCEPTED','QUEUED','RUNNING')
	`, runID, projectID, causeCode, causeSummary); err != nil {
		return fmt.Errorf("cancel active Agent delegations during Runtime cancellation: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE agent_messages
		SET status='EXPIRED',lease_owner=NULL,lease_until=NULL,
		    last_error_code=$3,
		    last_error_summary=$4
		WHERE runtime_run_id=$1 AND project_id=$2 AND status IN ('PENDING','PROCESSING')
	`, runID, projectID, causeCode, causeSummary); err != nil {
		return fmt.Errorf("expire Agent messages during Runtime cancellation: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE approval_requests
		SET status='REVOKED',decided_at=NOW(),decision_reason=$3
		WHERE project_id=$2 AND status='PENDING'
		  AND task_id IN (SELECT id FROM tasks WHERE runtime_run_id=$1 AND project_id=$2)
	`, runID, projectID, causeSummary); err != nil {
		return fmt.Errorf("revoke pending approvals during Runtime cancellation: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE tool_runs
		SET status='CANCELLED',completed_at=COALESCE(completed_at,NOW())
		WHERE project_id=$2
		  AND task_id IN (SELECT id FROM tasks WHERE runtime_run_id=$1 AND project_id=$2)
		  AND status IN ('REQUESTED','POLICY_CHECKING','WAITING_APPROVAL','QUEUED','RUNNING')
	`, runID, projectID); err != nil {
		return fmt.Errorf("cancel active Tool Runs during Runtime cancellation: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE llm_invocations
		SET invocation_status='CANCELLED',finished_at=COALESCE(finished_at,NOW()),
		    error_code=$3,error_summary=$4
		WHERE run_id=$1 AND project_id=$2
		  AND invocation_status IN ('CREATED','RESERVED','SENT','STREAMING')
	`, runID, projectID, causeCode, causeSummary); err != nil {
		return fmt.Errorf("mark active Model invocations cancelled: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE agent_execution_steps
		SET status=CASE WHEN status='RUNNING' THEN 'FAILED' ELSE 'SKIPPED' END,
		    completed_at=COALESCE(completed_at,NOW()),error_code=$3
		WHERE project_id=$2
		  AND agent_run_id IN (SELECT id FROM agent_runs WHERE runtime_run_id=$1 AND project_id=$2)
		  AND status IN ('PENDING','RUNNING')
	`, runID, projectID, causeCode); err != nil {
		return fmt.Errorf("close unfinished Agent execution steps: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM task_leases
		WHERE task_id IN (
			SELECT id FROM tasks WHERE runtime_run_id = $1 AND project_id = $2
		)
	`, runID, projectID); err != nil {
		return fmt.Errorf("remove Runtime Task leases during cancellation: %w", err)
	}
	reservedRows, err := tx.Query(ctx, `
		SELECT resource_type, SUM(reserved_amount)::bigint
		FROM runtime_budget_reservations
		WHERE runtime_run_id = $1 AND project_id = $2 AND status = 'RESERVED'
		GROUP BY resource_type
	`, runID, projectID)
	if err != nil {
		return fmt.Errorf("load outstanding Runtime budget reservations: %w", err)
	}
	type reservationTotal struct {
		resource string
		amount   int64
	}
	totals := make([]reservationTotal, 0)
	for reservedRows.Next() {
		var total reservationTotal
		if err := reservedRows.Scan(&total.resource, &total.amount); err != nil {
			reservedRows.Close()
			return err
		}
		totals = append(totals, total)
	}
	if err := reservedRows.Err(); err != nil {
		reservedRows.Close()
		return err
	}
	reservedRows.Close()
	for _, total := range totals {
		if _, err := tx.Exec(ctx, `
			UPDATE runtime_budget_counters
			SET reserved_amount = reserved_amount - $3, updated_at = NOW()
			WHERE runtime_run_id = $1 AND project_id = $2
			  AND resource_type = $4 AND reserved_amount >= $3
		`, runID, projectID, total.amount, total.resource); err != nil {
			return fmt.Errorf("release Runtime %s budget reservation: %w", total.resource, err)
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE runtime_budget_reservations
		SET status = 'RELEASED', updated_at = NOW()
		WHERE runtime_run_id = $1 AND project_id = $2 AND status = 'RESERVED'
	`, runID, projectID); err != nil {
		return fmt.Errorf("mark outstanding Runtime reservations released: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM runtime_run_leases WHERE runtime_run_id = $1 AND project_id = $2
	`, runID, projectID); err != nil {
		return fmt.Errorf("remove Runtime Run lease during cancellation: %w", err)
	}
	return nil
}
