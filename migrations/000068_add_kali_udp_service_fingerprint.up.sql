-- A second source-controlled Nmap execution profile exposes UDP service
-- discovery as an AI-selected capability. The executor still constructs argv
-- from a fixed profile; no arbitrary executable, script or shell is accepted.
INSERT INTO tools (id, tool_key, name, description, category, enabled)
VALUES (
    gen_random_uuid(),
    'builtin.kali.nmap_udp_service_fingerprint',
    'Kali UDP Service Fingerprint',
    'Single explicitly authorized host UDP service fingerprint using a fixed Nmap profile in the shared digest-pinned Kali runtime. No arbitrary shell, exploit scripts or credential attacks.',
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
    '{"type":"object","additionalProperties":false,"required":["ports"],"properties":{"ports":{"type":"string"},"service_detection":{"type":"boolean"},"timing_template":{"type":"integer","minimum":0,"maximum":5},"max_retries":{"type":"integer","minimum":0},"host_timeout_seconds":{"type":"integer","minimum":0}}}'::jsonb,
    '{"type":"object","required":["status","capability","transport","target","resolved_ip","ports","exit_code"]}'::jsonb,
    'CONTROLLED_ACTIVE',
    'R2',
    0,
    0,
    '{}'::jsonb,
    'ACTIVE'
FROM tools tool
WHERE tool.tool_key = 'builtin.kali.nmap_udp_service_fingerprint'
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
    'web.udp_service_fingerprint',
    'Web Target UDP Service Fingerprint',
    'AI-selected UDP service fingerprint of one exact IPv4 address or fully qualified domain explicitly present in the current task and active authorization scope. Uses a fixed Nmap UDP connectless probe profile; no exploit scripts, credential attacks or arbitrary commands.',
    '1.0.0',
    '{"type":"object","additionalProperties":false,"required":["ports"],"properties":{"ports":{"type":"string"},"service_detection":{"type":"boolean"},"timing_template":{"type":"integer","minimum":0,"maximum":5},"max_retries":{"type":"integer","minimum":0},"host_timeout_seconds":{"type":"integer","minimum":0}}}'::jsonb,
    '{"type":"object","required":["status","capability","transport","target","resolved_ip","ports","exit_code"]}'::jsonb,
    'CONTROLLED_ACTIVE',
    'R2',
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
JOIN tools tool ON tool.tool_key = 'builtin.kali.nmap_udp_service_fingerprint'
JOIN tool_versions version ON version.tool_id = tool.id AND version.version = '1.0.0'
WHERE capability.capability_key = 'web.udp_service_fingerprint'
ON CONFLICT DO NOTHING;

UPDATE agent_profiles
SET requested_capabilities = COALESCE(requested_capabilities, '[]'::jsonb) ||
    CASE
        WHEN COALESCE(requested_capabilities, '[]'::jsonb) ? 'web.udp_service_fingerprint'
            THEN '[]'::jsonb
        ELSE '["web.udp_service_fingerprint"]'::jsonb
    END,
    updated_at = NOW()
WHERE name = 'WEB_SECURITY_SPECIALIST';
