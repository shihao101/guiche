UPDATE agent_profiles
SET allowed_skills = COALESCE((
    SELECT jsonb_agg(value ORDER BY value)
    FROM jsonb_array_elements_text(COALESCE(allowed_skills, '[]'::jsonb)) AS item(value)
    WHERE value <> 'llm-authenticated-interaction-probe'
), '[]'::jsonb),
updated_at = NOW()
WHERE project_id IS NULL AND name = 'LLM_SECURITY_SPECIALIST';
