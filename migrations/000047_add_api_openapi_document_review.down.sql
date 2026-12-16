DELETE FROM capability_tools
WHERE capability_id=(SELECT id FROM capabilities WHERE capability_key='api.openapi_document_review')
  AND tool_version_id IN (
      SELECT version.id FROM tool_versions version
      JOIN tools tool ON tool.id=version.tool_id
      WHERE tool.tool_key='builtin.api.openapi_document_review' AND version.version='1.0.0'
  );
UPDATE agent_profiles
SET requested_capabilities=COALESCE((
    SELECT jsonb_agg(value ORDER BY value)
    FROM jsonb_array_elements_text(COALESCE(requested_capabilities,'[]'::jsonb)) AS item(value)
    WHERE value <> 'api.openapi_document_review'
),'[]'::jsonb), updated_at=NOW()
WHERE name='API_SECURITY_SPECIALIST' AND project_id IS NULL;
DELETE FROM capabilities WHERE capability_key='api.openapi_document_review';
DELETE FROM tool_versions
WHERE version='1.0.0' AND tool_id=(SELECT id FROM tools WHERE tool_key='builtin.api.openapi_document_review');
DELETE FROM tools WHERE tool_key='builtin.api.openapi_document_review';

UPDATE agent_profiles
SET allowed_skills=COALESCE((
    SELECT jsonb_agg(value ORDER BY value)
    FROM jsonb_array_elements_text(COALESCE(allowed_skills,'[]'::jsonb)) AS skills(value)
    WHERE value <> 'api-openapi-live-review'
),'[]'::jsonb), updated_at=NOW()
WHERE name='API_SECURITY_SPECIALIST' AND project_id IS NULL;
