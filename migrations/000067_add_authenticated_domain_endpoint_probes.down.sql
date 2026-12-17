-- Remove the capabilities and tool mappings introduced by migration 000067.
DELETE FROM capability_tools mapping
USING capabilities capability
WHERE mapping.capability_id = capability.id
  AND capability.capability_key IN (
    'mobile.backend_endpoint_probe',
    'mini_program.backend_endpoint_probe',
    'cloud.api_endpoint_probe'
  );

DELETE FROM capabilities
WHERE capability_key IN (
    'mobile.backend_endpoint_probe',
    'mini_program.backend_endpoint_probe',
    'cloud.api_endpoint_probe'
  );

DELETE FROM tools
WHERE tool_key IN (
    'builtin.mobile.backend_endpoint_probe',
    'builtin.mini_program.backend_endpoint_probe',
    'builtin.cloud.api_endpoint_probe'
  );

-- Restore the unconfigured API probe input contract.
UPDATE capabilities
SET input_schema = '{"type":"object","additionalProperties":false}'::jsonb,
    updated_at = NOW()
WHERE capability_key = 'api.safe_endpoint_probe';

UPDATE tool_versions version
SET input_schema = capability.input_schema
FROM capabilities capability
JOIN tools tool ON tool.tool_key = 'builtin.api.safe_endpoint_probe'
WHERE capability.capability_key = 'api.safe_endpoint_probe'
  AND version.tool_id = tool.id
  AND version.status = 'ACTIVE';

-- Preserve deployment-defined nonzero Tool ceilings on rollback; only restore
-- the original schema constraint. Zero values are converted to a positive
-- sentinel to keep legacy versions valid; isolated rollback should not be used
-- to reintroduce fixed ceilings into a running environment.
ALTER TABLE tool_versions
    DROP CONSTRAINT IF EXISTS tool_versions_max_duration_seconds_nonnegative;
ALTER TABLE tool_versions
    ADD CONSTRAINT tool_versions_max_duration_seconds_check
    CHECK (max_duration_seconds > 0);

UPDATE tool_versions
SET max_duration_seconds = 1
WHERE max_duration_seconds = 0;
