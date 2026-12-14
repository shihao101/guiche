DELETE FROM capability_tools
WHERE tool_version_id IN (
    SELECT version.id FROM tool_versions version
    JOIN tools tool ON tool.id = version.tool_id
    WHERE tool.tool_key LIKE 'builtin.%' AND version.version = '1.0.0'
);
DELETE FROM tool_versions
WHERE version = '1.0.0' AND tool_id IN (
    SELECT id FROM tools WHERE tool_key LIKE 'builtin.%'
);
DELETE FROM tools WHERE tool_key LIKE 'builtin.%';
