ALTER TABLE tool_versions
    DROP CONSTRAINT IF EXISTS tool_versions_max_duration_seconds_check;
ALTER TABLE tool_versions
    ADD CONSTRAINT tool_versions_max_duration_seconds_check
    CHECK (max_duration_seconds >= 0);

UPDATE tools
SET name = 'Kali TCP Service Assessment',
    description = 'AI-directed TCP port and service fingerprint assessment of one explicitly authorized host. The model selects TCP ports and optional service detection parameters; the isolated Executor constructs validated Nmap argv.',
    updated_at = NOW()
WHERE tool_key = 'builtin.kali.nmap_tcp_fingerprint';

UPDATE tool_versions version
SET input_schema = '{
  "type": "object",
  "additionalProperties": false,
  "required": ["ports"],
  "properties": {
    "ports": {
      "type": "string",
      "minLength": 1,
      "description": "AI-selected TCP ports: comma-separated ports/ranges such as 22,80,443 or 1-65535, or all."
    },
    "service_detection": {
      "type": "boolean",
      "description": "Whether service/version detection should be enabled."
    },
    "timing_template": {
      "type": "integer",
      "minimum": 0,
      "maximum": 5,
      "description": "Optional Nmap timing template selected for the authorized environment."
    },
    "max_retries": {
      "type": "integer",
      "minimum": 0,
      "description": "Optional Nmap retry count."
    },
    "host_timeout_seconds": {
      "type": "integer",
      "minimum": 0,
      "description": "Optional per-host timeout in seconds; zero means no additional per-host timeout."
    }
  }
}'::jsonb,
output_schema = '{
  "type": "object",
  "required": ["status", "target", "ports", "exit_code"]
}'::jsonb,
max_duration_seconds = 0,
max_output_bytes = 0,
resource_profile = '{"cpu_millis":0,"memory_bytes":0,"pids_limit":0,"concurrency":0}'::jsonb,
updated_at = NOW()
FROM tools tool
WHERE version.tool_id = tool.id
  AND tool.tool_key = 'builtin.kali.nmap_tcp_fingerprint';

UPDATE capabilities
SET name = 'AI-directed TCP Service Assessment',
    description = 'AI-directed TCP port and optional service/version assessment of one exact IPv4 address or domain explicitly present in the current Task and active authorization scope. The AI chooses the TCP port set and optional fingerprint parameters; arbitrary commands, UDP, NSE scripts, credential attacks and target expansion are not accepted.',
    input_schema = '{
      "type": "object",
      "additionalProperties": false,
      "required": ["ports"],
      "properties": {
        "ports": {"type":"string","minLength":1},
        "service_detection": {"type":"boolean"},
        "timing_template": {"type":"integer","minimum":0,"maximum":5},
        "max_retries": {"type":"integer","minimum":0},
        "host_timeout_seconds": {"type":"integer","minimum":0}
      }
    }'::jsonb,
    output_schema = '{
      "type": "object",
      "required": ["status", "target", "ports", "exit_code"]
    }'::jsonb,
    updated_at = NOW()
WHERE capability_key = 'web.tcp_service_fingerprint';
