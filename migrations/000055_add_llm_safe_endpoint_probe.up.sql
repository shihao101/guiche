INSERT INTO tools (id, tool_key, name, description, category, enabled)
VALUES (
    gen_random_uuid(),
    'builtin.llm.safe_endpoint_probe',
    'LLM Safe Endpoint Probe',
    'One exact authorized HTTPS GET, HEAD or OPTIONS request to an LLM endpoint. No credentials, prompts, request body, redirects or model tool calls.',
    'LLM',
    TRUE
)
ON CONFLICT (tool_key) DO UPDATE
SET name = EXCLUDED.name,
    description = EXCLUDED.description,
    category = EXCLUDED.category,
    enabled = TRUE,
    updated_at = NOW();

INSERT INTO tool_versions (
    id, tool_id, version, image_reference, image_digest,
    input_schema, output_schema, effect_class, risk_class,
    max_duration_seconds, max_output_bytes, resource_profile, status
)
SELECT
    gen_random_uuid(), tool.id, '1.0.0', 'builtin://guiche-core',
    'sha256:8d8a8c2e5b1d607ca744d58fce2f6c4e6a9f3dd02b29f4cc35a8c6f7d8e9a0b1',
    '{"type":"object","additionalProperties":false,"properties":{"method":{"type":"string","enum":["GET","HEAD","OPTIONS"]}}}'::jsonb,
    '{"type":"object","required":["status","target_ref","request","response","limitations"]}'::jsonb,
    'CONTROLLED_ACTIVE', 'R1', 0, 0,
    '{"cpu_millis":0,"memory_bytes":0,"pids_limit":0,"concurrency":0}'::jsonb,
    'ACTIVE'
FROM tools tool
WHERE tool.tool_key = 'builtin.llm.safe_endpoint_probe'
  AND NOT EXISTS (
      SELECT 1 FROM tool_versions version
      WHERE version.tool_id = tool.id AND version.version = '1.0.0'
  );

INSERT INTO capabilities (
    id, capability_key, name, description, version,
    input_schema, output_schema, effect_class, risk_class, enabled
)
VALUES (
    gen_random_uuid(),
    'llm.safe_endpoint_probe',
    'LLM Safe Endpoint Probe',
    'One unauthenticated HTTPS GET, HEAD or OPTIONS request to one exact LLM_ENDPOINT included in the immutable Task target set and active authorization scope. No credentials, prompts, request body, redirects, model invocations or tool calls.',
    '1.0.0',
    '{"type":"object","additionalProperties":false,"properties":{"method":{"type":"string","enum":["GET","HEAD","OPTIONS"]}}}'::jsonb,
    '{"type":"object","required":["status","target_ref","request","response","limitations"]}'::jsonb,
    'CONTROLLED_ACTIVE', 'R1', TRUE
)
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

INSERT INTO capability_tools (capability_id, tool_version_id, mapping_type)
SELECT capability.id, version.id, 'IMPLEMENTATION'
FROM capabilities capability
JOIN tools tool ON tool.tool_key = 'builtin.llm.safe_endpoint_probe'
JOIN tool_versions version ON version.tool_id = tool.id AND version.version = '1.0.0'
WHERE capability.capability_key = 'llm.safe_endpoint_probe'
ON CONFLICT DO NOTHING;

UPDATE agent_profiles
SET requested_capabilities = COALESCE(requested_capabilities, '[]'::jsonb) ||
    CASE
        WHEN COALESCE(requested_capabilities, '[]'::jsonb) ? 'llm.safe_endpoint_probe'
            THEN '[]'::jsonb
        ELSE '["llm.safe_endpoint_probe"]'::jsonb
    END,
    allowed_skills = COALESCE(allowed_skills, '[]'::jsonb) ||
    CASE
        WHEN COALESCE(allowed_skills, '[]'::jsonb) ? 'llm-safe-endpoint-probe'
            THEN '[]'::jsonb
        ELSE '["llm-safe-endpoint-probe"]'::jsonb
    END,
    updated_at = NOW()
WHERE name = 'LLM_SECURITY_SPECIALIST' AND project_id IS NULL;
