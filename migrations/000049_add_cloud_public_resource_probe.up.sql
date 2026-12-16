INSERT INTO tools (id, tool_key, name, description, category, enabled)
VALUES (
    gen_random_uuid(), 'builtin.cloud.public_resource_probe', 'Cloud Public Resource Probe',
    'One unauthenticated HTTPS HEAD or one-byte ranged GET to one exact authorized cloud resource URL; no listing, redirects, credentials or mutations.',
    'CLOUD', TRUE
)
ON CONFLICT (tool_key) DO UPDATE
SET name=EXCLUDED.name, description=EXCLUDED.description, category=EXCLUDED.category,
    enabled=TRUE, updated_at=NOW();

INSERT INTO tool_versions (
    id, tool_id, version, image_reference, image_digest, input_schema, output_schema,
    effect_class, risk_class, max_duration_seconds, max_output_bytes, resource_profile, status
)
SELECT gen_random_uuid(), tool.id, '1.0.0', 'builtin://guiche-core',
       'sha256:8d8a8c2e5b1d607ca744d58fce2f6c4e6a9f3dd02b29f4cc35a8c6f7d8e9a0b1',
       '{"type":"object","additionalProperties":false,"properties":{"method":{"type":"string","enum":["HEAD","GET"],"default":"HEAD"}}}'::jsonb,
       '{"type":"object","required":["status","target_ref","provider_hint","access_observation","request","response","limitations"]}'::jsonb,
       'CONTROLLED_ACTIVE', 'R1', 12, 131072,
       '{"cpu_millis":500,"memory_bytes":67108864,"concurrency":1,"request_count":1,"redirects":0,"max_response_bytes":65536}'::jsonb,
       'ACTIVE'
FROM tools tool
WHERE tool.tool_key='builtin.cloud.public_resource_probe'
  AND NOT EXISTS (SELECT 1 FROM tool_versions version WHERE version.tool_id=tool.id AND version.version='1.0.0');

INSERT INTO capabilities (
    id, capability_key, name, description, version, input_schema, output_schema,
    effect_class, risk_class, enabled
)
VALUES (
    gen_random_uuid(), 'cloud.public_resource_probe', 'Cloud Public Resource Probe',
    'One unauthenticated HTTPS HEAD or one-byte ranged GET selected by the AI to one exact CLOUD_RESOURCE_ENDPOINT included in the immutable Task target set and active authorization scope. No credentials, redirects, listing, enumeration or mutations.',
    '1.0.0',
    '{"type":"object","additionalProperties":false,"properties":{"method":{"type":"string","enum":["HEAD","GET"],"default":"HEAD"}}}'::jsonb,
    '{"type":"object","required":["status","target_ref","provider_hint","access_observation","request","response","limitations"]}'::jsonb,
    'CONTROLLED_ACTIVE', 'R1', TRUE
)
ON CONFLICT (capability_key) DO UPDATE
SET name=EXCLUDED.name, description=EXCLUDED.description, version=EXCLUDED.version,
    input_schema=EXCLUDED.input_schema, output_schema=EXCLUDED.output_schema,
    effect_class=EXCLUDED.effect_class, risk_class=EXCLUDED.risk_class,
    enabled=TRUE, updated_at=NOW();

INSERT INTO capability_tools (capability_id, tool_version_id, mapping_type)
SELECT capability.id, version.id, 'IMPLEMENTATION'
FROM capabilities capability
JOIN tools tool ON tool.tool_key='builtin.cloud.public_resource_probe'
JOIN tool_versions version ON version.tool_id=tool.id AND version.version='1.0.0'
WHERE capability.capability_key='cloud.public_resource_probe'
ON CONFLICT DO NOTHING;

UPDATE agent_profiles
SET requested_capabilities=(
    SELECT jsonb_agg(value ORDER BY value)
    FROM (
        SELECT DISTINCT value
        FROM jsonb_array_elements_text(COALESCE(requested_capabilities,'[]'::jsonb) || '["cloud.public_resource_probe"]'::jsonb)
    ) AS capabilities(value)
), allowed_skills=(
    SELECT jsonb_agg(value ORDER BY value)
    FROM (
        SELECT DISTINCT value
        FROM jsonb_array_elements_text(COALESCE(allowed_skills,'[]'::jsonb) || '["cloud-public-resource-probe"]'::jsonb)
    ) AS skills(value)
), updated_at=NOW()
WHERE name='CLOUD_SECURITY_SPECIALIST' AND project_id IS NULL;

UPDATE agent_profiles
SET description='Specialist Agent for cloud configuration and IAM evidence review plus bounded live unauthenticated checks of exact authorized cloud resource endpoints.',
    updated_at=NOW()
WHERE name='CLOUD_SECURITY_SPECIALIST' AND project_id IS NULL;
