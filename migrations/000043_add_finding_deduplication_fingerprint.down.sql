DROP INDEX IF EXISTS uq_findings_engagement_fingerprint;

UPDATE findings
SET status = COALESCE(reasoning::jsonb #>> '{deduplication,previous_status}', 'CANDIDATE'),
    reasoning = reasoning::jsonb ->> 'original_reasoning',
    updated_at = NOW()
WHERE status = 'DUPLICATE'
  AND reasoning LIKE '%engagement-domain-category-title-assets-v1%'
  AND reasoning::jsonb #>> '{deduplication,method}' = 'engagement-domain-category-title-assets-v1';

ALTER TABLE findings
    DROP COLUMN fingerprint;
