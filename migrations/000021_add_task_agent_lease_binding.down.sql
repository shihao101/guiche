DROP INDEX IF EXISTS idx_task_leases_agent_run;
ALTER TABLE task_leases
    DROP CONSTRAINT IF EXISTS fk_task_leases_agent_run,
    DROP COLUMN IF EXISTS agent_run_id;
