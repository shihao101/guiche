-- Restore the built-in profile defaults established by migration 000029.
UPDATE agent_profiles
SET budget_defaults = (budget_defaults - ARRAY[
    'max_retries',
    'max_concurrency',
    'max_cpu_millis',
    'max_memory_bytes',
    'max_disk_bytes',
    'max_model_tokens_per_call',
    'max_plan_output_tokens',
    'max_analysis_output_tokens'
]) || jsonb_build_object(
    'max_model_calls', 8,
    'max_tool_calls', 12,
    'max_iterations', 4,
    'max_duration_seconds', 900,
    'max_output_bytes', 1048576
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
  )
  AND budget_defaults @> '{"max_model_calls":0,"max_tool_calls":0,"max_iterations":0,"max_duration_seconds":0,"max_output_bytes":0}'::jsonb;
