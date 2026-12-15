DROP INDEX IF EXISTS tasks_retry_schedule_idx;

ALTER TABLE tasks
    DROP COLUMN IF EXISTS next_attempt_at;
