ALTER TABLE findings
    ADD COLUMN fingerprint TEXT;

UPDATE findings AS finding
SET fingerprint = md5(
    jsonb_build_array(
        lower(btrim(finding.domain)),
        lower(btrim(finding.vulnerability_category)),
        lower(regexp_replace(btrim(finding.title), '\s+', ' ', 'g')),
        (
            SELECT COALESCE(jsonb_agg(asset ORDER BY asset COLLATE "C"), '[]'::jsonb)
            FROM (
                SELECT DISTINCT jsonb_array_elements_text(finding.affected_assets) AS asset
            ) AS assets
        )
    )::text
);

WITH ranked AS (
    SELECT
        finding.id,
        finding.project_id,
        finding.engagement_id,
        finding.status AS previous_status,
        first_value(finding.id) OVER (
            PARTITION BY finding.engagement_id, finding.fingerprint
            ORDER BY finding.created_at, finding.id
        ) AS canonical_id,
        row_number() OVER (
            PARTITION BY finding.engagement_id, finding.fingerprint
            ORDER BY finding.created_at, finding.id
        ) AS duplicate_rank
    FROM findings finding
    WHERE finding.engagement_id IS NOT NULL
      AND finding.status <> 'DUPLICATE'
),
merged_evidence AS (
    INSERT INTO finding_evidence (project_id, finding_id, evidence_id, relationship_type)
    SELECT ranked.project_id, ranked.canonical_id, link.evidence_id, link.relationship_type
    FROM ranked
    JOIN finding_evidence link ON link.finding_id = ranked.id
    WHERE ranked.duplicate_rank > 1
    ON CONFLICT (finding_id, evidence_id) DO NOTHING
    RETURNING finding_id
)
UPDATE findings duplicate
SET status = 'DUPLICATE',
    reasoning = jsonb_build_object(
        'original_reasoning', duplicate.reasoning,
        'deduplication', jsonb_build_object(
            'duplicate_of', ranked.canonical_id,
            'previous_status', ranked.previous_status,
            'method', 'engagement-domain-category-title-assets-v1'
        )
    )::text,
    updated_at = NOW()
FROM ranked
WHERE duplicate.id = ranked.id
  AND ranked.duplicate_rank > 1;

ALTER TABLE findings
    ALTER COLUMN fingerprint SET NOT NULL;

CREATE UNIQUE INDEX uq_findings_engagement_fingerprint
    ON findings(engagement_id, fingerprint)
    WHERE engagement_id IS NOT NULL AND status <> 'DUPLICATE';
