UPDATE task_budgets
SET max_duration_seconds = GREATEST(max_duration_seconds, 1),
    max_concurrency = GREATEST(max_concurrency, 1);

ALTER TABLE task_budgets
    DROP CONSTRAINT IF EXISTS task_budgets_max_duration_seconds_check,
    DROP CONSTRAINT IF EXISTS task_budgets_max_concurrency_check;
ALTER TABLE task_budgets
    ADD CONSTRAINT task_budgets_max_duration_seconds_check CHECK (max_duration_seconds > 0),
    ADD CONSTRAINT task_budgets_max_concurrency_check CHECK (max_concurrency > 0);

UPDATE runtime_budget_counters
SET max_amount = 9223372036854775807
WHERE max_amount = 0;
ALTER TABLE runtime_budget_counters
    DROP CONSTRAINT IF EXISTS runtime_budget_counters_check;
ALTER TABLE runtime_budget_counters
    ADD CONSTRAINT runtime_budget_counters_check
    CHECK (used_amount + reserved_amount <= max_amount);

UPDATE agent_profiles
SET budget_defaults = COALESCE(budget_defaults, '{}'::jsonb) || jsonb_build_object(
    'max_duration_seconds', 180,
    'max_iterations', 3,
    'max_tool_calls', 4,
    'max_model_calls', 2,
    'max_retries', 1,
    'max_concurrency', 1,
    'max_output_bytes', 524288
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
    'LLM_SECURITY_SPECIALIST'
  );
