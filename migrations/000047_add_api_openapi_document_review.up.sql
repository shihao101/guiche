INSERT INTO tools (id, tool_key, name, description, category, enabled)
VALUES (gen_random_uuid(), 'builtin.api.openapi_document_review', 'API OpenAPI Document Review',
        'Fetch one exact authorized OpenAPI/Swagger document URL and summarize declared API routes and security requirements; never requests documented operations or external references.',
        'API', TRUE)
ON CONFLICT (tool_key) DO UPDATE
SET name=EXCLUDED.name, description=EXCLUDED.description, category=EXCLUDED.category,
    enabled=TRUE, updated_at=NOW();

INSERT INTO tool_versions (
    id, tool_id, version, image_reference, image_digest, input_schema, output_schema,
    effect_class, risk_class, max_duration_seconds, max_output_bytes, resource_profile, status
)
SELECT gen_random_uuid(), tool.id, '1.0.0', 'builtin://guiche-core',
       'sha256:8d8a8c2e5b1d607ca744d58fce2f6c4e6a9f3dd02b29f4cc35a8c6f7d8e9a0b1',
       '{"type":"object","additionalProperties":false}'::jsonb,
       '{"type":"object","required":["status","target_ref","request","response","document_status","limitations"]}'::jsonb,
       'CONTROLLED_ACTIVE', 'R1', 12, 262144,
       '{"cpu_millis":500,"memory_bytes":67108864,"concurrency":1,"request_count":1,"redirects":0,"max_response_bytes":1048576}'::jsonb,
       'ACTIVE'
FROM tools tool
WHERE tool.tool_key='builtin.api.openapi_document_review'
  AND NOT EXISTS (SELECT 1 FROM tool_versions v WHERE v.tool_id=tool.id AND v.version='1.0.0');

INSERT INTO capabilities (
    id, capability_key, name, description, version, input_schema, output_schema,
    effect_class, risk_class, enabled
)
VALUES (
    gen_random_uuid(), 'api.openapi_document_review', 'API OpenAPI Document Review',
    'One unauthenticated HTTPS GET to one exact API_ENDPOINT containing an OpenAPI 3.x or Swagger 2.0 document. Summarizes declared paths, methods and security schemes; never requests documented operations, follows redirects or resolves external references.',
    '1.0.0',
    '{"type":"object","additionalProperties":false}'::jsonb,
    '{"type":"object","required":["status","target_ref","request","response","document_status","limitations"]}'::jsonb,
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
JOIN tools tool ON tool.tool_key='builtin.api.openapi_document_review'
JOIN tool_versions version ON version.tool_id=tool.id AND version.version='1.0.0'
WHERE capability.capability_key='api.openapi_document_review'
ON CONFLICT DO NOTHING;

UPDATE agent_profiles
SET requested_capabilities=(
    SELECT jsonb_agg(value ORDER BY value)
    FROM (SELECT DISTINCT value FROM jsonb_array_elements_text(
        COALESCE(requested_capabilities,'[]'::jsonb) || '["api.openapi_document_review"]'::jsonb
    )) AS requested(value)
), updated_at=NOW()
WHERE name='API_SECURITY_SPECIALIST' AND project_id IS NULL;

UPDATE agent_profiles
SET allowed_skills=(
    SELECT jsonb_agg(value ORDER BY value)
    FROM (
        SELECT DISTINCT value
        FROM jsonb_array_elements_text(
            COALESCE(allowed_skills,'[]'::jsonb) || '["api-openapi-live-review"]'::jsonb
        )
    ) AS skills
), updated_at=NOW()
WHERE name='API_SECURITY_SPECIALIST' AND project_id IS NULL;
