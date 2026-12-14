INSERT INTO tools (id, tool_key, name, description, category, enabled)
VALUES (
    gen_random_uuid(),
    'builtin.kali.nmap_tcp_fingerprint',
    'Kali TCP Service Fingerprint',
    'Single explicitly authorized host TCP service fingerprint using a fixed Nmap profile in an isolated, digest-pinned Kali container. No arbitrary shell, exploit scripts, UDP or credential attacks.',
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
SELECT
    gen_random_uuid(),
    tool.id,
    '1.0.0',
    'builtin://guiche-worker-kali-executor',
    'sha256:c63d9f4a94a270281234ef736c05fe6eb01190d91ecb452fd6c28823c8168142',
    '{"type":"object","additionalProperties":false}'::jsonb,
    '{"type":"object","required":["status","target","profile","exit_code"]}'::jsonb,
    'CONTROLLED_ACTIVE',
    'R1',
    30,
    262144,
    '{"cpu_millis":1000,"memory_bytes":1073741824,"pids_limit":256,"concurrency":1,"profile":"tcp-top-100-service-fingerprint"}'::jsonb,
    'ACTIVE'
FROM tools tool
WHERE tool.tool_key = 'builtin.kali.nmap_tcp_fingerprint'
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
    'web.tcp_service_fingerprint',
    'Web Target TCP Service Fingerprint',
    'Bounded active fingerprint of one exact IPv4 address or fully qualified domain explicitly present in the current task and active authorization scope. Uses a fixed top-100 TCP port Nmap profile; excludes UDP, exploit scripts, credential attacks and arbitrary commands.',
    '1.0.0',
    '{"type":"object","additionalProperties":false}'::jsonb,
    '{"type":"object","required":["status","target","profile","exit_code"]}'::jsonb,
    'CONTROLLED_ACTIVE',
    'R1',
    TRUE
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
JOIN tools tool ON tool.tool_key = 'builtin.kali.nmap_tcp_fingerprint'
JOIN tool_versions version ON version.tool_id = tool.id AND version.version = '1.0.0'
WHERE capability.capability_key = 'web.tcp_service_fingerprint'
ON CONFLICT DO NOTHING;

UPDATE agent_profiles
SET requested_capabilities = COALESCE(requested_capabilities, '[]'::jsonb) ||
    CASE
        WHEN COALESCE(requested_capabilities, '[]'::jsonb) ? 'web.tcp_service_fingerprint'
            THEN '[]'::jsonb
        ELSE '["web.tcp_service_fingerprint"]'::jsonb
    END,
    updated_at = NOW()
WHERE name = 'WEB_SECURITY_SPECIALIST';
