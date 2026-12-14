package assessment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) (*PostgresRepository, error) {
	if pool == nil {
		return nil, errors.New("assessment PostgreSQL pool is required")
	}
	return &PostgresRepository{pool: pool}, nil
}

func (r *PostgresRepository) ListFindings(ctx context.Context, projectID, engagementID string, filter Filter) ([]Finding, error) {
	if projectID == "" || engagementID == "" {
		return nil, ErrInvalidQuery
	}
	rows, err := r.pool.Query(ctx, `
		SELECT
			f.id::text, f.engagement_id::text, f.title, f.description, f.domain,
			f.vulnerability_category, COALESCE(f.cwe_id, ''), f.severity,
			f.confidence, f.status, f.affected_assets, f.reasoning,
			f.impact, f.remediation, f.judge_model_id::text,
			COALESCE(f.judge_prompt_version, ''), f.reviewed_at,
			COALESCE((
				SELECT jsonb_agg(jsonb_build_object(
					'id', ev.id::text,
					'title', ev.title,
					'source_type', ev.source_type,
					'content_type', ev.content_type,
					'content_hash', ev.content_hash,
					'size_bytes', ev.size_bytes,
					'integrity_state', ev.integrity_state,
					'redaction_state', ev.redaction_state
				) ORDER BY ev.created_at, ev.id)
				FROM finding_evidence fe
				JOIN evidence ev ON ev.id = fe.evidence_id AND ev.project_id = fe.project_id
				WHERE fe.project_id = f.project_id AND fe.finding_id = f.id
			), '[]'::jsonb),
			f.created_at, f.updated_at
		FROM findings f
		WHERE f.project_id = $1 AND f.engagement_id = $2
		  AND ($3 = '' OR f.status = $3)
		  AND ($4 = '' OR f.domain = $4)
		ORDER BY
			CASE f.severity
				WHEN 'CRITICAL' THEN 0 WHEN 'HIGH' THEN 1
				WHEN 'MEDIUM' THEN 2 WHEN 'LOW' THEN 3 ELSE 4
			END,
			f.created_at DESC, f.id
		LIMIT $5
	`, projectID, engagementID, filter.Status, filter.Domain, filter.Limit)
	if err != nil {
		return nil, fmt.Errorf("query project Findings: %w", err)
	}
	defer rows.Close()
	items := make([]Finding, 0)
	for rows.Next() {
		item, err := scanFinding(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate project Findings: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) ListCoverage(ctx context.Context, projectID, engagementID string, filter Filter) ([]CoverageItem, error) {
	if projectID == "" || engagementID == "" {
		return nil, ErrInvalidQuery
	}
	rows, err := r.pool.Query(ctx, `
		SELECT
			id::text, engagement_id::text, asset_id::text, domain, category,
			test_dimension, test_case_key, description, priority, status,
			COALESCE(applicability_reason, ''), COALESCE(blocker_reason, ''),
			latest_task_id::text, latest_evidence_id::text,
			last_assessed_at, updated_at
		FROM coverage_items
		WHERE project_id = $1 AND engagement_id = $2
		  AND ($3 = '' OR status = $3)
		  AND ($4 = '' OR domain = $4)
		ORDER BY priority DESC, domain, category, test_case_key
		LIMIT $5
	`, projectID, engagementID, filter.Status, filter.Domain, filter.Limit)
	if err != nil {
		return nil, fmt.Errorf("query project Coverage matrix: %w", err)
	}
	defer rows.Close()
	items := make([]CoverageItem, 0)
	for rows.Next() {
		var item CoverageItem
		var assetID, latestTaskID, latestEvidenceID *string
		if err := rows.Scan(
			&item.ID, &item.EngagementID, &assetID, &item.Domain, &item.Category,
			&item.TestDimension, &item.TestCaseKey, &item.Description, &item.Priority, &item.Status,
			&item.ApplicabilityReason, &item.BlockerReason, &latestTaskID, &latestEvidenceID,
			&item.LastAssessedAt, &item.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan Coverage item: %w", err)
		}
		item.AssetID, item.LatestTaskID, item.LatestEvidenceID = assetID, latestTaskID, latestEvidenceID
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate project Coverage matrix: %w", err)
	}
	return items, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanFinding(row rowScanner) (Finding, error) {
	var item Finding
	var affectedAssets, evidenceJSON []byte
	var judgeModelID *string
	if err := row.Scan(
		&item.ID, &item.EngagementID, &item.Title, &item.Description, &item.Domain,
		&item.Category, &item.CWEID, &item.Severity, &item.Confidence, &item.Status,
		&affectedAssets, &item.Reasoning, &item.Impact, &item.Remediation,
		&judgeModelID, &item.JudgePromptVersion, &item.ReviewedAt,
		&evidenceJSON, &item.CreatedAt, &item.UpdatedAt,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Finding{}, err
		}
		return Finding{}, fmt.Errorf("scan Finding: %w", err)
	}
	if len(affectedAssets) > 0 {
		if err := json.Unmarshal(affectedAssets, &item.AffectedAssets); err != nil {
			return Finding{}, fmt.Errorf("decode Finding affected Assets: %w", err)
		}
	}
	if len(evidenceJSON) > 0 {
		if err := json.Unmarshal(evidenceJSON, &item.Evidence); err != nil {
			return Finding{}, fmt.Errorf("decode Finding Evidence links: %w", err)
		}
	}
	item.JudgeModelID = judgeModelID
	return item, nil
}
