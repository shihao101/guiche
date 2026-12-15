UPDATE agent_profiles
SET allowed_skills = COALESCE((
    SELECT jsonb_agg(value ORDER BY value)
    FROM jsonb_array_elements_text(COALESCE(allowed_skills, '[]'::jsonb)) AS skill(value)
    WHERE value <> 'web-tcp-service-fingerprint'
), '[]'::jsonb),
updated_at = NOW()
WHERE name = 'WEB_SECURITY_SPECIALIST';
