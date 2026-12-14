UPDATE agent_profiles
SET allowed_skills = CASE name
    WHEN 'WEB_SECURITY_SPECIALIST'
        THEN '["web-passive-surface-review","evidence-analysis"]'::jsonb
    WHEN 'API_SECURITY_SPECIALIST'
        THEN '["api-schema-review","evidence-analysis"]'::jsonb
    WHEN 'CLOUD_SECURITY_SPECIALIST'
        THEN '["cloud-configuration-review","evidence-analysis"]'::jsonb
    WHEN 'MOBILE_APP_SECURITY_SPECIALIST'
        THEN '["mobile-app-static-review","evidence-analysis"]'::jsonb
    WHEN 'MINI_PROGRAM_SECURITY_SPECIALIST'
        THEN '["mini-program-static-review","evidence-analysis"]'::jsonb
    WHEN 'LLM_SECURITY_SPECIALIST'
        THEN '["llm-application-config-review","evidence-analysis"]'::jsonb
    WHEN 'GENERAL_EVIDENCE_ANALYST'
        THEN '["evidence-analysis"]'::jsonb
    ELSE allowed_skills
END,
updated_at = NOW()
WHERE name IN (
    'WEB_SECURITY_SPECIALIST',
    'API_SECURITY_SPECIALIST',
    'CLOUD_SECURITY_SPECIALIST',
    'MOBILE_APP_SECURITY_SPECIALIST',
    'MINI_PROGRAM_SECURITY_SPECIALIST',
    'LLM_SECURITY_SPECIALIST',
    'GENERAL_EVIDENCE_ANALYST'
);
