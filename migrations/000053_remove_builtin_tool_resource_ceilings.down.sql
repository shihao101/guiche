-- Restore seeded built-in Tool Version ceilings for rollback.
UPDATE tool_versions version
SET max_duration_seconds = CASE tool.tool_key
    WHEN 'builtin.web.well_known_resource_review' THEN 10
    WHEN 'builtin.api.safe_endpoint_probe' THEN 12
    WHEN 'builtin.api.openapi_document_review' THEN 12
    WHEN 'builtin.cloud.public_resource_probe' THEN 12
    WHEN 'builtin.web.safe_endpoint_probe' THEN 12
    ELSE 15
END,
max_output_bytes = CASE tool.tool_key
    WHEN 'builtin.web.well_known_resource_review' THEN 65536
    WHEN 'builtin.cloud.public_resource_probe' THEN 131072
    ELSE 262144
END,
resource_profile = COALESCE(version.resource_profile, '{}'::jsonb) ||
    CASE WHEN tool.tool_key IN (
        'builtin.web.passive_metadata','builtin.api.schema_review','builtin.cloud.configuration_review',
        'builtin.mobile.static_review','builtin.mini_program.static_review','builtin.llm.application_review',
        'builtin.evidence.analysis','builtin.coverage.review','builtin.report.draft'
    ) THEN jsonb_build_object('cpu_millis',1000,'memory_bytes',67108864,'concurrency',1)
    ELSE jsonb_build_object('cpu_millis',500,'memory_bytes',67108864,'concurrency',1)
    END
FROM tools tool
WHERE tool.id = version.tool_id
  AND tool.tool_key LIKE 'builtin.%'
  AND version.max_duration_seconds = 0
  AND version.max_output_bytes = 0;

ALTER TABLE tool_versions
    DROP CONSTRAINT IF EXISTS tool_versions_max_duration_seconds_check;
ALTER TABLE tool_versions
    ADD CONSTRAINT tool_versions_max_duration_seconds_check CHECK (max_duration_seconds > 0);
