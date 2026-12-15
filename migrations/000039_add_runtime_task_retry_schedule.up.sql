ALTER TABLE tasks
    ADD COLUMN next_attempt_at timestamptz NOT NULL DEFAULT NOW();

CREATE INDEX tasks_retry_schedule_idx
    ON tasks (status, next_attempt_at, priority DESC, created_at)
    WHERE runtime_run_id IS NOT NULL;
