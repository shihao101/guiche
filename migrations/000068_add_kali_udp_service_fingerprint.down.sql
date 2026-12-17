DELETE FROM capability_tools mapping
USING capabilities capability
WHERE mapping.capability_id = capability.id
  AND capability.capability_key = 'web.udp_service_fingerprint';

DELETE FROM capabilities
WHERE capability_key = 'web.udp_service_fingerprint';

DELETE FROM tool_versions
WHERE tool_id = (
    SELECT id FROM tools WHERE tool_key = 'builtin.kali.nmap_udp_service_fingerprint'
);

DELETE FROM tools
WHERE tool_key = 'builtin.kali.nmap_udp_service_fingerprint';

UPDATE agent_profiles
SET requested_capabilities = COALESCE((
    SELECT jsonb_agg(value ORDER BY value)
    FROM jsonb_array_elements_text(COALESCE(requested_capabilities, '[]'::jsonb)) AS item(value)
    WHERE value <> 'web.udp_service_fingerprint'
), '[]'::jsonb),
updated_at = NOW()
WHERE name = 'WEB_SECURITY_SPECIALIST';
