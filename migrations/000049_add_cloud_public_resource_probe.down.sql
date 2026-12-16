UPDATE agent_profiles
SET requested_capabilities=COALESCE((
    SELECT jsonb_agg(value ORDER BY value)
    FROM jsonb_array_elements_text(COALESCE(requested_capabilities,'[]'::jsonb)) AS item(value)
    WHERE value <> 'cloud.public_resource_probe'
),'[]'::jsonb),
allowed_skills=COALESCE((
    SELECT jsonb_agg(value ORDER BY value)
    FROM jsonb_array_elements_text(COALESCE(allowed_skills,'[]'::jsonb)) AS item(value)
    WHERE value <> 'cloud-public-resource-probe'
),'[]'::jsonb), updated_at=NOW()
WHERE name='CLOUD_SECURITY_SPECIALIST' AND project_id IS NULL;

DELETE FROM capability_tools
WHERE capability_id=(SELECT id FROM capabilities WHERE capability_key='cloud.public_resource_probe');
DELETE FROM capabilities WHERE capability_key='cloud.public_resource_probe';
DELETE FROM tool_versions
WHERE version='1.0.0' AND tool_id=(SELECT id FROM tools WHERE tool_key='builtin.cloud.public_resource_probe');
DELETE FROM tools WHERE tool_key='builtin.cloud.public_resource_probe';

UPDATE agent_profiles
SET description='Specialist Agent for static cloud IAM, network and resource configuration review.',
    updated_at=NOW()
WHERE name='CLOUD_SECURITY_SPECIALIST' AND project_id IS NULL;
