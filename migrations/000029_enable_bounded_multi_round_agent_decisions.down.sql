-- Restore the original built-in Agent budget ceiling. This is intended
-- only for controlled development/test rollback before production release.
UPDATE agent_profiles
SET budget_defaults = budget_defaults || jsonb_build_object(
    'max_model_calls', 2,
    'max_tool_calls', CASE WHEN name = 'GENERAL_EVIDENCE_ANALYST' THEN 2 ELSE 4 END,
    'max_iterations', CASE WHEN name = 'GENERAL_EVIDENCE_ANALYST' THEN 2 ELSE 3 END,
    'max_duration_seconds', CASE WHEN name = 'GENERAL_EVIDENCE_ANALYST' THEN 120 ELSE 180 END,
    'max_output_bytes', CASE WHEN name = 'GENERAL_EVIDENCE_ANALYST' THEN 262144 ELSE 524288 END
),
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
    'GENERAL_EVIDENCE_ANALYST'
  );
