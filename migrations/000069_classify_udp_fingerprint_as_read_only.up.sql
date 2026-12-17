-- UDP Nmap fingerprinting observes services without changing target state.
-- It is a controlled read-only assessment (R1), not a state-changing R2 action.
UPDATE tools tool
SET updated_at = NOW()
WHERE tool.tool_key = 'builtin.kali.nmap_udp_service_fingerprint';

UPDATE tool_versions version
SET risk_class = 'R1'
FROM tools tool
WHERE tool.id = version.tool_id
  AND tool.tool_key = 'builtin.kali.nmap_udp_service_fingerprint'
  AND version.version = '1.0.0';

UPDATE capabilities
SET risk_class = 'R1',
    description = 'AI-selected UDP service fingerprint of one exact authorized IPv4 address or fully qualified domain. Uses a fixed Nmap UDP service profile as a controlled read-only observation; no exploit scripts, credential attacks or arbitrary commands.',
    updated_at = NOW()
WHERE capability_key = 'web.udp_service_fingerprint';
