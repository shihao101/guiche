DROP INDEX IF EXISTS uq_findings_engagement_fingerprint;

UPDATE findings
SET status = COALESCE(reasoning::jsonb #>> '{deduplication,previous_status}', 'CANDIDATE'),
    reasoning = CASE
        WHEN jsonb_typeof(reasoning::jsonb) = 'object'
             AND reasoning::jsonb ? 'original_reasoning'
            THEN reasoning::jsonb ->> 'original_reasoning'
        ELSE (reasoning::jsonb - 'deduplication')::text
    END,
    updated_at = NOW()
WHERE status = 'DUPLICATE'
  AND reasoning::jsonb ? 'deduplication'
  AND reasoning::jsonb #>> '{deduplication,method}' = 'engagement-domain-category-title-assets-v1';

ALTER TABLE findings
    DROP COLUMN fingerprint;
