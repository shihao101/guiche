package runtime

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/shihao101/guiche/internal/identity"
)

// finalizeRuntimeRunAfterTaskCompletionInTx serializes the end-of-batch decision
// on the Run row. It either keeps the Run active, queues a bounded Coverage-driven
// re-plan, or commits a terminal state in the same transaction as Task completion.
func finalizeRuntimeRunAfterTaskCompletionInTx(ctx context.Context, tx pgx.Tx, lease TaskLease) error {
	var runStatus, sourceControlTurnID string
	if err := tx.QueryRow(ctx, `
		SELECT status, COALESCE(source_control_turn_id::text, '')
		FROM runtime_runs
		WHERE id = $1 AND project_id = $2
		FOR UPDATE
	`, lease.RuntimeRunID, lease.ProjectID).Scan(&runStatus, &sourceControlTurnID); err != nil {
		return fmt.Errorf("lock Runtime Run for completion gate: %w", err)
	}
	if runStatus != string(RunRunning) {
		return nil
	}

	var pendingCount, failedCount, delegatedFailedCount, completedCount int64
	if err := tx.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE task.status NOT IN ('COMPLETED', 'FAILED', 'CANCELLED')),
			COUNT(*) FILTER (WHERE task.status = 'FAILED' AND delegation.id IS NULL),
			COUNT(*) FILTER (WHERE task.status = 'FAILED' AND delegation.id IS NOT NULL),
			COUNT(*) FILTER (WHERE task.status = 'COMPLETED')
		FROM tasks task
		LEFT JOIN agent_delegations delegation
		  ON delegation.child_task_id=task.id AND delegation.project_id=task.project_id
		 AND delegation.runtime_run_id=task.runtime_run_id
		WHERE task.runtime_run_id = $1 AND task.project_id = $2
	`, lease.RuntimeRunID, lease.ProjectID).Scan(&pendingCount, &failedCount, &delegatedFailedCount, &completedCount); err != nil {
		return fmt.Errorf("count Runtime Task terminal states: %w", err)
	}
	if pendingCount > 0 {
		return nil
	}

	var actionableCoverage, blockedCoverage int64
	if err := tx.QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE coverage.status IN ('IN_PROGRESS', 'PLANNED', 'NOT_TESTED', 'NOT_ASSESSED')),
			COUNT(*) FILTER (WHERE coverage.status = 'BLOCKED')
		FROM coverage_items coverage
		LEFT JOIN tasks latest_task
		  ON latest_task.id = coverage.latest_task_id
		 AND latest_task.project_id = coverage.project_id
		WHERE coverage.project_id = $1
		  AND coverage.engagement_id = $2
		  AND (coverage.latest_task_id IS NULL OR latest_task.runtime_run_id = $3)
	`, lease.ProjectID, lease.EngagementID, lease.RuntimeRunID).Scan(&actionableCoverage, &blockedCoverage); err != nil {
		return fmt.Errorf("evaluate Run Coverage completion gate: %w", err)
	}

	if failedCount > 0 {
		summary := fmt.Sprintf("当前计划有 %d 个 Task 完成、%d 个顶层 Task 失败、%d 个委派子 Task 失败。Run 已停止；请检查失败 Agent 的执行事件与证据后再决定是否重试。", completedCount, failedCount, delegatedFailedCount)
		if _, err := tx.Exec(ctx, `
			UPDATE runtime_runs
			SET status = 'FAILED', completed_at = NOW(), updated_at = NOW(),
			    last_error_code = 'TASK_BATCH_FAILED', last_error_summary = $3
			WHERE id = $1 AND project_id = $2 AND status = 'RUNNING'
		`, lease.RuntimeRunID, lease.ProjectID, summary); err != nil {
			return fmt.Errorf("mark Runtime Run failed after Task batch: %w", err)
		}
		if err := completeManualConsoleTurnInTx(ctx, tx, lease.RuntimeRunID, lease.ProjectID, "FAILED", summary); err != nil {
			return fmt.Errorf("finalize failed Manual Console Control Turn: %w", err)
		}
		return appendRuntimeEvent(ctx, tx, lease.ProjectID, lease.EngagementID, lease.TaskID,
			"RUNTIME_RUN_FAILED", summary, map[string]any{
				"runtime_run_id": lease.RuntimeRunID, "completed_task_count": completedCount,
				"failed_task_count": failedCount, "actionable_coverage_count": actionableCoverage,
			})
	}

	if actionableCoverage == 0 {
		findingCount := int64(0)
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(DISTINCT finding.id)
			FROM findings finding
			JOIN finding_evidence link
			  ON link.finding_id = finding.id AND link.project_id = finding.project_id
			JOIN evidence evidence
			  ON evidence.id = link.evidence_id AND evidence.project_id = link.project_id
			JOIN tasks task
			  ON task.id = evidence.task_id AND task.project_id = evidence.project_id
			WHERE task.runtime_run_id = $1 AND task.project_id = $2
		`, lease.RuntimeRunID, lease.ProjectID).Scan(&findingCount); err != nil {
			return fmt.Errorf("count Evidence-backed Run Findings: %w", err)
		}
		summary := fmt.Sprintf("当前可执行 Coverage 已完成。%d 个 Task 已完成，%d 个委派子 Task 失败并已回传父 Agent，关联 %d 条有证据的 Finding；另有 %d 项 BLOCKED Coverage 保留为阻塞项，不会在条件未变化时自动重试。", completedCount, delegatedFailedCount, findingCount, blockedCoverage)
		if _, err := tx.Exec(ctx, `
			UPDATE runtime_runs
			SET status = 'SUCCEEDED', completed_at = NOW(), updated_at = NOW(),
			    last_error_code = NULL, last_error_summary = NULL
			WHERE id = $1 AND project_id = $2 AND status = 'RUNNING'
		`, lease.RuntimeRunID, lease.ProjectID); err != nil {
			return fmt.Errorf("mark Runtime Run complete after Coverage review: %w", err)
		}
		if err := completeManualConsoleTurnInTx(ctx, tx, lease.RuntimeRunID, lease.ProjectID, "COMPLETED", summary); err != nil {
			return fmt.Errorf("finalize completed Manual Console Control Turn: %w", err)
		}
		return appendRuntimeEvent(ctx, tx, lease.ProjectID, lease.EngagementID, lease.TaskID,
			"RUNTIME_RUN_COMPLETED", summary, map[string]any{
				"runtime_run_id": lease.RuntimeRunID, "completed_task_count": completedCount,
				"finding_count": findingCount, "blocked_coverage_count": blockedCoverage,
			})
	}

	// A missing REPLAN_COUNT counter means the operator did not configure a
	// ceiling. Materialize the canonical zero/unlimited counter before use.
	if _, err := tx.Exec(ctx, `
		INSERT INTO runtime_budget_counters (runtime_run_id, project_id, resource_type, max_amount)
		VALUES ($1, $2, 'REPLAN_COUNT', 0)
		ON CONFLICT DO NOTHING
	`, lease.RuntimeRunID, lease.ProjectID); err != nil {
		return fmt.Errorf("initialize unlimited Coverage re-plan counter: %w", err)
	}

	var replanNumber int64
	if err := tx.QueryRow(ctx, `
		UPDATE runtime_budget_counters
		SET used_amount = used_amount + 1, updated_at = NOW()
		WHERE runtime_run_id = $1 AND project_id = $2
		  AND resource_type = 'REPLAN_COUNT'
		  AND (max_amount = 0 OR used_amount + reserved_amount + 1 <= max_amount)
		RETURNING used_amount
	`, lease.RuntimeRunID, lease.ProjectID).Scan(&replanNumber); err != nil {
		if err != pgx.ErrNoRows {
			return fmt.Errorf("atomically consume Coverage re-plan budget: %w", err)
		}
		summary := fmt.Sprintf("仍有 %d 项可继续的 Coverage 未完成，但 Run 的 REPLAN_COUNT 预算已耗尽。系统已停止自动调度，未完成项保留在 Coverage Matrix 中等待后续人工指令。", actionableCoverage)
		if _, updateErr := tx.Exec(ctx, `
			UPDATE runtime_runs
			SET status = 'BUDGET_EXHAUSTED', completed_at = NOW(), updated_at = NOW(),
			    last_error_code = 'REPLAN_BUDGET_EXHAUSTED', last_error_summary = $3
			WHERE id = $1 AND project_id = $2 AND status = 'RUNNING'
		`, lease.RuntimeRunID, lease.ProjectID, summary); updateErr != nil {
			return fmt.Errorf("mark Runtime Run re-plan budget exhausted: %w", updateErr)
		}
		if err := completeManualConsoleTurnInTx(ctx, tx, lease.RuntimeRunID, lease.ProjectID, "FAILED", summary); err != nil {
			return fmt.Errorf("finalize budget-exhausted Manual Console Control Turn: %w", err)
		}
		return appendRuntimeEvent(ctx, tx, lease.ProjectID, lease.EngagementID, lease.TaskID,
			"RUNTIME_REPLAN_BUDGET_EXHAUSTED", summary, map[string]any{
				"runtime_run_id": lease.RuntimeRunID, "actionable_coverage_count": actionableCoverage,
			})
	}

	reservationID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO runtime_budget_reservations (
			id, runtime_run_id, project_id, resource_type, reserved_amount,
			actual_amount, status, idempotency_key
		) VALUES ($1, $2, $3, 'REPLAN_COUNT', 1, 1, 'COMMITTED', $4)
	`, reservationID, lease.RuntimeRunID, lease.ProjectID,
		fmt.Sprintf("runtime-replan:%d", replanNumber))
	if err != nil {
		return fmt.Errorf("persist committed Coverage re-plan budget usage: %w", err)
	}

	var turnNumber int
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(turn_number), 0) + 1
		FROM runtime_turns WHERE runtime_run_id = $1 AND project_id = $2
	`, lease.RuntimeRunID, lease.ProjectID).Scan(&turnNumber); err != nil {
		return fmt.Errorf("allocate Coverage re-plan turn number: %w", err)
	}
	turnID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	inputSummary := fmt.Sprintf("Coverage 自动重规划：上一批 Task 已结束，仍有 %d 项处于可继续测试状态。第 %d 次 REPLAN。", actionableCoverage, replanNumber)
	if _, err := tx.Exec(ctx, `
		INSERT INTO runtime_turns (
			id, runtime_run_id, project_id, turn_number, turn_type,
			status, input_summary
		) VALUES ($1, $2, $3, $4, 'REPLAN', 'RECEIVED', $5)
	`, turnID, lease.RuntimeRunID, lease.ProjectID, turnNumber, inputSummary); err != nil {
		return fmt.Errorf("queue Coverage-driven REPLAN turn: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE runtime_runs
		SET status = 'QUEUED', completed_at = NULL, updated_at = NOW(),
		    last_error_code = NULL, last_error_summary = NULL
		WHERE id = $1 AND project_id = $2 AND status = 'RUNNING'
	`, lease.RuntimeRunID, lease.ProjectID); err != nil {
		return fmt.Errorf("requeue Runtime Run for Coverage-driven planning: %w", err)
	}
	if sourceControlTurnID != "" {
		command, err := tx.Exec(ctx, `
			UPDATE control_turns
			SET status = 'PLANNING', completed_at = NULL
			WHERE id = $1 AND project_id = $2
			  AND status IN ('PLANNING', 'DISPATCHING', 'RUNNING')
		`, sourceControlTurnID, lease.ProjectID)
		if err != nil {
			return fmt.Errorf("return Manual Console Control Turn to PLANNING: %w", err)
		}
		if command.RowsAffected() != 1 {
			return fmt.Errorf("Manual Console Control Turn cannot be returned to PLANNING")
		}
		if err := appendControlTurnEventInTx(ctx, tx, sourceControlTurnID, "REPLAN_QUEUED", map[string]any{
			"runtime_run_id": lease.RuntimeRunID, "runtime_turn_id": turnID,
			"replan_count": replanNumber, "actionable_coverage_count": actionableCoverage,
		}); err != nil {
			return err
		}
	}

	summary := fmt.Sprintf("上一批 %d 个 Task 已完成；发现 %d 项仍可继续测试的 Coverage，已消耗第 %d 次 REPLAN 预算并重新排队。BLOCKED 项不会在授权或证据条件未变化时自动重试。", completedCount, actionableCoverage, replanNumber)
	return appendRuntimeEvent(ctx, tx, lease.ProjectID, lease.EngagementID, lease.TaskID,
		"RUNTIME_REPLAN_QUEUED", summary, map[string]any{
			"runtime_run_id": lease.RuntimeRunID, "runtime_turn_id": turnID,
			"replan_count": replanNumber, "actionable_coverage_count": actionableCoverage,
			"blocked_coverage_count": blockedCoverage, "budget_reservation_id": reservationID,
		})
}
