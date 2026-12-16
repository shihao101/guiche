package runtime

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shihao101/guiche/internal/identity"
)

func (r *PostgresRepository) ClaimNextRun(ctx context.Context, workerID string, leaseTTLSeconds int) (*RunLease, error) {
	if workerID == "" || leaseTTLSeconds < 5 || leaseTTLSeconds > 300 {
		return nil, errors.New("worker ID and lease TTL between 5 and 300 seconds are required")
	}
	token, err := identity.NewOpaqueToken(32)
	if err != nil {
		return nil, fmt.Errorf("generate runtime lease token: %w", err)
	}
	tokenHash := sha256.Sum256([]byte(token))

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin runtime run claim: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	run, err := scanRuntimeRun(tx.QueryRow(ctx, runtimeRunSelect+`
		WHERE (
			rr.status = 'QUEUED'
			OR (
				rr.status IN ('INITIALIZING', 'PLANNING')
				AND NOT EXISTS (
					SELECT 1 FROM runtime_run_leases active_lease
					WHERE active_lease.runtime_run_id = rr.id
					  AND active_lease.leased_until > NOW()
				)
			)
		)
		ORDER BY
			CASE WHEN rr.status = 'QUEUED' THEN 0 ELSE 1 END,
			rr.created_at, rr.id
		LIMIT 1
		FOR UPDATE OF rr SKIP LOCKED
	`))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("select next runtime run: %w", err)
	}

	var generation int64
	if err := tx.QueryRow(ctx, `
		UPDATE runtime_runs
		SET status = 'INITIALIZING',
		    lease_generation = lease_generation + 1,
		    started_at = COALESCE(started_at, NOW()),
		    updated_at = NOW()
		WHERE id = $1 AND project_id = $2
		RETURNING lease_generation
	`, run.ID, run.ProjectID).Scan(&generation); err != nil {
		return nil, fmt.Errorf("advance runtime run fencing generation: %w", err)
	}

	var expiresAt time.Time
	if err := tx.QueryRow(ctx, `
		INSERT INTO runtime_run_leases (
			runtime_run_id, project_id, worker_id, lease_token_hash,
			lease_generation, leased_until, heartbeat_at
		) VALUES ($1, $2, $3, $4, $5, NOW() + ($6 * INTERVAL '1 second'), NOW())
		ON CONFLICT (runtime_run_id) DO UPDATE
		SET worker_id = EXCLUDED.worker_id,
		    lease_token_hash = EXCLUDED.lease_token_hash,
		    lease_generation = EXCLUDED.lease_generation,
		    leased_until = EXCLUDED.leased_until,
		    heartbeat_at = NOW()
		RETURNING leased_until
	`, run.ID, run.ProjectID, workerID, tokenHash[:], generation, leaseTTLSeconds).Scan(&expiresAt); err != nil {
		return nil, fmt.Errorf("persist runtime run lease: %w", err)
	}

	if err := appendRuntimeEvent(ctx, tx, run.ProjectID, run.EngagementID, "",
		"RUNTIME_RUN_CLAIMED", "Orchestrator Worker 已领取运行并开始加载上下文。",
		map[string]any{"run_id": run.ID, "worker_id": workerID, "lease_generation": generation}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit runtime run lease: %w", err)
	}

	run.Status = RunInitializing
	return &RunLease{
		Run: run, WorkerID: workerID, Token: token,
		Generation: generation, ExpiresAt: expiresAt,
	}, nil
}

func (r *PostgresRepository) HeartbeatRun(ctx context.Context, lease RunLease, leaseTTLSeconds int) (RunLease, error) {
	if leaseTTLSeconds < 5 || leaseTTLSeconds > 300 {
		return RunLease{}, errors.New("runtime run lease heartbeat TTL must be between 5 and 300 seconds")
	}
	hash := sha256.Sum256([]byte(lease.Token))
	var expiresAt time.Time
	err := r.pool.QueryRow(ctx, `
		UPDATE runtime_run_leases
		SET leased_until = NOW() + ($6 * INTERVAL '1 second'),
		    heartbeat_at = NOW()
		WHERE runtime_run_id = $1
		  AND project_id = $2
		  AND worker_id = $3
		  AND lease_token_hash = $4
		  AND lease_generation = $5
		  AND leased_until > NOW()
		  AND EXISTS (
			SELECT 1 FROM runtime_runs rr
			WHERE rr.id = $1 AND rr.project_id = $2
			  AND rr.lease_generation = $5
			  AND rr.status IN ('INITIALIZING', 'PLANNING', 'RUNNING')
		  )
		RETURNING leased_until
	`, lease.Run.ID, lease.Run.ProjectID, lease.WorkerID, hash[:], lease.Generation, leaseTTLSeconds).Scan(&expiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return RunLease{}, ErrRunLeaseLost
	}
	if err != nil {
		return RunLease{}, fmt.Errorf("heartbeat runtime run lease: %w", err)
	}
	lease.ExpiresAt = expiresAt
	return lease, nil
}

func (r *PostgresRepository) TransitionRun(
	ctx context.Context,
	lease RunLease,
	next RunStatus,
	errorCode string,
	errorSummary string,
) error {
	hash := sha256.Sum256([]byte(lease.Token))
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin runtime state transition: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	if err := verifyRuntimeLease(ctx, tx, lease, hash[:]); err != nil {
		return err
	}
	var current RunStatus
	if err := tx.QueryRow(ctx, `
		SELECT status FROM runtime_runs
		WHERE id = $1 AND project_id = $2
		FOR UPDATE
	`, lease.Run.ID, lease.Run.ProjectID).Scan(&current); err != nil {
		return fmt.Errorf("load runtime run state: %w", err)
	}
	if !validRunTransition(current, next) {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, current, next)
	}
	_, err = tx.Exec(ctx, `
		UPDATE runtime_runs
		SET status = $3,
		    last_error_code = NULLIF($4, ''),
		    last_error_summary = NULLIF($5, ''),
		    completed_at = CASE
				WHEN $3 IN ('SUCCEEDED', 'FAILED', 'CANCELLED', 'BUDGET_EXHAUSTED') THEN NOW()
				ELSE completed_at
			END,
		    updated_at = NOW()
		WHERE id = $1 AND project_id = $2
	`, lease.Run.ID, lease.Run.ProjectID, string(next), errorCode, errorSummary)
	if err != nil {
		return fmt.Errorf("persist runtime run state: %w", err)
	}
	if isTerminalRunStatus(next) {
		if _, err := tx.Exec(ctx, `
			DELETE FROM runtime_run_leases
			WHERE runtime_run_id = $1
			  AND worker_id = $2
			  AND lease_generation = $3
		`, lease.Run.ID, lease.WorkerID, lease.Generation); err != nil {
			return fmt.Errorf("release terminal runtime run lease: %w", err)
		}
	}
	var sourceControlTurnID string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(source_control_turn_id::text,'')
		FROM runtime_runs
		WHERE id=$1 AND project_id=$2
	`, lease.Run.ID, lease.Run.ProjectID).Scan(&sourceControlTurnID); err != nil {
		return fmt.Errorf("load Manual Console source for Runtime state transition: %w", err)
	}
	if sourceControlTurnID != "" {
		if isTerminalRunStatus(next) {
			finalStatus := "FAILED"
			switch next {
			case RunSucceeded:
				finalStatus = "COMPLETED"
			case RunCancelled:
				finalStatus = "CANCELLED"
			}
			summary := strings.TrimSpace(errorSummary)
			if summary == "" {
				summary = fmt.Sprintf("Runtime Run 已结束，最终状态：%s。", next)
			}
			if err := completeManualConsoleTurnInTx(ctx, tx, lease.Run.ID, lease.Run.ProjectID, finalStatus, summary); err != nil {
				return fmt.Errorf("finalize Manual Console Turn after Runtime transition: %w", err)
			}
		} else {
			turnStatus := controlTurnStatusForRunStatus(next)
			if turnStatus != "" {
				if _, err := tx.Exec(ctx, `
					UPDATE control_turns
					SET status=$2,completed_at=NULL
					WHERE id=$1 AND project_id=$3
					  AND status NOT IN ('COMPLETED','FAILED','CANCELLED')
				`, sourceControlTurnID, turnStatus, lease.Run.ProjectID); err != nil {
					return fmt.Errorf("synchronize Manual Console Turn Runtime status: %w", err)
				}
				if err := appendControlTurnEventInTx(ctx, tx, sourceControlTurnID,
					"RUNTIME_RUN_STATUS_CHANGED", map[string]any{
						"runtime_run_id": lease.Run.ID,
						"from": current,
						"to": next,
						"turn_status": turnStatus,
						"error_code": errorCode,
					}); err != nil {
					return fmt.Errorf("publish Runtime status transition to Agent Console: %w", err)
				}
			}
		}
	}
	if err := appendRuntimeEvent(ctx, tx, lease.Run.ProjectID, lease.Run.EngagementID, "",
		"RUNTIME_RUN_STATUS_CHANGED", "AI Runtime 状态已更新。",
		map[string]any{"run_id": lease.Run.ID, "from": current, "to": next, "error_code": errorCode}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit runtime run state transition: %w", err)
	}
	return nil
}

func verifyRuntimeLease(ctx context.Context, tx pgx.Tx, lease RunLease, tokenHash []byte) error {
	var valid bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM runtime_run_leases lease
			JOIN runtime_runs rr ON rr.id = lease.runtime_run_id
				AND rr.project_id = lease.project_id
			WHERE lease.runtime_run_id = $1
			  AND lease.project_id = $2
			  AND lease.worker_id = $3
			  AND lease.lease_token_hash = $4
			  AND lease.lease_generation = $5
			  AND lease.leased_until > NOW()
			  AND rr.lease_generation = lease.lease_generation
		)
	`, lease.Run.ID, lease.Run.ProjectID, lease.WorkerID, tokenHash, lease.Generation).Scan(&valid)
	if err != nil {
		return fmt.Errorf("verify runtime run lease: %w", err)
	}
	if !valid {
		return ErrRunLeaseLost
	}
	return nil
}

func validRunTransition(current, next RunStatus) bool {
	allowed := map[RunStatus]map[RunStatus]bool{
		RunQueued:          {RunInitializing: true, RunCancelled: true},
		RunInitializing:    {RunPlanning: true, RunFailed: true, RunWaitingUser: true, RunCancelled: true},
		RunPlanning:        {RunRunning: true, RunFailed: true, RunWaitingUser: true, RunWaitingApproval: true, RunBudgetExhausted: true, RunCancelled: true},
		RunRunning:         {RunWaitingApproval: true, RunWaitingUser: true, RunPaused: true, RunCancelling: true, RunSucceeded: true, RunFailed: true, RunBudgetExhausted: true},
		RunWaitingApproval: {RunQueued: true, RunPaused: true, RunCancelled: true, RunFailed: true},
		RunWaitingUser:     {RunQueued: true, RunPaused: true, RunCancelled: true},
		RunPaused:          {RunQueued: true, RunCancelled: true},
		RunCancelling:      {RunCancelled: true, RunFailed: true},
	}
	return allowed[current][next]
}

func isTerminalRunStatus(status RunStatus) bool {
	switch status {
	case RunSucceeded, RunFailed, RunCancelled, RunBudgetExhausted:
		return true
	default:
		return false
	}
}

func (r *PostgresRepository) ReleaseRunLease(ctx context.Context, lease RunLease) error {
	hash := sha256.Sum256([]byte(lease.Token))
	command, err := r.pool.Exec(ctx, `
		DELETE FROM runtime_run_leases
		WHERE runtime_run_id = $1
		  AND project_id = $2
		  AND worker_id = $3
		  AND lease_token_hash = $4
		  AND lease_generation = $5
		  AND leased_until > NOW()
	`, lease.Run.ID, lease.Run.ProjectID, lease.WorkerID, hash[:], lease.Generation)
	if err != nil {
		return fmt.Errorf("release runtime run lease: %w", err)
	}
	if command.RowsAffected() == 0 {
		return ErrRunLeaseLost
	}
	return nil
}
