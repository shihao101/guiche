ALTER TABLE model_usage
    DROP CONSTRAINT IF EXISTS fk_model_usage_agent_run,
    DROP CONSTRAINT IF EXISTS fk_model_usage_runtime_task,
    DROP CONSTRAINT IF EXISTS fk_model_usage_runtime_turn,
    DROP CONSTRAINT IF EXISTS fk_model_usage_runtime_run,
    DROP COLUMN IF EXISTS agent_run_id,
    DROP COLUMN IF EXISTS task_id,
    DROP COLUMN IF EXISTS runtime_turn_id,
    DROP COLUMN IF EXISTS runtime_run_id;
