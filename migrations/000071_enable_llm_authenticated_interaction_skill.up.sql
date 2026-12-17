UPDATE agent_profiles
SET allowed_skills = (
    SELECT jsonb_agg(skill ORDER BY skill)
    FROM (
        SELECT DISTINCT value AS skill
        FROM jsonb_array_elements_text(
            COALESCE(allowed_skills, '[]'::jsonb) ||
            '["llm-authenticated-interaction-probe"]'::jsonb
        )
    ) AS skills
),
updated_at = NOW()
WHERE project_id IS NULL AND name = 'LLM_SECURITY_SPECIALIST';
