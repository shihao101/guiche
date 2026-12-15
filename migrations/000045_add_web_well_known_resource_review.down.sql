UPDATE agent_profiles
SET requested_capabilities = COALESCE((
        SELECT jsonb_agg(value ORDER BY value)
        FROM jsonb_array_elements_text(COALESCE(requested_capabilities, '[]'::jsonb)) AS item(value)
        WHERE value <> 'web.well_known_resource_review'
    ), '[]'::jsonb),
    allowed_skills = COALESCE((
        SELECT jsonb_agg(value ORDER BY value)
        FROM jsonb_array_elements_text(COALESCE(allowed_skills, '[]'::jsonb)) AS item(value)
        WHERE value <> 'web-well-known-resource-review'
    ), '[]'::jsonb),
    updated_at = NOW()
WHERE name = 'WEB_SECURITY_SPECIALIST' AND project_id IS NULL;

DELETE FROM capability_tools
WHERE capability_id IN (SELECT id FROM capabilities WHERE capability_key = 'web.well_known_resource_review');

DELETE FROM tool_versions
WHERE tool_id IN (SELECT id FROM tools WHERE tool_key = 'builtin.web.well_known_resource_review');

DELETE FROM capabilities WHERE capability_key = 'web.well_known_resource_review';
DELETE FROM tools WHERE tool_key = 'builtin.web.well_known_resource_review';
