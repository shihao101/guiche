package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/shihao101/guiche/internal/identity"
)

func (r *PostgresRepository) markAgentRunRunning(ctx context.Context, lease TaskLease) error {
	hash := sha256.Sum256([]byte(lease.Token))
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Agent Run activation: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := verifyTaskLease(ctx, tx, lease, hash[:]); err != nil {
		return err
	}
	var status string
	err = tx.QueryRow(ctx, `
		SELECT status FROM agent_runs
		WHERE id = $1 AND project_id = $2 AND task_id = $3
		FOR UPDATE
	`, lease.AgentRunID, lease.ProjectID, lease.TaskID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrTaskNotFound
	}
	if err != nil {
		return fmt.Errorf("load Agent Run lifecycle state: %w", err)
	}
	if status == "INITIALIZING" {
		command, err := tx.Exec(ctx, `
			UPDATE agent_runs
			SET status = 'RUNNING'
			WHERE id = $1 AND project_id = $2 AND status = 'INITIALIZING'
		`, lease.AgentRunID, lease.ProjectID)
		if err != nil {
			return fmt.Errorf("activate Agent Run: %w", err)
		}
		if command.RowsAffected() != 1 {
			return errors.New("Agent Run state changed during activation")
		}
		stepID, err := identity.NewUUID()
		if err != nil {
			return err
		}
		var stepNumber int
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(MAX(step_number), 0) + 1
			FROM agent_execution_steps WHERE agent_run_id = $1
		`, lease.AgentRunID).Scan(&stepNumber); err != nil {
			return fmt.Errorf("allocate Agent context step number: %w", err)
		}
		input, _ := json.Marshal(map[string]any{
			"task_id": lease.TaskID,
			"runtime_run_id": lease.RuntimeRunID,
			"lease_generation": lease.Generation,
			"worker_id": lease.WorkerID,
		})
		_, err = tx.Exec(ctx, `
			INSERT INTO agent_execution_steps (
				id, agent_run_id, project_id, step_number, step_type, status,
				input_reference, started_at, completed_at
			) VALUES ($1, $2, $3, $4, 'CONTEXT_BUILT', 'COMPLETED', $5, NOW(), NOW())
		`, stepID, lease.AgentRunID, lease.ProjectID, stepNumber, input)
		if err != nil {
			return fmt.Errorf("persist Agent context construction step: %w", err)
		}
	} else if status != "RUNNING" {
		return fmt.Errorf("Agent Run cannot enter execution from %s", status)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Agent Run activation: %w", err)
	}
	return nil
}
