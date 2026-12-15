package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (r *PostgresRepository) populatePlanningHistory(ctx context.Context, planning *PlanningContext) error {
	if planning == nil || planning.Run.ID == "" || planning.Run.ProjectID == "" {
		return ErrPlanInvalid
	}
	var latestRevision int
	if err := r.pool.QueryRow(ctx, `
		SELECT COALESCE(MAX(revision_number), 0)
		FROM plan_revisions
		WHERE runtime_run_id = $1 AND project_id = $2
	`, planning.Run.ID, planning.Run.ProjectID).Scan(&latestRevision); err != nil {
		return fmt.Errorf("load previous plan revision number: %w", err)
	}
	planning.IsReplan = latestRevision > 0

	_ = r.pool.QueryRow(ctx, `
		SELECT COALESCE(used_amount, 0)
		FROM runtime_budget_counters
		WHERE runtime_run_id = $1 AND project_id = $2
		  AND resource_type = 'REPLAN_COUNT'
	`, planning.Run.ID, planning.Run.ProjectID).Scan(&planning.ReplanCount)

	planRows, err := r.pool.Query(ctx, `
		SELECT revision_number, COALESCE(plan->>'plan_title', ''),
		       COALESCE(plan->>'objective', ''),
		       COALESCE(plan->>'reasoning_summary', ''),
		       change_reason, created_at
		FROM plan_revisions
		WHERE runtime_run_id = $1 AND project_id = $2
		ORDER BY revision_number DESC
		LIMIT 4
	`, planning.Run.ID, planning.Run.ProjectID)
	if err != nil {
		return fmt.Errorf("load previous plan summaries: %w", err)
	}
	for planRows.Next() {
		var item PlanHistorySummary
		if err := planRows.Scan(&item.RevisionNumber, &item.PlanTitle, &item.Objective,
			&item.ReasoningSummary, &item.ChangeReason, &item.CreatedAt); err != nil {
			planRows.Close()
			return fmt.Errorf("scan previous plan summary: %w", err)
		}
		planning.PreviousPlans = append(planning.PreviousPlans, item)
	}
	if err := planRows.Err(); err != nil {
		planRows.Close()
		return fmt.Errorf("iterate previous plan summaries: %w", err)
	}
	planRows.Close()

	taskRows, err := r.pool.Query(ctx, `
		SELECT id::text, title, COALESCE(domain, ''), status,
		       LEFT(result_summary::text, 5000)
		FROM tasks
		WHERE runtime_run_id = $1 AND project_id = $2
		ORDER BY created_at DESC
		LIMIT 60
	`, planning.Run.ID, planning.Run.ProjectID)
	if err != nil {
		return fmt.Errorf("load prior Task execution summaries: %w", err)
	}
	for taskRows.Next() {
		var item TaskPlanningSummary
		var summary []byte
		if err := taskRows.Scan(&item.ID, &item.Title, &item.Domain, &item.Status, &summary); err != nil {
			taskRows.Close()
			return fmt.Errorf("scan prior Task execution summary: %w", err)
		}
		if len(summary) > 0 {
			if err := json.Unmarshal(summary, &item.ResultSummary); err != nil {
				item.ResultSummary = map[string]any{"summary": strings.TrimSpace(string(summary))}
			}
		}
		planning.PreviousTasks = append(planning.PreviousTasks, item)
	}
	if err := taskRows.Err(); err != nil {
		taskRows.Close()
		return fmt.Errorf("iterate prior Task execution summaries: %w", err)
	}
	taskRows.Close()

	coverageRows, err := r.pool.Query(ctx, `
		SELECT coverage.id::text, coverage.domain, coverage.test_dimension,
		       coverage.test_case_key, coverage.description, coverage.status,
		       COALESCE(coverage.blocker_reason, ''),
		       COALESCE(coverage.latest_task_id::text, '')
		FROM coverage_items coverage
		LEFT JOIN tasks latest_task
		  ON latest_task.id = coverage.latest_task_id
		 AND latest_task.project_id = coverage.project_id
		WHERE coverage.project_id = $1
		  AND coverage.engagement_id = $2
		  AND (coverage.latest_task_id IS NULL OR latest_task.runtime_run_id = $3)
		ORDER BY
		  CASE coverage.status
		    WHEN 'IN_PROGRESS' THEN 1
		    WHEN 'PLANNED' THEN 2
		    WHEN 'NOT_TESTED' THEN 3
		    WHEN 'NOT_ASSESSED' THEN 4
		    WHEN 'BLOCKED' THEN 5
		    ELSE 6
		  END,
		  coverage.domain, coverage.test_dimension
		LIMIT 120
	`, planning.Run.ProjectID, planning.Run.EngagementID, planning.Run.ID)
	if err != nil {
		return fmt.Errorf("load current Run Coverage matrix: %w", err)
	}
	for coverageRows.Next() {
		var item CoveragePlanningItem
		if err := coverageRows.Scan(&item.ID, &item.Domain, &item.TestDimension,
			&item.TestCaseKey, &item.Description, &item.Status,
			&item.BlockerReason, &item.LatestTaskID); err != nil {
			coverageRows.Close()
			return fmt.Errorf("scan Coverage planning item: %w", err)
		}
		planning.CoverageItems = append(planning.CoverageItems, item)
	}
	if err := coverageRows.Err(); err != nil {
		coverageRows.Close()
		return fmt.Errorf("iterate Coverage planning items: %w", err)
	}
	coverageRows.Close()

	evidenceRows, err := r.pool.Query(ctx, `
		SELECT evidence.id::text, COALESCE(evidence.task_id::text, ''),
		       evidence.source_type, evidence.title, LEFT(evidence.summary, 1200),
		       evidence.content_hash, evidence.integrity_state
		FROM evidence
		JOIN tasks task
		  ON task.id = evidence.task_id
		 AND task.project_id = evidence.project_id
		WHERE evidence.project_id = $1
		  AND evidence.engagement_id = $2
		  AND task.runtime_run_id = $3
		  AND evidence.integrity_state = 'VALID'
		  AND evidence.redaction_state IN ('NOT_REQUIRED', 'REDACTED')
		ORDER BY evidence.collected_at DESC
		LIMIT 50
	`, planning.Run.ProjectID, planning.Run.EngagementID, planning.Run.ID)
	if err != nil {
		return fmt.Errorf("load prior Evidence summaries: %w", err)
	}
	for evidenceRows.Next() {
		var item EvidencePlanningSummary
		if err := evidenceRows.Scan(&item.ID, &item.TaskID, &item.SourceType,
			&item.Title, &item.Summary, &item.ContentHash, &item.IntegrityState); err != nil {
			evidenceRows.Close()
			return fmt.Errorf("scan Evidence planning summary: %w", err)
		}
		planning.EvidenceSummaries = append(planning.EvidenceSummaries, item)
	}
	if err := evidenceRows.Err(); err != nil {
		evidenceRows.Close()
		return fmt.Errorf("iterate Evidence planning summaries: %w", err)
	}
	evidenceRows.Close()

	findingRows, err := r.pool.Query(ctx, `
		SELECT finding.id::text, finding.title, finding.domain, finding.severity,
		       finding.confidence, finding.status, LEFT(finding.reasoning, 1800),
		       COALESCE(jsonb_agg(DISTINCT finding_evidence.evidence_id::text)
		           FILTER (WHERE finding_evidence.evidence_id IS NOT NULL), '[]'::jsonb)
		FROM findings finding
		JOIN finding_evidence
		  ON finding_evidence.finding_id = finding.id
		 AND finding_evidence.project_id = finding.project_id
		JOIN evidence
		  ON evidence.id = finding_evidence.evidence_id
		 AND evidence.project_id = finding.project_id
		JOIN tasks task
		  ON task.id = evidence.task_id
		 AND task.project_id = evidence.project_id
		WHERE finding.project_id = $1
		  AND finding.engagement_id = $2
		  AND task.runtime_run_id = $3
		GROUP BY finding.id, finding.title, finding.domain, finding.severity,
		         finding.confidence, finding.status, finding.reasoning
		ORDER BY finding.created_at DESC
		LIMIT 40
	`, planning.Run.ProjectID, planning.Run.EngagementID, planning.Run.ID)
	if err != nil {
		return fmt.Errorf("load prior Evidence-backed Finding decisions: %w", err)
	}
	for findingRows.Next() {
		var item FindingPlanningSummary
		var evidenceIDs []byte
		if err := findingRows.Scan(&item.ID, &item.Title, &item.Domain, &item.Severity,
			&item.Confidence, &item.Status, &item.Reasoning, &evidenceIDs); err != nil {
			findingRows.Close()
			return fmt.Errorf("scan prior Finding decision: %w", err)
		}
		if err := json.Unmarshal(evidenceIDs, &item.EvidenceIDs); err != nil {
			findingRows.Close()
			return fmt.Errorf("decode Finding Evidence references: %w", err)
		}
		planning.FindingSummaries = append(planning.FindingSummaries, item)
	}
	if err := findingRows.Err(); err != nil {
		findingRows.Close()
		return fmt.Errorf("iterate prior Finding decisions: %w", err)
	}
	findingRows.Close()

	return nil
}

// isPlanningCoverageActionable keeps the in-memory summary and the PostgreSQL
// completion gate aligned. BLOCKED work is surfaced to the model/user but is
// not repeatedly retried without a changed authorization or new evidence.
func isPlanningCoverageActionable(status string) bool {
	return coverageStateIsActionable(status)
}

func noRowsError(err error) bool {
	return errors.Is(err, pgx.ErrNoRows)
}
