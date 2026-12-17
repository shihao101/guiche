-- Allow unlimited Tool execution unless an Operator explicitly configures
-- process-wide execution defaults. Zero is the canonical unlimited value.
ALTER TABLE tool_versions
    DROP CONSTRAINT IF EXISTS tool_versions_max_duration_seconds_check;

ALTER TABLE tool_versions
    ADD CONSTRAINT tool_versions_max_duration_seconds_nonnegative
    CHECK (max_duration_seconds >= 0);

UPDATE tool_versions
SET max_duration_seconds = 0,
    max_output_bytes = 0;

-- AI may choose among safe read-only methods and a previously configured,
-- project-scoped Test Identity. Credentials themselves never enter Tool input.
UPDATE capabilities capability
SET input_schema = '{
  "type":"object",
  "additionalProperties":false,
  "properties":{
    "method":{"type":"string","enum":["GET","HEAD","OPTIONS"]},
    "test_identity_id":{"type":"string","format":"uuid"}
  }
}'::jsonb,
updated_at = NOW()
WHERE capability.capability_key = 'api.safe_endpoint_probe';

UPDATE tool_versions version
SET input_schema = capability.input_schema
FROM capabilities capability
JOIN tools tool ON tool.tool_key = 'builtin.api.safe_endpoint_probe'
WHERE capability.capability_key = 'api.safe_endpoint_probe'
  AND version.tool_id = tool.id
  AND version.status = 'ACTIVE';

WITH builtin (
    tool_key, tool_name, description, category,
    capability_key, capability_name, capability_description
) AS (
    VALUES
    (
      'builtin.mobile.backend_endpoint_probe',
      'Mobile Backend Endpoint Probe',
      'One exact HTTPS GET, HEAD or OPTIONS request to a Task-authorized mobile application backend API endpoint. Optional project Test Identity is bound to its HTTPS Origin. No redirects, request body, discovery or state-changing method.',
      'MOBILE_APP',
      'mobile.backend_endpoint_probe',
      'Mobile Backend Endpoint Probe',
      'Runtime observation of one exact HTTPS API_ENDPOINT used by the authorized mobile application. Optional Basic/Bearer test identity is selected by reference and bound to the exact HTTPS Origin; no credentials are exposed to the Agent.'
    ),
    (
      'builtin.mini_program.backend_endpoint_probe',
      'Mini Program Backend Endpoint Probe',
      'One exact HTTPS GET, HEAD or OPTIONS request to a Task-authorized mini-program backend API endpoint. Optional project Test Identity is bound to its HTTPS Origin. No redirects, request body, discovery or state-changing method.',
      'MINI_PROGRAM',
      'mini_program.backend_endpoint_probe',
      'Mini Program Backend Endpoint Probe',
      'Runtime observation of one exact HTTPS API_ENDPOINT used by the authorized mini-program backend. Optional Basic/Bearer test identity is selected by reference and bound to the exact HTTPS Origin; no credentials are exposed to the Agent.'
    ),
    (
      'builtin.cloud.api_endpoint_probe',
      'Cloud API Endpoint Probe',
      'One exact HTTPS GET, HEAD or OPTIONS request to a Task-authorized cloud API endpoint using an optional project Test Identity bound to its HTTPS Origin. No redirects, request body, discovery or state-changing method.',
      'CLOUD',
      'cloud.api_endpoint_probe',
      'Cloud API Endpoint Probe',
      'Runtime observation of one exact authorized HTTPS API_ENDPOINT associated with the cloud environment. Optional Basic/Bearer identity is selected by reference and bound to the exact HTTPS Origin; this does not perform provider-specific request signing or prove control-plane permissions.'
    )
)
INSERT INTO tools (id, tool_key, name, description, category, enabled)
SELECT gen_random_uuid(), tool_key, tool_name, description, category, TRUE
FROM builtin
ON CONFLICT (tool_key) DO UPDATE
SET name = EXCLUDED.name,
    description = EXCLUDED.description,
    category = EXCLUDED.category,
    enabled = TRUE,
    updated_at = NOW();

WITH builtin (tool_key, capability_key, capability_name, capability_description) AS (
    VALUES
    ('builtin.mobile.backend_endpoint_probe','mobile.backend_endpoint_probe','Mobile Backend Endpoint Probe','Runtime observation of one exact HTTPS API_ENDPOINT used by the authorized mobile application. Optional Basic/Bearer test identity is selected by reference and bound to the exact HTTPS Origin; no credentials are exposed to the Agent.'),
    ('builtin.mini_program.backend_endpoint_probe','mini_program.backend_endpoint_probe','Mini Program Backend Endpoint Probe','Runtime observation of one exact HTTPS API_ENDPOINT used by the authorized mini-program backend. Optional Basic/Bearer test identity is selected by reference and bound to the exact HTTPS Origin; no credentials are exposed to the Agent.'),
    ('builtin.cloud.api_endpoint_probe','cloud.api_endpoint_probe','Cloud API Endpoint Probe','Runtime observation of one exact authorized HTTPS API_ENDPOINT associated with the cloud environment. Optional Basic/Bearer identity is selected by reference and bound to the exact HTTPS Origin; this does not perform provider-specific request signing or prove control-plane permissions.')
)
INSERT INTO capabilities (
    id, capability_key, name, description, version,
    input_schema, output_schema, effect_class, risk_class, enabled
)
SELECT gen_random_uuid(), capability_key, capability_name, capability_description, '1.0.0',
       '{
         "type":"object",
         "additionalProperties":false,
         "properties":{
           "method":{"type":"string","enum":["GET","HEAD","OPTIONS"]},
           "test_identity_id":{"type":"string","format":"uuid"}
         }
       }'::jsonb,
       '{
         "type":"object",
         "required":["status","target_ref","request","response","security_review","limitations"]
       }'::jsonb,
       'CONTROLLED_ACTIVE', 'R1', TRUE
FROM builtin
ON CONFLICT (capability_key) DO UPDATE
SET name = EXCLUDED.name,
    description = EXCLUDED.description,
    version = EXCLUDED.version,
    input_schema = EXCLUDED.input_schema,
    output_schema = EXCLUDED.output_schema,
    effect_class = EXCLUDED.effect_class,
    risk_class = EXCLUDED.risk_class,
    enabled = TRUE,
    updated_at = NOW();

WITH builtin (tool_key, capability_key) AS (
    VALUES
    ('builtin.mobile.backend_endpoint_probe','mobile.backend_endpoint_probe'),
    ('builtin.mini_program.backend_endpoint_probe','mini_program.backend_endpoint_probe'),
    ('builtin.cloud.api_endpoint_probe','cloud.api_endpoint_probe')
),
versions AS (
    INSERT INTO tool_versions (
        id, tool_id, version, image_reference, image_digest,
        input_schema, output_schema, effect_class, risk_class,
        max_duration_seconds, max_output_bytes, resource_profile, status
    )
    SELECT gen_random_uuid(), tool.id, '1.0.0', 'builtin://guiche-core',
           'sha256:8d8a8c2e5b1d607ca744d58fce2f6c4e6a9f3dd02b29f4cc35a8c6f7d8e9a0b1',
           capability.input_schema, capability.output_schema,
           'CONTROLLED_ACTIVE', 'R1', 0, 0, '{}'::jsonb, 'ACTIVE'
    FROM builtin
    JOIN tools tool ON tool.tool_key = builtin.tool_key
    JOIN capabilities capability ON capability.capability_key = builtin.capability_key
    ON CONFLICT (tool_id, version) DO UPDATE
    SET input_schema = EXCLUDED.input_schema,
        output_schema = EXCLUDED.output_schema,
        max_duration_seconds = 0,
        max_output_bytes = 0,
        resource_profile = '{}'::jsonb,
        status = 'ACTIVE'
    RETURNING id, tool_id
)
INSERT INTO capability_tools (capability_id, tool_version_id, mapping_type)
SELECT capability.id, version.id, 'IMPLEMENTATION'
FROM builtin
JOIN capabilities capability ON capability.capability_key = builtin.capability_key
JOIN tools tool ON tool.tool_key = builtin.tool_key
JOIN versions version ON version.tool_id = tool.id
ON CONFLICT DO NOTHING;

UPDATE agent_profiles
SET requested_capabilities = (
    SELECT jsonb_agg(capability ORDER BY capability)
    FROM (
        SELECT DISTINCT value AS capability
        FROM jsonb_array_elements_text(
            COALESCE(requested_capabilities, '[]'::jsonb) ||
            '["mobile.backend_endpoint_probe"]'::jsonb
        )
    ) capabilities
),
updated_at = NOW()
WHERE project_id IS NULL AND name = 'MOBILE_APP_SECURITY_SPECIALIST';

UPDATE agent_profiles
SET requested_capabilities = (
    SELECT jsonb_agg(capability ORDER BY capability)
    FROM (
        SELECT DISTINCT value AS capability
        FROM jsonb_array_elements_text(
            COALESCE(requested_capabilities, '[]'::jsonb) ||
            '["mini_program.backend_endpoint_probe"]'::jsonb
        )
    ) capabilities
),
updated_at = NOW()
WHERE project_id IS NULL AND name = 'MINI_PROGRAM_SECURITY_SPECIALIST';

UPDATE agent_profiles
SET requested_capabilities = (
    SELECT jsonb_agg(capability ORDER BY capability)
    FROM (
        SELECT DISTINCT value AS capability
        FROM jsonb_array_elements_text(
            COALESCE(requested_capabilities, '[]'::jsonb) ||
            '["cloud.api_endpoint_probe"]'::jsonb
        )
    ) capabilities
),
updated_at = NOW()
WHERE project_id IS NULL AND name = 'CLOUD_SECURITY_SPECIALIST';
