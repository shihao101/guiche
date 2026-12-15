UPDATE agent_profiles
SET requested_capabilities = COALESCE((
        SELECT jsonb_agg(value ORDER BY value)
        FROM jsonb_array_elements_text(COALESCE(requested_capabilities, '[]'::jsonb)) AS item(value)
        WHERE value <> 'api.safe_endpoint_probe'
    ), '[]'::jsonb),
    allowed_skills = COALESCE((
        SELECT jsonb_agg(value ORDER BY value)
        FROM jsonb_array_elements_text(COALESCE(allowed_skills, '[]'::jsonb)) AS item(value)
        WHERE value <> 'api-safe-endpoint-probe'
    ), '[]'::jsonb),
    updated_at = NOW()
WHERE name = 'API_SECURITY_SPECIALIST' AND project_id IS NULL;

DELETE FROM capability_tools
WHERE capability_id IN (SELECT id FROM capabilities WHERE capability_key = 'api.safe_endpoint_probe');

DELETE FROM tool_versions
WHERE tool_id IN (SELECT id FROM tools WHERE tool_key = 'builtin.api.safe_endpoint_probe');

DELETE FROM capabilities WHERE capability_key = 'api.safe_endpoint_probe';
DELETE FROM tools WHERE tool_key = 'builtin.api.safe_endpoint_probe';
