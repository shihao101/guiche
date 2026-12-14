-- Development and isolated test databases only.
DROP TABLE IF EXISTS agent_execution_steps;
DROP TABLE IF EXISTS runtime_checkpoints;
DROP TABLE IF EXISTS runtime_budget_reservations;
DROP TABLE IF EXISTS runtime_budget_counters;
ALTER TABLE agent_runs
    DROP CONSTRAINT IF EXISTS fk_agent_runs_runtime_run,
    DROP COLUMN IF EXISTS lease_generation,
    DROP COLUMN IF EXISTS budget_snapshot,
    DROP COLUMN IF EXISTS capability_snapshot,
    DROP COLUMN IF EXISTS profile_snapshot,
    DROP COLUMN IF EXISTS definition_version,
    DROP COLUMN IF EXISTS runtime_run_id;
ALTER TABLE agent_runs
    DROP CONSTRAINT IF EXISTS chk_agent_runs_runtime_status;
ALTER TABLE agent_runs
    ADD CONSTRAINT agent_runs_status_check
        CHECK (status IN (
            'CREATED', 'INITIALIZING', 'RUNNING', 'WAITING_APPROVAL',
            'PAUSED', 'COMPLETED', 'FAILED', 'CANCELLED'
        ));
ALTER TABLE task_leases DROP COLUMN IF EXISTS lease_generation;
ALTER TABLE tasks
    DROP CONSTRAINT IF EXISTS chk_task_plan_revision_requires_runtime_run,
    DROP CONSTRAINT IF EXISTS fk_tasks_plan_revision,
    DROP CONSTRAINT IF EXISTS fk_tasks_runtime_run,
    DROP COLUMN IF EXISTS lease_generation,
    DROP COLUMN IF EXISTS attempt_count,
    DROP COLUMN IF EXISTS completion_criteria,
    DROP COLUMN IF EXISTS required_capabilities,
    DROP COLUMN IF EXISTS target_refs,
    DROP COLUMN IF EXISTS suggested_agent_role,
    DROP COLUMN IF EXISTS domain,
    DROP COLUMN IF EXISTS plan_revision_id,
    DROP COLUMN IF EXISTS runtime_run_id;
ALTER TABLE runtime_runs DROP CONSTRAINT IF EXISTS fk_runtime_runs_current_plan;
DROP TABLE IF EXISTS plan_revisions;
DROP TABLE IF EXISTS runtime_turns;
DROP TABLE IF EXISTS runtime_runs;
