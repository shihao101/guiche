-- Zero means no configured Tool execution time or output ceiling. Positive
-- values remain operator-editable in Tool Versions.
ALTER TABLE tool_versions
    DROP CONSTRAINT IF EXISTS tool_versions_max_duration_seconds_check;
ALTER TABLE tool_versions
    ADD CONSTRAINT tool_versions_max_duration_seconds_check CHECK (max_duration_seconds >= 0);

UPDATE tool_versions version
SET max_duration_seconds = 0,
    max_output_bytes = 0,
    resource_profile = COALESCE(version.resource_profile, '{}'::jsonb) ||
        jsonb_build_object('cpu_millis', 0, 'memory_bytes', 0, 'concurrency', 0)
FROM tools tool
WHERE tool.id = version.tool_id
  AND tool.tool_key LIKE 'builtin.%';
