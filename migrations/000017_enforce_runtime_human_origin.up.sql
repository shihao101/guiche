ALTER TABLE commands
    ADD COLUMN initiated_by_user_id UUID REFERENCES user_accounts(id);

ALTER TABLE runtime_runs
    ADD COLUMN source_command_id UUID,
    ADD COLUMN source_control_turn_id UUID,
    ADD COLUMN lease_generation BIGINT NOT NULL DEFAULT 0
        CHECK (lease_generation >= 0),
    ADD CONSTRAINT fk_runtime_run_source_command
        FOREIGN KEY (source_command_id, project_id)
        REFERENCES commands(id, project_id),
    ADD CONSTRAINT fk_runtime_run_source_control_turn
        FOREIGN KEY (source_control_turn_id, project_id)
        REFERENCES control_turns(id, project_id),
    ADD CONSTRAINT chk_runtime_run_human_origin
        CHECK (
            (source_type = 'USER_COMMAND' AND source_command_id IS NOT NULL AND source_control_turn_id IS NULL)
            OR
            (source_type = 'MANUAL_CONSOLE' AND source_control_turn_id IS NOT NULL AND source_command_id IS NULL)
        );

CREATE FUNCTION enforce_runtime_run_human_origin()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
    command_owner UUID;
    command_mode_value TEXT;
    control_owner UUID;
    control_status TEXT;
BEGIN
    IF NEW.source_type = 'USER_COMMAND' THEN
        SELECT initiated_by_user_id, command_mode
          INTO command_owner, command_mode_value
          FROM commands
         WHERE id = NEW.source_command_id
           AND project_id = NEW.project_id
         FOR KEY SHARE;

        IF NOT FOUND OR command_owner IS DISTINCT FROM NEW.owner_user_id
           OR command_mode_value <> 'QUEUED' THEN
            RAISE EXCEPTION 'runtime run must originate from a queued command created by its owner'
                USING ERRCODE = 'check_violation';
        END IF;
    ELSIF NEW.source_type = 'MANUAL_CONSOLE' THEN
        SELECT initiating_user_id, status
          INTO control_owner, control_status
          FROM control_turns
         WHERE id = NEW.source_control_turn_id
           AND project_id = NEW.project_id
         FOR KEY SHARE;

        IF NOT FOUND OR control_owner IS DISTINCT FROM NEW.owner_user_id
           OR control_status NOT IN (
                'RECEIVED', 'UNDERSTANDING', 'PLANNING', 'WAITING_FOR_APPROVAL',
                'DISPATCHING', 'RUNNING', 'PAUSED', 'WAITING_FOR_USER'
           ) THEN
            RAISE EXCEPTION 'runtime run must originate from an active HUMAN_MESSAGE control turn owned by its user'
                USING ERRCODE = 'check_violation';
        END IF;
    ELSE
        RAISE EXCEPTION 'unsupported runtime run source type'
            USING ERRCODE = 'check_violation';
    END IF;

    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_runtime_run_human_origin
BEFORE INSERT ON runtime_runs
FOR EACH ROW
EXECUTE FUNCTION enforce_runtime_run_human_origin();

CREATE TABLE runtime_run_leases (
    runtime_run_id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    worker_id TEXT NOT NULL,
    lease_token_hash BYTEA NOT NULL,
    lease_generation BIGINT NOT NULL CHECK (lease_generation > 0),
    leased_until TIMESTAMPTZ NOT NULL,
    heartbeat_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (runtime_run_id, project_id)
        REFERENCES runtime_runs(id, project_id) ON DELETE CASCADE
);

CREATE INDEX idx_runtime_run_leases_expiry
    ON runtime_run_leases(leased_until);

CREATE INDEX idx_runtime_runs_claim
    ON runtime_runs(status, created_at)
    WHERE status IN ('QUEUED', 'PLANNING', 'RUNNING');
