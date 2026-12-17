-- Restoring R2 would make the operation incompatible with the policy engine's
-- R2 requirements (state-changing action plus explicit rollback snapshot).
-- Keep the safe R1 classification on rollback.
UPDATE capabilities
SET risk_class = 'R1',
    updated_at = NOW()
WHERE capability_key = 'web.udp_service_fingerprint';

UPDATE tool_versions version
SET risk_class = 'R1'
FROM tools tool
WHERE tool.id = version.tool_id
  AND tool.tool_key = 'builtin.kali.nmap_udp_service_fingerprint'
  AND version.version = '1.0.0';
