DROP TABLE IF EXISTS runtime_run_leases;
DROP TRIGGER IF EXISTS trg_runtime_run_human_origin ON runtime_runs;
DROP FUNCTION IF EXISTS enforce_runtime_run_human_origin();
ALTER TABLE runtime_runs
    DROP CONSTRAINT IF EXISTS chk_runtime_run_human_origin,
    DROP CONSTRAINT IF EXISTS fk_runtime_run_source_control_turn,
    DROP CONSTRAINT IF EXISTS fk_runtime_run_source_command,
    DROP COLUMN IF EXISTS lease_generation,
    DROP COLUMN IF EXISTS source_control_turn_id,
    DROP COLUMN IF EXISTS source_command_id;
ALTER TABLE commands DROP COLUMN IF EXISTS initiated_by_user_id;
