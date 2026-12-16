DELETE FROM capability_tools mapping
USING capabilities capability, tools tool, tool_versions version
WHERE mapping.capability_id = capability.id
  AND mapping.tool_version_id = version.id
  AND version.tool_id = tool.id
  AND capability.capability_key = 'llm.safe_endpoint_probe'
  AND tool.tool_key = 'builtin.llm.safe_endpoint_probe';

UPDATE agent_profiles
SET requested_capabilities = COALESCE(requested_capabilities, '[]'::jsonb) - 'llm.safe_endpoint_probe',
    allowed_skills = COALESCE(allowed_skills, '[]'::jsonb) - 'llm-safe-endpoint-probe',
    updated_at = NOW()
WHERE name = 'LLM_SECURITY_SPECIALIST' AND project_id IS NULL;

DELETE FROM capabilities WHERE capability_key = 'llm.safe_endpoint_probe';
DELETE FROM tools WHERE tool_key = 'builtin.llm.safe_endpoint_probe';
