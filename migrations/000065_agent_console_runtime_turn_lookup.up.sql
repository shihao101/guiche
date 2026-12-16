-- Turn reads and active-Turn arbitration resolve the authoritative Runtime Run
-- by source_control_turn_id. Keep the partial index limited to Manual Console
-- runs so ordinary Runtime Runs do not add entries to this lookup structure.
CREATE INDEX IF NOT EXISTS idx_runtime_runs_source_control_turn
    ON runtime_runs(source_control_turn_id)
    WHERE source_control_turn_id IS NOT NULL;
