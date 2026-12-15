ALTER TABLE agent_runs
    ADD CONSTRAINT uq_agent_runs_runtime_scope UNIQUE (id, runtime_run_id, project_id);

ALTER TABLE agent_runs
    ADD COLUMN resumes_agent_run_id UUID,
    ADD CONSTRAINT fk_agent_runs_resume_scope
        FOREIGN KEY (resumes_agent_run_id, runtime_run_id, project_id)
        REFERENCES agent_runs(id, runtime_run_id, project_id)
        ON DELETE SET NULL (resumes_agent_run_id),
    ADD CONSTRAINT chk_agent_runs_not_self_resumed
        CHECK (resumes_agent_run_id IS NULL OR resumes_agent_run_id <> id);

CREATE UNIQUE INDEX idx_agent_runs_resumed_once
    ON agent_runs(resumes_agent_run_id)
    WHERE resumes_agent_run_id IS NOT NULL;

CREATE OR REPLACE FUNCTION prevent_agent_run_resume_reparent()
RETURNS TRIGGER AS $$
DECLARE
    previous_task_id UUID;
    previous_created_at TIMESTAMPTZ;
BEGIN
    IF TG_OP = 'UPDATE'
       AND OLD.resumes_agent_run_id IS NOT NULL
       AND NEW.resumes_agent_run_id IS DISTINCT FROM OLD.resumes_agent_run_id THEN
        RAISE EXCEPTION 'Agent Run resume lineage is immutable';
    END IF;
    IF NEW.resumes_agent_run_id IS NOT NULL THEN
        SELECT task_id, created_at INTO previous_task_id, previous_created_at
        FROM agent_runs
        WHERE id = NEW.resumes_agent_run_id
          AND runtime_run_id = NEW.runtime_run_id
          AND project_id = NEW.project_id;
        IF previous_task_id IS NULL OR previous_task_id <> NEW.task_id
           OR previous_created_at >= NEW.created_at THEN
            RAISE EXCEPTION 'Agent Run may only resume an earlier execution of the same Task';
        END IF;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_agent_runs_resume_immutable
    BEFORE INSERT OR UPDATE OF resumes_agent_run_id ON agent_runs
    FOR EACH ROW EXECUTE FUNCTION prevent_agent_run_resume_reparent();
ALTER TABLE tasks
    ADD CONSTRAINT uq_tasks_runtime_scope UNIQUE (id, runtime_run_id, project_id);

CREATE TABLE agent_delegations (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    runtime_run_id UUID NOT NULL,
    parent_agent_run_id UUID NOT NULL,
    child_agent_run_id UUID,
    parent_task_id UUID NOT NULL,
    child_task_id UUID,
    parent_delegation_id UUID,
    delegation_key CHAR(64) NOT NULL,
    child_role TEXT NOT NULL CHECK (length(child_role) BETWEEN 3 AND 80),
    depth INTEGER NOT NULL CHECK (depth >= 1 AND depth <= 8),
    status TEXT NOT NULL CHECK (status IN (
        'PROPOSED','ACCEPTED','REJECTED','QUEUED','RUNNING',
        'COMPLETED','FAILED','BLOCKED','CANCELLED'
    )),
    objective TEXT NOT NULL CHECK (length(objective) BETWEEN 8 AND 2000),
    required_capabilities JSONB NOT NULL DEFAULT '[]'::jsonb,
    target_refs JSONB NOT NULL DEFAULT '[]'::jsonb,
    dependency_task_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    context_references JSONB NOT NULL DEFAULT '[]'::jsonb,
    expected_output JSONB NOT NULL DEFAULT '{}'::jsonb,
    proposed_budget JSONB NOT NULL DEFAULT '{}'::jsonb,
    reserved_budget JSONB NOT NULL DEFAULT '{}'::jsonb,
    completion_criteria JSONB NOT NULL DEFAULT '[]'::jsonb,
    result_summary JSONB NOT NULL DEFAULT '{}'::jsonb,
    error_code TEXT,
    error_summary TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    accepted_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    FOREIGN KEY (runtime_run_id, project_id)
        REFERENCES runtime_runs(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (parent_agent_run_id, runtime_run_id, project_id)
        REFERENCES agent_runs(id, runtime_run_id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (child_agent_run_id, runtime_run_id, project_id)
        REFERENCES agent_runs(id, runtime_run_id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (parent_task_id, runtime_run_id, project_id)
        REFERENCES tasks(id, runtime_run_id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (child_task_id, runtime_run_id, project_id)
        REFERENCES tasks(id, runtime_run_id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (parent_delegation_id, runtime_run_id, project_id)
        REFERENCES agent_delegations(id, runtime_run_id, project_id),
    UNIQUE (id, runtime_run_id, project_id),
    UNIQUE (runtime_run_id, parent_agent_run_id, delegation_key),
    UNIQUE (child_agent_run_id),
    UNIQUE (child_task_id),
    CHECK (child_agent_run_id IS NULL OR child_agent_run_id <> parent_agent_run_id),
    CHECK (child_task_id IS NULL OR child_task_id <> parent_task_id),
    CHECK (jsonb_typeof(required_capabilities) = 'array'),
    CHECK (jsonb_typeof(target_refs) = 'array'),
    CHECK (jsonb_typeof(dependency_task_ids) = 'array'),
    CHECK (jsonb_typeof(context_references) = 'array'),
    CHECK (jsonb_typeof(completion_criteria) = 'array')
);

CREATE INDEX idx_agent_delegations_parent_status
    ON agent_delegations(parent_agent_run_id, status, created_at);
CREATE INDEX idx_agent_delegations_child
    ON agent_delegations(child_agent_run_id)
    WHERE child_agent_run_id IS NOT NULL;
CREATE INDEX idx_agent_delegations_run_depth
    ON agent_delegations(runtime_run_id, depth, status);

CREATE TABLE agent_messages (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    runtime_run_id UUID NOT NULL,
    sender_agent_run_id UUID NOT NULL,
    receiver_agent_run_id UUID NOT NULL,
    delegation_id UUID,
    message_type TEXT NOT NULL CHECK (message_type IN (
        'TASK_REQUEST','TASK_ACCEPTED','PROGRESS_UPDATE','RESULT_READY',
        'EVIDENCE_REFERENCE','BLOCKED_NOTICE','CLARIFICATION_REQUEST',
        'HANDOFF_REQUEST','HANDOFF_ACCEPTED','REVIEW_REQUEST','REVIEW_RESULT',
        'CANCEL_NOTICE','ERROR_NOTICE'
    )),
    correlation_id UUID NOT NULL,
    content_schema TEXT NOT NULL CHECK (length(content_schema) BETWEEN 1 AND 120),
    content JSONB NOT NULL,
    trust_classification JSONB NOT NULL DEFAULT '{}'::jsonb,
    idempotency_key TEXT NOT NULL CHECK (length(idempotency_key) BETWEEN 8 AND 160),
    status TEXT NOT NULL DEFAULT 'PENDING'
        CHECK (status IN ('PENDING','PROCESSING','ACKNOWLEDGED','FAILED','EXPIRED')),
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    max_attempts INTEGER NOT NULL DEFAULT 5 CHECK (max_attempts BETWEEN 1 AND 10),
    lease_owner TEXT,
    lease_until TIMESTAMPTZ,
    lease_generation BIGINT NOT NULL DEFAULT 0 CHECK (lease_generation >= 0),
    expires_at TIMESTAMPTZ NOT NULL DEFAULT (NOW() + INTERVAL '24 hours'),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    acknowledged_at TIMESTAMPTZ,
    last_error_code TEXT,
    last_error_summary TEXT,
    FOREIGN KEY (runtime_run_id, project_id)
        REFERENCES runtime_runs(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (sender_agent_run_id, runtime_run_id, project_id)
        REFERENCES agent_runs(id, runtime_run_id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (receiver_agent_run_id, runtime_run_id, project_id)
        REFERENCES agent_runs(id, runtime_run_id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (delegation_id, runtime_run_id, project_id)
        REFERENCES agent_delegations(id, runtime_run_id, project_id) ON DELETE CASCADE,
    UNIQUE (runtime_run_id, sender_agent_run_id, idempotency_key),
    CHECK (sender_agent_run_id <> receiver_agent_run_id),
    CHECK (pg_column_size(content) <= 65536),
    CHECK (pg_column_size(trust_classification) <= 16384)
);

CREATE INDEX idx_agent_messages_mailbox
    ON agent_messages(receiver_agent_run_id, status, created_at, id);
CREATE INDEX idx_agent_messages_correlation
    ON agent_messages(runtime_run_id, correlation_id, created_at);
CREATE INDEX idx_agent_messages_delegation
    ON agent_messages(delegation_id, created_at)
    WHERE delegation_id IS NOT NULL;

CREATE TABLE agent_checkpoints (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    runtime_run_id UUID NOT NULL,
    task_id UUID NOT NULL,
    agent_run_id UUID NOT NULL,
    checkpoint_number BIGINT NOT NULL CHECK (checkpoint_number > 0),
    checkpoint_type TEXT NOT NULL CHECK (checkpoint_type IN ('PERIODIC','PAUSE','WAITING_APPROVAL','PRE_TOOL','POST_TOOL','RECOVERY')),
    state_snapshot JSONB NOT NULL,
    state_hash CHAR(64) NOT NULL,
    current_turn INTEGER NOT NULL DEFAULT 0 CHECK (current_turn >= 0),
    current_step INTEGER NOT NULL DEFAULT 0 CHECK (current_step >= 0),
    last_event_sequence BIGINT NOT NULL DEFAULT 0 CHECK (last_event_sequence >= 0),
    pending_invocation_refs JSONB NOT NULL DEFAULT '[]'::jsonb,
    pending_message_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    budget_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
    context_reference JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (runtime_run_id, project_id)
        REFERENCES runtime_runs(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (task_id, runtime_run_id, project_id)
        REFERENCES tasks(id, runtime_run_id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (agent_run_id, runtime_run_id, project_id)
        REFERENCES agent_runs(id, runtime_run_id, project_id) ON DELETE CASCADE,
    UNIQUE (agent_run_id, checkpoint_number),
    UNIQUE (id, agent_run_id, project_id),
    CHECK (jsonb_typeof(pending_invocation_refs) = 'array'),
    CHECK (jsonb_typeof(pending_message_ids) = 'array')
);

CREATE INDEX idx_agent_checkpoints_latest
    ON agent_checkpoints(agent_run_id, checkpoint_number DESC);

CREATE OR REPLACE FUNCTION prevent_agent_checkpoint_update()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'agent checkpoints are immutable';
END;
$$;

CREATE TRIGGER trg_agent_checkpoints_immutable
BEFORE UPDATE ON agent_checkpoints
FOR EACH ROW EXECUTE FUNCTION prevent_agent_checkpoint_update();

CREATE OR REPLACE FUNCTION prevent_agent_message_content_change()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.project_id IS DISTINCT FROM OLD.project_id
       OR NEW.runtime_run_id IS DISTINCT FROM OLD.runtime_run_id
       OR NEW.sender_agent_run_id IS DISTINCT FROM OLD.sender_agent_run_id
       OR NEW.receiver_agent_run_id IS DISTINCT FROM OLD.receiver_agent_run_id
       OR NEW.delegation_id IS DISTINCT FROM OLD.delegation_id
       OR NEW.message_type IS DISTINCT FROM OLD.message_type
       OR NEW.correlation_id IS DISTINCT FROM OLD.correlation_id
       OR NEW.content_schema IS DISTINCT FROM OLD.content_schema
       OR NEW.content IS DISTINCT FROM OLD.content
       OR NEW.trust_classification IS DISTINCT FROM OLD.trust_classification
       OR NEW.idempotency_key IS DISTINCT FROM OLD.idempotency_key
    THEN
        RAISE EXCEPTION 'agent message content and routing are immutable';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_agent_messages_immutable_content
BEFORE UPDATE ON agent_messages
FOR EACH ROW EXECUTE FUNCTION prevent_agent_message_content_change();

CREATE OR REPLACE FUNCTION prevent_agent_delegation_reparent()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.runtime_run_id IS DISTINCT FROM OLD.runtime_run_id
       OR NEW.project_id IS DISTINCT FROM OLD.project_id
       OR NEW.parent_agent_run_id IS DISTINCT FROM OLD.parent_agent_run_id
       OR NEW.parent_task_id IS DISTINCT FROM OLD.parent_task_id
       OR NEW.parent_delegation_id IS DISTINCT FROM OLD.parent_delegation_id
       OR NEW.delegation_key IS DISTINCT FROM OLD.delegation_key
       OR NEW.depth IS DISTINCT FROM OLD.depth
       OR (OLD.child_task_id IS NOT NULL AND NEW.child_task_id IS DISTINCT FROM OLD.child_task_id)
       OR (OLD.child_agent_run_id IS NOT NULL AND NEW.child_agent_run_id IS DISTINCT FROM OLD.child_agent_run_id)
    THEN
        RAISE EXCEPTION 'agent delegation ancestry is immutable';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_agent_delegations_immutable_ancestry
BEFORE UPDATE ON agent_delegations
FOR EACH ROW EXECUTE FUNCTION prevent_agent_delegation_reparent();

CREATE INDEX IF NOT EXISTS idx_agent_runs_parent
    ON agent_runs(parent_agent_run_id);

