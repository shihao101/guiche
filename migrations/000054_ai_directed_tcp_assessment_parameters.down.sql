UPDATE tools
SET name = 'Kali TCP Service Fingerprint',
    description = 'Single explicitly authorized host TCP service fingerprint using a fixed Nmap profile in an isolated, digest-pinned Kali container. No arbitrary shell, exploit scripts, UDP or credential attacks.',
    updated_at = NOW()
WHERE tool_key = 'builtin.kali.nmap_tcp_fingerprint';

UPDATE tool_versions version
SET input_schema = '{"type":"object","additionalProperties":false}'::jsonb,
    output_schema = '{"type":"object","required":["status","target","profile","exit_code"]}'::jsonb,
    max_duration_seconds = 30,
    max_output_bytes = 262144,
    resource_profile = '{"cpu_millis":1000,"memory_bytes":1073741824,"pids_limit":256,"concurrency":1,"profile":"tcp-top-100-service-fingerprint"}'::jsonb,
    updated_at = NOW()
FROM tools tool
WHERE version.tool_id = tool.id
  AND tool.tool_key = 'builtin.kali.nmap_tcp_fingerprint';

UPDATE capabilities
SET name = 'Web Target TCP Service Fingerprint',
    description = 'Bounded active fingerprint of one exact IPv4 address or fully qualified domain explicitly present in the current task and active authorization scope. Uses a fixed top-100 TCP port Nmap profile; excludes UDP, exploit scripts, credential attacks and arbitrary commands.',
    input_schema = '{"type":"object","additionalProperties":false}'::jsonb,
    output_schema = '{"type":"object","required":["status","target","profile","exit_code"]}'::jsonb,
    updated_at = NOW()
WHERE capability_key = 'web.tcp_service_fingerprint';

ALTER TABLE tool_versions
    DROP CONSTRAINT IF EXISTS tool_versions_max_duration_seconds_check;
ALTER TABLE tool_versions
    ADD CONSTRAINT tool_versions_max_duration_seconds_check
    CHECK (max_duration_seconds > 0);

