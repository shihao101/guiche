UPDATE agent_profiles
SET allowed_skills = (
    SELECT jsonb_agg(skill_name ORDER BY skill_name)
    FROM (
        SELECT DISTINCT value AS skill_name
        FROM jsonb_array_elements_text(
            COALESCE(allowed_skills, '[]'::jsonb) || '["web-tcp-service-fingerprint"]'::jsonb
        )
    ) AS skills
),
updated_at = NOW()
WHERE name = 'WEB_SECURITY_SPECIALIST';
