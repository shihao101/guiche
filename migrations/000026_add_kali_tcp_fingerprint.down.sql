UPDATE agent_profiles
SET requested_capabilities = COALESCE(requested_capabilities, '[]'::jsonb) - 'web.tcp_service_fingerprint',
    updated_at = NOW()
WHERE name = 'WEB_SECURITY_SPECIALIST';

DELETE FROM capability_tools
WHERE capability_id = (
    SELECT id FROM capabilities WHERE capability_key = 'web.tcp_service_fingerprint'
);

DELETE FROM capabilities
WHERE capability_key = 'web.tcp_service_fingerprint';

DELETE FROM tool_versions
WHERE tool_id = (
    SELECT id FROM tools WHERE tool_key = 'builtin.kali.nmap_tcp_fingerprint'
);

DELETE FROM tools
WHERE tool_key = 'builtin.kali.nmap_tcp_fingerprint';
