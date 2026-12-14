CREATE TABLE policy_rules (
    id UUID PRIMARY KEY,
    rule_key TEXT NOT NULL,
    version TEXT NOT NULL,
    rule_type TEXT NOT NULL,
    description TEXT NOT NULL,
    condition_definition JSONB NOT NULL,
    decision TEXT NOT NULL
        CHECK (
            decision IN (
                'AUTO_ALLOWED',
                'APPROVAL_REQUIRED',
                'DENIED',
                'DENIED_UNSUPPORTED'
            )
        ),
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    effective_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (rule_key, version)
);

CREATE TABLE policy_decisions (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    engagement_id UUID,
    task_id UUID,
    agent_run_id UUID,
    capability_key TEXT NOT NULL,
    target_refs JSONB NOT NULL DEFAULT '[]'::jsonb,
    effect_class TEXT NOT NULL,
    risk_class TEXT NOT NULL,
    decision TEXT NOT NULL
        CHECK (
            decision IN (
                'AUTO_ALLOWED',
                'APPROVAL_REQUIRED',
                'DENIED',
                'DENIED_UNSUPPORTED'
            )
        ),
    reason_code TEXT NOT NULL,
    reason TEXT NOT NULL,
    rule_version TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (project_id)
        REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (engagement_id, project_id)
        REFERENCES engagements(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (task_id, project_id)
        REFERENCES tasks(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (agent_run_id, project_id)
        REFERENCES agent_runs(id, project_id) ON DELETE CASCADE,
    UNIQUE (id, project_id)
);

CREATE INDEX idx_policy_decisions_project
    ON policy_decisions(project_id, created_at DESC);

CREATE TABLE approval_requests (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    engagement_id UUID,
    task_id UUID,
    policy_decision_id UUID NOT NULL,
    requested_action JSONB NOT NULL,
    target_refs JSONB NOT NULL,
    action_fingerprint TEXT NOT NULL,
    effect_class TEXT NOT NULL,
    risk_class TEXT NOT NULL,
    impact_description TEXT NOT NULL,
    rollback_snapshot_ref TEXT,
    rollback_snapshot_verified BOOLEAN NOT NULL DEFAULT FALSE,
    status TEXT NOT NULL
        CHECK (
            status IN (
                'PENDING',
                'APPROVED',
                'REJECTED',
                'EXPIRED',
                'REVOKED',
                'CONSUMED'
            )
        ),
    requested_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    decided_at TIMESTAMPTZ,
    decision_reason TEXT,
    consumed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (project_id)
        REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (engagement_id, project_id)
        REFERENCES engagements(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (task_id, project_id)
        REFERENCES tasks(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (policy_decision_id, project_id)
        REFERENCES policy_decisions(id, project_id),
    UNIQUE (id, project_id),
    CHECK (expires_at > requested_at),
    CHECK (
        status NOT IN ('APPROVED', 'CONSUMED')
        OR decided_at IS NOT NULL
    ),
    CHECK (
        status <> 'CONSUMED'
        OR consumed_at IS NOT NULL
    )
);

CREATE INDEX idx_approvals_project_status
    ON approval_requests(project_id, status, expires_at);

CREATE TABLE tool_runs (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    engagement_id UUID NOT NULL,
    task_id UUID NOT NULL,
    agent_run_id UUID,
    tool_id UUID NOT NULL,
    tool_version_id UUID NOT NULL,
    capability_key TEXT NOT NULL,
    target_refs JSONB NOT NULL DEFAULT '[]'::jsonb,
    input_summary JSONB NOT NULL DEFAULT '{}'::jsonb,
    policy_decision_id UUID NOT NULL,
    approval_request_id UUID,
    execution_environment JSONB NOT NULL DEFAULT '{}'::jsonb,
    status TEXT NOT NULL
        CHECK (
            status IN (
                'REQUESTED',
                'POLICY_CHECKING',
                'WAITING_APPROVAL',
                'QUEUED',
                'RUNNING',
                'COMPLETED',
                'FAILED',
                'CANCELLED',
                'DENIED'
            )
        ),
    exit_code INTEGER,
    output_ref TEXT,
    output_hash TEXT,
    duration_ms BIGINT,
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (task_id, project_id)
        REFERENCES tasks(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (engagement_id, project_id)
        REFERENCES engagements(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (agent_run_id, project_id)
        REFERENCES agent_runs(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (tool_id)
        REFERENCES tools(id),
    FOREIGN KEY (tool_version_id, tool_id)
        REFERENCES tool_versions(id, tool_id),
    FOREIGN KEY (policy_decision_id, project_id)
        REFERENCES policy_decisions(id, project_id),
    FOREIGN KEY (approval_request_id, project_id)
        REFERENCES approval_requests(id, project_id),
    UNIQUE (id, project_id),
    CHECK (duration_ms IS NULL OR duration_ms >= 0),
    CHECK (
        (status IN ('RUNNING') AND started_at IS NOT NULL)
        OR status NOT IN ('RUNNING')
    )
);

CREATE INDEX idx_tool_runs_task
    ON tool_runs(task_id, created_at DESC);

CREATE INDEX idx_tool_runs_project_status
    ON tool_runs(project_id, status, created_at DESC);
