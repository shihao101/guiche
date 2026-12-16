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
) error {
	var lockedRunID string
	if err := tx.QueryRow(ctx, `
		SELECT id::text FROM runtime_runs WHERE id = $1 AND project_id = $2 FOR UPDATE
	`, runID, projectID).Scan(&lockedRunID); err != nil {
		return fmt.Errorf("lock failed Runtime Run before cancelling Agents: %w", err)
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
		    error_code = 'RUNTIME_RUN_ABORTED',
		    error_summary = 'Another task failed; remaining Agent work was cancelled.',
		    completed_at = NOW()
		WHERE runtime_run_id = $1 AND project_id = $2
		  AND status IN ('PROPOSED', 'VALIDATING', 'CREATED', 'QUEUED',
		                 'INITIALIZING', 'RUNNING', 'WAITING_MODEL', 'WAITING_TOOL',
		                 'WAITING_APPROVAL', 'WAITING_PARENT', 'PAUSED', 'COMPLETING',
		                 'CANCEL_REQUESTED')
	`, runID, projectID)
	if err != nil {
		return fmt.Errorf("cancel Agent Runs after Runtime failure: %w", err)
	}
	_, err = tx.Exec(ctx, `
		UPDATE tasks
		SET status = 'CANCELLED',
		    result_summary = jsonb_build_object(
		        'error_code', 'RUNTIME_RUN_ABORTED',
		        'summary', 'Another task failed; remaining tasks were cancelled.'
		    ),
		    completed_at = NOW(), updated_at = NOW()
		WHERE runtime_run_id = $1 AND project_id = $2
		  AND id <> $3
		  AND status NOT IN ('COMPLETED', 'FAILED', 'CANCELLED')
	`, runID, projectID, failedTaskID)
	if err != nil {
		return fmt.Errorf("cancel remaining Runtime Tasks: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE agent_delegations AS delegation
		SET status='CANCELLED',
		    result_summary=jsonb_build_object(
		        'status','CANCELLED',
		        'summary','Runtime Run failed; remaining delegated work was cancelled.',
		        'evidence_ids',COALESCE((
		            SELECT jsonb_agg(child_evidence.id)
		            FROM (
		                SELECT evidence_record.id::text AS id
		                FROM evidence evidence_record
		                WHERE evidence_record.project_id=delegation.project_id
		                  AND evidence_record.task_id=delegation.child_task_id
		                ORDER BY evidence_record.collected_at,evidence_record.id
		                LIMIT 100
		            ) child_evidence
		        ),'[]'::jsonb)
		    ),
		    error_code='RUNTIME_RUN_ABORTED',
		    error_summary='Runtime Run failed; remaining delegated work was cancelled.',
		    completed_at=NOW(),reserved_budget='{}'::jsonb
		WHERE delegation.runtime_run_id=$1 AND delegation.project_id=$2
		  AND delegation.status IN ('PROPOSED','ACCEPTED','QUEUED','RUNNING')
	`, runID, projectID); err != nil {
		return fmt.Errorf("cancel active Agent delegations after Runtime failure: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE agent_messages
		SET status='EXPIRED',lease_owner=NULL,lease_until=NULL,
		    last_error_code='RUNTIME_RUN_ABORTED',
		    last_error_summary='Runtime Run failed; remaining Agent messages were expired.'
		WHERE runtime_run_id=$1 AND project_id=$2 AND status IN ('PENDING','PROCESSING')
	`, runID, projectID); err != nil {
		return fmt.Errorf("expire Agent messages after Runtime failure: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM task_leases
		WHERE task_id IN (
			SELECT id FROM tasks WHERE runtime_run_id = $1 AND project_id = $2
		)
	`, runID, projectID); err != nil {
		return fmt.Errorf("remove Runtime Task leases after failure: %w", err)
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
		return fmt.Errorf("remove Runtime Run lease after terminal failure: %w", err)
	}
	return nil
}
