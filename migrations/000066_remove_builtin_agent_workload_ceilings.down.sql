-- Restore the prior built-in profile defaults only when rolling back in
-- an isolated environment. These values are not used as V1.0 defaults.
UPDATE agent_profiles
SET budget_defaults = CASE name
    WHEN 'API_EVIDENCE_REVIEWER' THEN '{"max_model_calls":4,"max_tool_calls":2,"max_iterations":2,"max_duration_seconds":180,"max_output_bytes":262144}'::jsonb
    ELSE '{"max_model_calls":8,"max_tool_calls":12,"max_iterations":4,"max_duration_seconds":900,"max_output_bytes":1048576}'::jsonb
END,
updated_at = NOW()
WHERE project_id IS NULL
  AND is_dynamic = FALSE
  AND name IN (
    'WEB_SECURITY_SPECIALIST',
    'API_SECURITY_SPECIALIST',
    'CLOUD_SECURITY_SPECIALIST',
    'MOBILE_APP_SECURITY_SPECIALIST',
    'MINI_PROGRAM_SECURITY_SPECIALIST',
    'LLM_SECURITY_SPECIALIST',
    'GENERAL_EVIDENCE_ANALYST',
    'API_EVIDENCE_REVIEWER'
  );
