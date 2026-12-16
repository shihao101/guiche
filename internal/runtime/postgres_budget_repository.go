package runtime

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/shihao101/guiche/internal/identity"
)

func (r *PostgresRepository) ReserveBudget(
	ctx context.Context,
	runID, projectID, resourceType string,
	amount int64,
	idempotencyKey string,
) (BudgetReservation, error) {
	if runID == "" || projectID == "" || resourceType == "" ||
		amount <= 0 || idempotencyKey == "" || len(idempotencyKey) > 128 {
		return BudgetReservation{}, errors.New("valid runtime budget reservation fields are required")
	}
	reservationID, err := identity.NewUUID()
	if err != nil {
		return BudgetReservation{}, err
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return BudgetReservation{}, fmt.Errorf("begin runtime budget reservation: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var existing BudgetReservation
	err = tx.QueryRow(ctx, `
		SELECT id::text, runtime_run_id::text, project_id::text,
		       resource_type, reserved_amount, status, idempotency_key
		FROM runtime_budget_reservations
		WHERE runtime_run_id = $1 AND idempotency_key = $2
		FOR UPDATE
	`, runID, idempotencyKey).Scan(
		&existing.ID, &existing.RuntimeRunID, &existing.ProjectID,
		&existing.ResourceType, &existing.Amount, &existing.Status, &existing.IdempotencyKey,
	)
	if err == nil {
		if existing.ResourceType != resourceType || existing.Amount != amount ||
			(existing.Status != "RESERVED" && existing.Status != "COMMITTED") {
			return BudgetReservation{}, ErrDuplicateRequest
		}
		if err := tx.Commit(ctx); err != nil {
			return BudgetReservation{}, fmt.Errorf("commit idempotent budget lookup: %w", err)
		}
		return existing, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return BudgetReservation{}, fmt.Errorf("load existing budget reservation: %w", err)
	}

	// A missing counter means the operator did not configure a ceiling.
	// Materialize an effectively unbounded counter so usage remains auditable.
	_, err = tx.Exec(ctx, `
		INSERT INTO runtime_budget_counters (runtime_run_id, project_id, resource_type, max_amount)
		VALUES ($1, $2, $3, 9223372036854775807)
		ON CONFLICT DO NOTHING
	`, runID, projectID, resourceType)
	if err != nil {
		return BudgetReservation{}, fmt.Errorf("initialize unbounded runtime budget counter: %w", err)
	}
	var reserved int64
	err = tx.QueryRow(ctx, `
		UPDATE runtime_budget_counters counter
		SET reserved_amount = reserved_amount + $4,
		    updated_at = NOW()
		FROM runtime_runs run
		WHERE counter.runtime_run_id = $1
		  AND counter.project_id = $2
		  AND counter.resource_type = $3
		  AND counter.runtime_run_id = run.id
		  AND counter.project_id = run.project_id
		  AND run.status IN ('INITIALIZING', 'PLANNING', 'RUNNING')
		  AND (counter.max_amount = 0 OR counter.used_amount + counter.reserved_amount + $4 <= counter.max_amount)
		RETURNING counter.reserved_amount
	`, runID, projectID, resourceType, amount).Scan(&reserved)
	if errors.Is(err, pgx.ErrNoRows) {
		return BudgetReservation{}, ErrBudgetExhausted
	}
	if err != nil {
		return BudgetReservation{}, fmt.Errorf("atomically reserve runtime budget: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO runtime_budget_reservations (
			id, runtime_run_id, project_id, resource_type, reserved_amount,
			status, idempotency_key
		) VALUES ($1, $2, $3, $4, $5, 'RESERVED', $6)
	`, reservationID, runID, projectID, resourceType, amount, idempotencyKey)
	if err != nil {
		return BudgetReservation{}, fmt.Errorf("persist runtime budget reservation: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return BudgetReservation{}, fmt.Errorf("commit runtime budget reservation: %w", err)
	}
	return BudgetReservation{
		ID: reservationID, RuntimeRunID: runID, ProjectID: projectID,
		ResourceType: resourceType, Amount: amount, Status: "RESERVED",
		IdempotencyKey: idempotencyKey,
	}, nil
}

func (r *PostgresRepository) CommitBudget(ctx context.Context, reservationID string, actualAmount int64) error {
	if reservationID == "" || actualAmount < 0 {
		return errors.New("reservation ID and non-negative actual budget amount are required")
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin runtime budget settlement: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var runID, projectID, resourceType, status string
	var reservedAmount int64
	err = tx.QueryRow(ctx, `
		SELECT runtime_run_id::text, project_id::text, resource_type, status, reserved_amount
		FROM runtime_budget_reservations
		WHERE id = $1
		FOR UPDATE
	`, reservationID).Scan(&runID, &projectID, &resourceType, &status, &reservedAmount)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrBudgetReservationNotFound
	}
	if err != nil {
		return fmt.Errorf("load runtime budget reservation: %w", err)
	}
	if status == "COMMITTED" {
		var recorded int64
		if err := tx.QueryRow(ctx, "SELECT actual_amount FROM runtime_budget_reservations WHERE id = $1", reservationID).Scan(&recorded); err != nil {
			return err
		}
		if recorded != actualAmount {
			return ErrDuplicateRequest
		}
		return tx.Commit(ctx)
	}
	if status != "RESERVED" || actualAmount > reservedAmount {
		return ErrBudgetSettlementInvalid
	}
	counter, err := tx.Exec(ctx, `
		UPDATE runtime_budget_counters
		SET reserved_amount = reserved_amount - $3,
		    used_amount = used_amount + $4,
		    updated_at = NOW()
		WHERE runtime_run_id = $1
		  AND resource_type = $2
		  AND reserved_amount >= $3
		  AND (max_amount = 0 OR used_amount + $4 <= max_amount)
	`, runID, resourceType, reservedAmount, actualAmount)
	if err != nil {
		return fmt.Errorf("settle runtime budget counter: %w", err)
	}
	if counter.RowsAffected() != 1 {
		return ErrBudgetSettlementInvalid
	}
	command, err := tx.Exec(ctx, `
		UPDATE runtime_budget_reservations
		SET actual_amount = $2, status = 'COMMITTED', updated_at = NOW()
		WHERE id = $1 AND status = 'RESERVED'
	`, reservationID, actualAmount)
	if err != nil || command.RowsAffected() != 1 {
		return fmt.Errorf("commit runtime budget reservation: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit runtime budget settlement transaction: %w", err)
	}
	return nil
}

func (r *PostgresRepository) ReleaseBudget(ctx context.Context, reservationID string) error {
	if reservationID == "" {
		return errors.New("reservation ID is required")
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin runtime budget release: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var runID, projectID, resourceType, status string
	var taskID *string
	var amount int64
	err = tx.QueryRow(ctx, `
		SELECT runtime_run_id::text, project_id::text, task_id::text, resource_type, status, reserved_amount
		FROM runtime_budget_reservations
		WHERE id = $1
		FOR UPDATE
	`, reservationID).Scan(&runID, &projectID, &taskID, &resourceType, &status, &amount)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrBudgetReservationNotFound
	}
	if err != nil {
		return fmt.Errorf("load runtime budget reservation for release: %w", err)
	}
	if status == "RELEASED" {
		return tx.Commit(ctx)
	}
	if status != "RESERVED" {
		return ErrBudgetSettlementInvalid
	}
	counter, err := tx.Exec(ctx, `
		UPDATE runtime_budget_counters
		SET reserved_amount = reserved_amount - $3, updated_at = NOW()
		WHERE runtime_run_id = $1 AND resource_type = $2 AND reserved_amount >= $3
	`, runID, resourceType, amount)
	if err != nil {
		return fmt.Errorf("release runtime budget counter: %w", err)
	}
	if counter.RowsAffected() != 1 {
		return ErrBudgetSettlementInvalid
	}
	// A Task-scoped model reservation increments used_model_calls at reserve
	// time. Releasing an unused phase must return both Task and Run quota.
	if taskID != nil && resourceType == "MODEL_CALLS" {
		taskUpdate, taskErr := tx.Exec(ctx, `
			UPDATE task_budgets
			SET used_model_calls = GREATEST(used_model_calls - $3, 0), updated_at = NOW()
			WHERE task_id = $1 AND project_id = $2
		`, *taskID, projectID, amount)
		if taskErr != nil {
			return fmt.Errorf("release Task model call quota: %w", taskErr)
		}
		if taskUpdate.RowsAffected() != 1 {
			return ErrBudgetSettlementInvalid
		}
	}
	command, err := tx.Exec(ctx, `
		UPDATE runtime_budget_reservations
		SET status = 'RELEASED', updated_at = NOW()
		WHERE id = $1 AND status = 'RESERVED'
	`, reservationID)
	if err != nil || command.RowsAffected() != 1 {
		return fmt.Errorf("release runtime budget reservation: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit runtime budget release: %w", err)
	}
	return nil
}

var _ Repository = (*PostgresRepository)(nil)
