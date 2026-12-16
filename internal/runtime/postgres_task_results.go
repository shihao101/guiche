package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shihao101/guiche/internal/identity"
)

func persistTaskAgentResults(
	ctx context.Context,
	tx pgx.Tx,
	lease TaskLease,
	output TaskExecutionOutput,
) (int, int, error) {
	validEvidence := make(map[string]struct{}, len(output.EvidenceIDs))
	for _, evidenceID := range output.EvidenceIDs {
		evidenceID = strings.TrimSpace(evidenceID)
		if evidenceID == "" {
			return 0, 0, errors.New("Agent output contains an empty Evidence ID")
		}
		if _, exists := validEvidence[evidenceID]; exists {
			continue
		}
		var valid bool
		err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM evidence
				WHERE id = $1 AND project_id = $2 AND engagement_id = $3
				  AND integrity_state = 'VALID'
				  AND redaction_state IN ('NOT_REQUIRED', 'REDACTED')
			)
		`, evidenceID, lease.ProjectID, lease.EngagementID).Scan(&valid)
		if err != nil {
			return 0, 0, fmt.Errorf("validate Agent Evidence %s: %w", evidenceID, err)
		}
		if !valid {
			return 0, 0, fmt.Errorf("Agent referenced Evidence %s that is missing, invalid, redaction-pending, or outside this Engagement", evidenceID)
		}
		validEvidence[evidenceID] = struct{}{}
	}

	var targetRefs []string
	var taskDomain, parentTaskID string
	if err := tx.QueryRow(ctx, `
		SELECT target_refs, domain, COALESCE(parent_task_id::text, '') FROM tasks
		WHERE id = $1 AND project_id = $2 AND runtime_run_id = $3
		FOR UPDATE
	`, lease.TaskID, lease.ProjectID, lease.RuntimeRunID).Scan(&targetRefs, &taskDomain, &parentTaskID); err != nil {
		return 0, 0, fmt.Errorf("load exact Task target references: %w", err)
	}
	affectedAssets, err := json.Marshal(targetRefs)
	if err != nil {
		return 0, 0, fmt.Errorf("encode affected Asset references: %w", err)
	}

	findingCount := 0
	for _, candidate := range output.Candidates {
		candidate.Title = strings.TrimSpace(candidate.Title)
		candidate.Domain = strings.ToUpper(strings.TrimSpace(candidate.Domain))
		candidate.Category = strings.TrimSpace(candidate.Category)
		candidate.Description = strings.TrimSpace(candidate.Description)
		candidate.Impact = strings.TrimSpace(candidate.Impact)
		candidate.Remediation = strings.TrimSpace(candidate.Remediation)
		if candidate.Title == "" || candidate.Category == "" || candidate.Description == "" ||
			candidate.Impact == "" || candidate.Domain != taskDomain ||
			(candidate.Severity != "CRITICAL" && candidate.Severity != "HIGH" &&
				candidate.Severity != "MEDIUM" && candidate.Severity != "LOW" && candidate.Severity != "INFO") ||
			(candidate.Confidence != "HIGH" && candidate.Confidence != "MEDIUM" && candidate.Confidence != "LOW") {
			return findingCount, 0, errors.New("candidate finding failed deterministic persistence validation")
		}
		if len(candidate.EvidenceIDs) == 0 {
			return findingCount, 0, errors.New("candidate finding must cite at least one Evidence record")
		}
		candidate.EvidenceIDs, err = normalizeEvidenceReferences(candidate.EvidenceIDs)
		if err != nil {
			return findingCount, 0, fmt.Errorf("candidate finding Evidence references: %w", err)
		}
		for _, id := range candidate.EvidenceIDs {
			if _, exists := validEvidence[id]; !exists {
				return findingCount, 0, fmt.Errorf("candidate finding references Evidence %s outside the validated Task context", id)
			}
		}
		findingID, err := identity.NewUUID()
		if err != nil {
			return findingCount, 0, err
		}
		findingStatus := "CANDIDATE"
		judgeModelID := ""
		judgePromptVersion := ""
		var reviewedAt any
		decisionState := "CANDIDATE_REQUIRES_INDEPENDENT_LLM_JUDGMENT"
		judgeMetadata := map[string]any(nil)
		if candidate.JudgeResult != nil {
			judgment := candidate.JudgeResult
			if judgment.Decision != "CONFIRMED" && judgment.Decision != "REJECTED" && judgment.Decision != "NEEDS_REVIEW" {
				return findingCount, 0, errors.New("Finding Judge decision is invalid")
			}
			if strings.TrimSpace(judgment.Reasoning) == "" ||
				!validFindingSeverity(judgment.Severity) || !validFindingConfidence(judgment.Confidence) ||
				strings.TrimSpace(judgment.ModelID) == "" || judgment.PromptVersion != findingJudgePromptVersion {
				return findingCount, 0, errors.New("Finding Judge metadata is incomplete or invalid")
			}
			candidateEvidence := make(map[string]struct{}, len(candidate.EvidenceIDs))
			for _, id := range candidate.EvidenceIDs {
				candidateEvidence[strings.TrimSpace(id)] = struct{}{}
			}
			if len(judgment.EvidenceIDs) == 0 {
				return findingCount, 0, errors.New("Finding Judge must cite supporting or contradictory Evidence")
			}
			judgment.EvidenceIDs, err = normalizeEvidenceReferences(judgment.EvidenceIDs)
			if err != nil {
				return findingCount, 0, fmt.Errorf("Finding Judge Evidence references: %w", err)
			}
			seenJudgmentEvidence := make(map[string]struct{}, len(judgment.EvidenceIDs))
			for _, id := range judgment.EvidenceIDs {
				if _, duplicate := seenJudgmentEvidence[id]; duplicate {
					return findingCount, 0, fmt.Errorf("Finding Judge duplicated Evidence %s", id)
				}
				seenJudgmentEvidence[id] = struct{}{}
				if _, ok := validEvidence[id]; !ok {
					return findingCount, 0, fmt.Errorf("Finding Judge referenced unvalidated Evidence %s", id)
				}
				if _, ok := candidateEvidence[id]; !ok {
					return findingCount, 0, fmt.Errorf("Finding Judge referenced Evidence %s not linked to its candidate", id)
				}
			}
			switch judgment.Decision {
			case "CONFIRMED":
				findingStatus = "CONFIRMED"
			case "REJECTED":
				findingStatus = "REJECTED"
			case "NEEDS_REVIEW":
				findingStatus = "UNDER_REVIEW"
			}
			candidate.Severity = judgment.Severity
			candidate.Confidence = judgment.Confidence
			judgeModelID = judgment.ModelID
			judgePromptVersion = judgment.PromptVersion
			reviewedAt = time.Now().UTC()
			decisionState = "INDEPENDENT_LLM_JUDGMENT"
			judgeMetadata = map[string]any{
				"decision": judgment.Decision,
				"reasoning": judgment.Reasoning,
				"severity": judgment.Severity,
				"confidence": judgment.Confidence,
				"evidence_ids": judgment.EvidenceIDs,
				"model_id": judgment.ModelID,
				"prompt_version": judgment.PromptVersion,
			}
		}
		reasoning, _ := json.Marshal(map[string]any{
			"agent_summary": output.Summary,
			"evidence_ids": candidate.EvidenceIDs,
			"decision_state": decisionState,
			"judge": judgeMetadata,
			"runtime_run_id": lease.RuntimeRunID,
			"task_id": lease.TaskID,
			"agent_run_id": lease.AgentRunID,
		})
		var persistedFindingID string
		err = tx.QueryRow(ctx, `
			INSERT INTO findings (
				id, project_id, engagement_id, fingerprint, title, description, domain,
				vulnerability_category, severity, confidence, status,
				affected_assets, reasoning, impact, remediation,
				judge_model_id, judge_prompt_version, reviewed_at
			) VALUES (
				$1, $2, $3,
				md5(jsonb_build_array(
					lower(btrim($6)), lower(btrim($7)),
					lower(regexp_replace(btrim($4), '\s+', ' ', 'g')),
					(SELECT COALESCE(jsonb_agg(asset ORDER BY asset COLLATE "C"), '[]'::jsonb)
					 FROM (SELECT DISTINCT jsonb_array_elements_text($11::jsonb) AS asset) AS assets)
				)::text),
				$4, $5, $6, $7, $8, $9, $10,
				$11, $12::text, $13, $14, NULLIF($15, '')::uuid,
				NULLIF($16, ''), $17
			)
			ON CONFLICT (engagement_id, fingerprint)
			WHERE engagement_id IS NOT NULL AND status <> 'DUPLICATE'
			DO UPDATE SET
				status = CASE
					WHEN findings.status IN ('DUPLICATE', 'ACCEPTED_RISK', 'CONFIRMED') THEN findings.status
					WHEN EXCLUDED.status = 'CANDIDATE' THEN findings.status
					ELSE EXCLUDED.status
				END,
				severity = CASE
					WHEN findings.status IN ('DUPLICATE', 'ACCEPTED_RISK', 'CONFIRMED') OR EXCLUDED.status = 'CANDIDATE' THEN findings.severity
					ELSE EXCLUDED.severity
				END,
				confidence = CASE
					WHEN findings.status IN ('DUPLICATE', 'ACCEPTED_RISK', 'CONFIRMED') OR EXCLUDED.status = 'CANDIDATE' THEN findings.confidence
					ELSE EXCLUDED.confidence
				END,
				reasoning = CASE
					WHEN findings.status IN ('DUPLICATE', 'ACCEPTED_RISK', 'CONFIRMED') OR EXCLUDED.status = 'CANDIDATE' THEN findings.reasoning
					ELSE EXCLUDED.reasoning
				END,
				judge_model_id = CASE
					WHEN findings.status IN ('DUPLICATE', 'ACCEPTED_RISK', 'CONFIRMED') OR EXCLUDED.status = 'CANDIDATE' THEN findings.judge_model_id
					ELSE EXCLUDED.judge_model_id
				END,
				judge_prompt_version = CASE
					WHEN findings.status IN ('DUPLICATE', 'ACCEPTED_RISK', 'CONFIRMED') OR EXCLUDED.status = 'CANDIDATE' THEN findings.judge_prompt_version
					ELSE EXCLUDED.judge_prompt_version
				END,
				reviewed_at = CASE
					WHEN findings.status IN ('DUPLICATE', 'ACCEPTED_RISK', 'CONFIRMED') OR EXCLUDED.status = 'CANDIDATE' THEN findings.reviewed_at
					ELSE EXCLUDED.reviewed_at
				END,
				updated_at = NOW()
			RETURNING id::text
		`, findingID, lease.ProjectID, lease.EngagementID,
			candidate.Title, candidate.Description, taskDomain, candidate.Category,
			candidate.Severity, candidate.Confidence, findingStatus, affectedAssets,
			string(reasoning), candidate.Impact, candidate.Remediation,
			judgeModelID, judgePromptVersion, reviewedAt).Scan(&persistedFindingID)
		if err != nil {
			return findingCount, 0, fmt.Errorf("persist or merge candidate Finding: %w", err)
		}
		for _, evidenceID := range candidate.EvidenceIDs {
			_, err := tx.Exec(ctx, `
				INSERT INTO finding_evidence (project_id, finding_id, evidence_id, relationship_type)
				VALUES ($1, $2, $3, 'SUPPORTS')
				ON CONFLICT (finding_id, evidence_id) DO NOTHING
			`, lease.ProjectID, persistedFindingID, evidenceID)
			if err != nil {
				return findingCount, 0, fmt.Errorf("link candidate Finding Evidence: %w", err)
			}
		}
		findingCount++
	}

	coverageCount := 0
	if parentTaskID != "" && len(output.Coverage) > 0 {
		return findingCount, coverageCount, errors.New("delegated child Task cannot persist Engagement Coverage updates; parent Task owns Coverage state")
	}
	for _, update := range output.Coverage {
		if !validCoverageResultStatus(update.Status) {
			return findingCount, coverageCount, errors.New("Agent output requested an invalid coverage state")
		}
		if !strings.HasPrefix(update.TestCaseKey, "COV:") || len(update.TestCaseKey) != 36 {
			return findingCount, coverageCount, errors.New("Agent coverage result does not contain a valid stable test-case identity")
		}
		evidenceID := strings.TrimSpace(update.EvidenceID)
		if update.Status == "TESTED_NO_ISSUE" || update.Status == "CANDIDATE_FOUND" {
			if evidenceID == "" {
				return findingCount, coverageCount, errors.New("tested coverage state requires an Evidence ID")
			}
			if _, exists := validEvidence[evidenceID]; !exists {
				return findingCount, coverageCount, fmt.Errorf("coverage update references unvalidated Evidence %s", evidenceID)
			}
		}
		var coverageID, previousStatus, latestTaskID string
		err := tx.QueryRow(ctx, `
			SELECT id::text, status, COALESCE(latest_task_id::text, '')
			FROM coverage_items
			WHERE project_id = $1 AND engagement_id = $2
			  AND test_case_key = $3
			FOR UPDATE
		`, lease.ProjectID, lease.EngagementID, update.TestCaseKey).Scan(&coverageID, &previousStatus, &latestTaskID)
		if errors.Is(err, pgx.ErrNoRows) {
			return findingCount, coverageCount, fmt.Errorf("coverage item %s does not exist for Engagement", update.TestCaseKey)
		}
		if err != nil {
			return findingCount, coverageCount, fmt.Errorf("load Engagement Coverage item: %w", err)
		}
		// The newest planned Task owns this stable Coverage identity. A slower
		// Task from a prior Run/revision may still finish, but must not overwrite
		// the result expected by the newer Task.
		if latestTaskID != lease.TaskID {
			continue
		}
		// Replaying an already persisted result is idempotent. Terminal Coverage
		// is retained within the same Run; a new Run resets it during planning.
		if coverageStateIsTerminal(previousStatus) {
			continue
		}
		if previousStatus != "IN_PROGRESS" && !coverageStateIsActionable(previousStatus) {
			return findingCount, coverageCount, fmt.Errorf("coverage item %s has unsupported prior state %s", update.TestCaseKey, previousStatus)
		}
		var assessmentAt any
		if update.Status == "TESTED_NO_ISSUE" || update.Status == "CANDIDATE_FOUND" || update.Status == "NOT_APPLICABLE" {
			assessmentAt = time.Now().UTC()
		}
		_, err = tx.Exec(ctx, `
			UPDATE coverage_items
			SET status = $2,
			    blocker_reason = CASE WHEN $2 IN ('BLOCKED', 'NOT_TESTED') THEN NULLIF($3, '') ELSE NULL END,
			    applicability_reason = CASE WHEN $2 = 'NOT_APPLICABLE' THEN NULLIF($3, '') ELSE applicability_reason END,
			    latest_evidence_id = NULLIF($4, '')::uuid,
			    last_assessed_at = $5,
			    updated_at = NOW()
			WHERE id = $1 AND project_id = $6
		`, coverageID, update.Status, strings.TrimSpace(update.Reason), evidenceID, assessmentAt, lease.ProjectID)
		if err != nil {
			return findingCount, coverageCount, fmt.Errorf("update Task coverage state: %w", err)
		}
		eventID, err := identity.NewUUID()
		if err != nil {
			return findingCount, coverageCount, err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO coverage_events (
				id, project_id, coverage_item_id, previous_status, new_status,
				changed_by, related_task_id, related_evidence_id, reason
			) VALUES ($1, $2, $3, $4, $5, 'AI_AGENT', $6, NULLIF($7, '')::uuid, $8)
		`, eventID, lease.ProjectID, coverageID, previousStatus, update.Status,
			lease.TaskID, evidenceID, strings.TrimSpace(update.Reason))
		if err != nil {
			return findingCount, coverageCount, fmt.Errorf("persist coverage history event: %w", err)
		}
		coverageCount++
	}

	if err := persistAgentExecutionSteps(ctx, tx, lease, output); err != nil {
		return findingCount, coverageCount, err
	}
	return findingCount, coverageCount, nil
}


func normalizeEvidenceReferences(references []string) ([]string, error) {
	normalized := make([]string, 0, len(references))
	seen := make(map[string]struct{}, len(references))
	for _, reference := range references {
		id := strings.TrimSpace(reference)
		if id == "" {
			return nil, errors.New("Evidence IDs must be non-empty")
		}
		if _, duplicate := seen[id]; duplicate {
			return nil, fmt.Errorf("duplicate Evidence ID %s", id)
		}
		seen[id] = struct{}{}
		normalized = append(normalized, id)
	}
	return normalized, nil
}

func validCoverageResultStatus(status string) bool {
	switch status {
	case "TESTED_NO_ISSUE", "CANDIDATE_FOUND", "BLOCKED", "NOT_TESTED", "NOT_APPLICABLE":
		return true
	default:
		return false
	}
}

func persistAgentExecutionSteps(ctx context.Context, tx pgx.Tx, lease TaskLease, output TaskExecutionOutput) error {
	var lockedAgentRun string
	if err := tx.QueryRow(ctx, `
		SELECT id::text FROM agent_runs
		WHERE id = $1 AND project_id = $2
		FOR UPDATE
	`, lease.AgentRunID, lease.ProjectID).Scan(&lockedAgentRun); err != nil {
		return fmt.Errorf("lock Agent Run for execution step sequence: %w", err)
	}
	var stepNumber int
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(step_number), 0)
		FROM agent_execution_steps
		WHERE agent_run_id = $1
	`, lease.AgentRunID).Scan(&stepNumber); err != nil {
		return fmt.Errorf("lock Agent execution step sequence: %w", err)
	}
	insertStep := func(stepType string, invocationID, toolRunID string, outputReference any) error {
		stepNumber++
		stepID, err := identity.NewUUID()
		if err != nil {
			return err
		}
		encoded, err := json.Marshal(outputReference)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO agent_execution_steps (
				id, agent_run_id, project_id, step_number, step_type, status,
				model_invocation_id, tool_run_id, output_reference, started_at, completed_at
			) VALUES (
				$1, $2, $3, $4, $5, 'COMPLETED',
				NULLIF($6, '')::uuid, NULLIF($7, '')::uuid, $8, NOW(), NOW()
			)
		`, stepID, lease.AgentRunID, lease.ProjectID, stepNumber, stepType,
			invocationID, toolRunID, encoded)
		if err != nil {
			return fmt.Errorf("persist Agent execution step %s: %w", stepType, err)
		}
		return nil
	}
	for _, invocationID := range output.ModelInvocationIDs {
		var exists bool
		err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM llm_invocations
				WHERE id = $1 AND project_id = $2 AND run_id = $3
				  AND task_id = $4 AND agent_execution_id = $5
			)
		`, invocationID, lease.ProjectID, lease.RuntimeRunID, lease.TaskID, lease.AgentRunID).Scan(&exists)
		if err != nil {
			return fmt.Errorf("validate Agent model invocation %s: %w", invocationID, err)
		}
		if !exists {
			return fmt.Errorf("model invocation %s does not belong to this Agent Run", invocationID)
		}
		if err := insertStep("MODEL_COMPLETED", invocationID, "", map[string]string{"invocation_id": invocationID}); err != nil {
			return err
		}
	}
	for _, toolRunID := range output.ToolRunIDs {
		var exists bool
		err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM tool_runs
				WHERE id = $1 AND project_id = $2 AND task_id = $3
				  AND agent_run_id = $4 AND status = 'COMPLETED'
			)
		`, toolRunID, lease.ProjectID, lease.TaskID, lease.AgentRunID).Scan(&exists)
		if err != nil {
			return fmt.Errorf("validate Agent Tool Run %s: %w", toolRunID, err)
		}
		if !exists {
			return fmt.Errorf("Tool Run %s does not belong to this Agent Run or is incomplete", toolRunID)
		}
		if err := insertStep("TOOL_COMPLETED", "", toolRunID, map[string]string{"tool_run_id": toolRunID}); err != nil {
			return err
		}
	}
	return nil
}
