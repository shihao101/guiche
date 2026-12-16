-- Zero is the canonical unlimited value for configurable Agent and runtime
-- budgets. Keep database constraints aligned with that contract.
ALTER TABLE task_budgets
    DROP CONSTRAINT IF EXISTS task_budgets_max_duration_seconds_check,
    DROP CONSTRAINT IF EXISTS task_budgets_max_concurrency_check;
ALTER TABLE task_budgets
    ADD CONSTRAINT task_budgets_max_duration_seconds_check CHECK (max_duration_seconds >= 0),
    ADD CONSTRAINT task_budgets_max_concurrency_check CHECK (max_concurrency >= 0);

ALTER TABLE runtime_budget_counters
    DROP CONSTRAINT IF EXISTS runtime_budget_counters_check;
ALTER TABLE runtime_budget_counters
    ADD CONSTRAINT runtime_budget_counters_check
    CHECK (max_amount = 0 OR used_amount + reserved_amount <= max_amount);

-- All built-in specialist Profiles use operator-controlled budgets. Their
-- historical per-profile seed values must not act as hidden ceilings.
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
