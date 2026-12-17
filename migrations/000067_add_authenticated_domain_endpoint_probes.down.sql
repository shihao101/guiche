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

DELETE FROM tool_versions
WHERE tool_id IN (
    SELECT id FROM tools
    WHERE tool_key IN (
        'builtin.mobile.backend_endpoint_probe',
        'builtin.mini_program.backend_endpoint_probe',
        'builtin.cloud.api_endpoint_probe'
    )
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

-- Unlimited duration remains the V1.0 default even when only the new domain
-- capabilities are rolled back. Do not recreate the former positive-duration
-- check or write an artificial timeout into Tool versions.

UPDATE agent_profiles
SET requested_capabilities = COALESCE((
    SELECT jsonb_agg(value ORDER BY value)
    FROM jsonb_array_elements_text(
        COALESCE(requested_capabilities, '[]'::jsonb)
    ) AS item(value)
    WHERE value <> CASE name
        WHEN 'MOBILE_APP_SECURITY_SPECIALIST' THEN 'mobile.backend_endpoint_probe'
        WHEN 'MINI_PROGRAM_SECURITY_SPECIALIST' THEN 'mini_program.backend_endpoint_probe'
        WHEN 'CLOUD_SECURITY_SPECIALIST' THEN 'cloud.api_endpoint_probe'
    END
), '[]'::jsonb),
updated_at = NOW()
WHERE project_id IS NULL
  AND name IN (
    'MOBILE_APP_SECURITY_SPECIALIST',
    'MINI_PROGRAM_SECURITY_SPECIALIST',
    'CLOUD_SECURITY_SPECIALIST'
  );
