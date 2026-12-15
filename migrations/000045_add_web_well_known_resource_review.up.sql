INSERT INTO tools (id, tool_key, name, description, category, enabled)
VALUES (
    gen_random_uuid(),
    'builtin.web.well_known_resource_review',
    'Web Well-Known Resource Review',
    'One bounded HTTPS GET to a fixed security.txt, robots.txt or sitemap.xml path on one exact authorized host; no redirects, crawling or raw-content retention.',
    'WEB',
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
SELECT gen_random_uuid(), tool.id, '1.0.0', 'builtin://guiche-core',
       'sha256:8d8a8c2e5b1d607ca744d58fce2f6c4e6a9f3dd02b29f4cc35a8c6f7d8e9a0b1',
       '{"type":"object","additionalProperties":false,"required":["resource"],"properties":{"resource":{"type":"string","enum":["security.txt","robots.txt","sitemap.xml"]}}}'::jsonb,
       '{"type":"object","required":["status","target_ref","resource","request","response","resource_summary","limitations"]}'::jsonb,
       'READ_ONLY', 'R0', 10, 65536,
       '{"cpu_millis":500,"memory_bytes":67108864,"concurrency":1,"request_count":1,"redirects":0,"max_response_bytes":131072}'::jsonb,
       'ACTIVE'
FROM tools tool
WHERE tool.tool_key = 'builtin.web.well_known_resource_review'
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
    'web.well_known_resource_review',
    'Web Well-Known Resource Review',
    'One unauthenticated HTTPS GET to exactly one fixed security.txt, robots.txt or sitemap.xml path on one exact Task-authorized IP/DOMAIN/SUBDOMAIN; no redirect, crawl, query, credential or raw-content output.',
    '1.0.0',
    '{"type":"object","additionalProperties":false,"required":["resource"],"properties":{"resource":{"type":"string","enum":["security.txt","robots.txt","sitemap.xml"]}}}'::jsonb,
    '{"type":"object","required":["status","target_ref","resource","request","response","resource_summary","limitations"]}'::jsonb,
    'READ_ONLY', 'R0', TRUE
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
JOIN tools tool ON tool.tool_key = 'builtin.web.well_known_resource_review'
JOIN tool_versions version ON version.tool_id = tool.id AND version.version = '1.0.0'
WHERE capability.capability_key = 'web.well_known_resource_review'
ON CONFLICT DO NOTHING;

UPDATE agent_profiles
SET requested_capabilities = (
        SELECT jsonb_agg(capability ORDER BY capability)
        FROM (
            SELECT DISTINCT value AS capability
            FROM jsonb_array_elements_text(
                COALESCE(requested_capabilities, '[]'::jsonb) || '["web.well_known_resource_review"]'::jsonb
            )
        ) AS capabilities
    ),
    allowed_skills = (
        SELECT jsonb_agg(skill ORDER BY skill)
        FROM (
            SELECT DISTINCT value AS skill
            FROM jsonb_array_elements_text(
                COALESCE(allowed_skills, '[]'::jsonb) || '["web-well-known-resource-review"]'::jsonb
            )
        ) AS skills
    ),
    updated_at = NOW()
WHERE name = 'WEB_SECURITY_SPECIALIST' AND project_id IS NULL;
