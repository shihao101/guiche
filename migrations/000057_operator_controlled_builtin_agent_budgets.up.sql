-- Built-in Agent Profiles describe capabilities and role knowledge; they do
-- not impose hidden resource ceilings. Resource limits are operator-controlled
-- at Runtime/Task scope, where zero means unlimited.
UPDATE agent_profiles
SET budget_defaults = COALESCE(budget_defaults, '{}'::jsonb) || jsonb_build_object(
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
  AND is_dynamic = FALSE;
