-- Built-in Agent profiles must not impose resource ceilings when the operator
-- has not configured any. Zero is the canonical unlimited value throughout the
-- Runtime; positive values remain available through protected configuration.
UPDATE agent_profiles
SET budget_defaults = budget_defaults || jsonb_build_object(
    'max_duration_seconds', 0,
    'max_iterations', 0,
    'max_tool_calls', 0,
    'max_model_calls', 0,
    'max_retries', 0,
    'max_concurrency', 0,
    'max_output_bytes', 0,
    'max_cpu_millis', 0,
    'max_memory_bytes', 0,
    'max_disk_bytes', 0,
    'max_model_tokens_per_call', 0,
    'max_plan_output_tokens', 0,
    'max_analysis_output_tokens', 0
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
  AND budget_defaults @> '{"max_model_calls":8,"max_tool_calls":12,"max_iterations":4,"max_duration_seconds":900,"max_output_bytes":1048576}'::jsonb;
