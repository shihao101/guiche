package runtime

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/shihao101/guiche/internal/identity"
)

// ReserveTaskModelBudget reserves one Agent model phase against both the
// Task-level profile quota and the Runtime-wide quota in a single transaction.
func (r *PostgresRepository) ReserveTaskModelBudget(
	ctx context.Context,
	lease TaskLease,
	amount int64,
	phase string,
) (BudgetReservation, error) {
	if lease.TaskID == "" || lease.ProjectID == "" || lease.RuntimeRunID == "" ||
		lease.AgentRunID == "" || lease.WorkerID == "" || lease.Token == "" ||
		amount <= 0 || phase == "" || len(phase) > 48 {
		return BudgetReservation{}, errors.New("valid Task lease, Agent Run, model amount and phase are required")
	}
	reservationID, err := identity.NewUUID()
	if err != nil {
		return BudgetReservation{}, err
	}
	tokenHash := sha256.Sum256([]byte(lease.Token))
	idempotencyKey := "agent:" + lease.AgentRunID + ":" + phase + ":calls"

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return BudgetReservation{}, fmt.Errorf("begin Task model budget reservation: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var valid bool
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM task_leases task_lease
			JOIN tasks task ON task.id = task_lease.task_id
				AND task.project_id = task_lease.project_id
			JOIN runtime_runs run ON run.id = task.runtime_run_id
				AND run.project_id = task.project_id
			WHERE task_lease.task_id = $1
			  AND task_lease.project_id = $2
			  AND task_lease.worker_id = $3
			  AND task_lease.lease_token_hash = $4
			  AND task_lease.lease_generation = $5
			  AND task_lease.agent_run_id = $6
			  AND task_lease.leased_until > NOW()
			  AND task.lease_generation = task_lease.lease_generation
			  AND task.status = 'RUNNING'
			  AND run.status = 'RUNNING'
		)
	`, lease.TaskID, lease.ProjectID, lease.WorkerID, tokenHash[:],
		lease.Generation, lease.AgentRunID).Scan(&valid)
	if err != nil {
		return BudgetReservation{}, fmt.Errorf("validate current Task lease for model budget: %w", err)
	}
	if !valid {
		return BudgetReservation{}, ErrTaskLeaseLost
	}

	var existing BudgetReservation
	err = tx.QueryRow(ctx, `
		SELECT id::text, runtime_run_id::text, project_id::text,
		       resource_type, reserved_amount, status, idempotency_key
		FROM runtime_budget_reservations
		WHERE runtime_run_id = $1 AND idempotency_key = $2
		FOR UPDATE
	`, lease.RuntimeRunID, idempotencyKey).Scan(
		&existing.ID, &existing.RuntimeRunID, &existing.ProjectID,
		&existing.ResourceType, &existing.Amount, &existing.Status, &existing.IdempotencyKey,
	)
	if err == nil {
		if existing.ResourceType != "MODEL_CALLS" || existing.Amount != amount ||
			(existing.Status != "RESERVED" && existing.Status != "COMMITTED") {
			return BudgetReservation{}, ErrDuplicateRequest
		}
		if err := tx.Commit(ctx); err != nil {
			return BudgetReservation{}, fmt.Errorf("commit idempotent Task model budget lookup: %w", err)
		}
		return existing, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return BudgetReservation{}, fmt.Errorf("load existing Task model budget reservation: %w", err)
	}

	taskUpdate, err := tx.Exec(ctx, `
		UPDATE task_budgets
		SET used_model_calls = used_model_calls + $3, updated_at = NOW()
		WHERE task_id = $1 AND project_id = $2
		  AND (max_model_calls <= 0 OR used_model_calls + $3 <= max_model_calls)
	`, lease.TaskID, lease.ProjectID, amount)
	if err != nil {
		return BudgetReservation{}, fmt.Errorf("reserve Task model call quota: %w", err)
	}
	if taskUpdate.RowsAffected() != 1 {
		return BudgetReservation{}, ErrBudgetExhausted
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO runtime_budget_counters (runtime_run_id, project_id, resource_type, max_amount)
		VALUES ($1, $2, 'MODEL_CALLS', 0)
		ON CONFLICT DO NOTHING
	`, lease.RuntimeRunID, lease.ProjectID)
	if err != nil {
		return BudgetReservation{}, fmt.Errorf("initialize unlimited Runtime model-call counter: %w", err)
	}
	runUpdate, err := tx.Exec(ctx, `
		UPDATE runtime_budget_counters
		SET reserved_amount = reserved_amount + $3, updated_at = NOW()
		WHERE runtime_run_id = $1 AND project_id = $2
		  AND resource_type = 'MODEL_CALLS'
		  AND (max_amount = 0 OR used_amount + reserved_amount + $3 <= max_amount)
	`, lease.RuntimeRunID, lease.ProjectID, amount)
	if err != nil {
		return BudgetReservation{}, fmt.Errorf("reserve Runtime model call quota: %w", err)
	}
	if runUpdate.RowsAffected() != 1 {
		return BudgetReservation{}, ErrBudgetExhausted
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO runtime_budget_reservations (
			id, runtime_run_id, project_id, task_id, agent_run_id,
			resource_type, reserved_amount, status, idempotency_key
		) VALUES ($1, $2, $3, $4, $5, 'MODEL_CALLS', $6, 'RESERVED', $7)
	`, reservationID, lease.RuntimeRunID, lease.ProjectID, lease.TaskID,
		lease.AgentRunID, amount, idempotencyKey)
	if err != nil {
		return BudgetReservation{}, fmt.Errorf("persist Task model call reservation: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return BudgetReservation{}, fmt.Errorf("commit Task model call reservation: %w", err)
	}
	return BudgetReservation{
		ID: reservationID, RuntimeRunID: lease.RuntimeRunID,
		ProjectID: lease.ProjectID, ResourceType: "MODEL_CALLS",
		Amount: amount, Status: "RESERVED", IdempotencyKey: idempotencyKey,
	}, nil
}
