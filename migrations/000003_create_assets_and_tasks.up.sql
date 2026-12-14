CREATE TABLE assets (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    engagement_id UUID,
    asset_type TEXT NOT NULL,
    domain TEXT NOT NULL,
    name TEXT NOT NULL,
    identifier TEXT NOT NULL,
    normalized_identifier TEXT NOT NULL,
    source_type TEXT NOT NULL,
    authorization_status TEXT NOT NULL DEFAULT 'UNKNOWN'
        CHECK (
            authorization_status IN (
                'UNKNOWN',
                'IN_SCOPE',
                'OUT_OF_SCOPE',
                'EXCLUDED',
                'PENDING_APPROVAL'
            )
        ),
    criticality TEXT NOT NULL DEFAULT 'UNKNOWN'
        CHECK (
            criticality IN (
                'CRITICAL',
                'HIGH',
                'MEDIUM',
                'LOW',
                'UNKNOWN'
            )
        ),
    risk_priority INTEGER NOT NULL DEFAULT 50
        CHECK (risk_priority BETWEEN 0 AND 100),
    status TEXT NOT NULL DEFAULT 'ACTIVE',
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    discovered_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (project_id)
        REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (engagement_id, project_id)
        REFERENCES engagements(id, project_id),
    UNIQUE (id, project_id)
);

CREATE INDEX idx_assets_project_type
    ON assets(project_id, asset_type);

CREATE INDEX idx_assets_project_domain
    ON assets(project_id, domain);

CREATE INDEX idx_assets_normalized
    ON assets(project_id, normalized_identifier);

CREATE INDEX idx_assets_priority
    ON assets(project_id, risk_priority DESC);

CREATE TABLE asset_relations (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    source_asset_id UUID NOT NULL,
    target_asset_id UUID NOT NULL,
    relation_type TEXT NOT NULL,
    confidence TEXT NOT NULL
        CHECK (confidence IN ('HIGH', 'MEDIUM', 'LOW')),
    source_ref TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (source_asset_id, project_id)
        REFERENCES assets(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (target_asset_id, project_id)
        REFERENCES assets(id, project_id) ON DELETE CASCADE,
    CHECK (source_asset_id <> target_asset_id),
    UNIQUE (source_asset_id, target_asset_id, relation_type)
);

CREATE TABLE commands (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    engagement_id UUID NOT NULL,
    command_mode TEXT NOT NULL
        CHECK (command_mode IN ('GUIDANCE', 'QUEUED', 'QUESTION')),
    input TEXT NOT NULL,
    status TEXT NOT NULL
        CHECK (
            status IN (
                'RECEIVED',
                'PROCESSING',
                'ACCEPTED',
                'REJECTED',
                'COMPLETED',
                'FAILED',
                'CANCELLED'
            )
        ),
    idempotency_key TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (engagement_id, project_id)
        REFERENCES engagements(id, project_id) ON DELETE CASCADE,
    UNIQUE (id, project_id)
);

CREATE UNIQUE INDEX uq_commands_idempotency
    ON commands(project_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;

CREATE TABLE tasks (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    engagement_id UUID NOT NULL,
    command_id UUID,
    parent_task_id UUID,
    task_type TEXT NOT NULL,
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL
        CHECK (
            status IN (
                'CREATED',
                'QUEUED',
                'PLANNING',
                'READY',
                'RUNNING',
                'WAITING_APPROVAL',
                'PAUSED',
                'COMPLETED',
                'FAILED',
                'CANCELLED'
            )
        ),
    priority INTEGER NOT NULL DEFAULT 50
        CHECK (priority BETWEEN 0 AND 100),
    plan JSONB NOT NULL DEFAULT '{}'::jsonb,
    result_summary JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by TEXT NOT NULL DEFAULT 'SYSTEM',
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (engagement_id, project_id)
        REFERENCES engagements(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (command_id, project_id)
        REFERENCES commands(id, project_id),
    FOREIGN KEY (parent_task_id, project_id)
        REFERENCES tasks(id, project_id),
    UNIQUE (id, project_id)
);

CREATE INDEX idx_tasks_project_status
    ON tasks(project_id, status, created_at DESC);

CREATE INDEX idx_tasks_engagement_status
    ON tasks(engagement_id, status);

CREATE INDEX idx_tasks_queue
    ON tasks(status, priority DESC, created_at)
    WHERE status IN ('QUEUED', 'READY');

CREATE TABLE task_dependencies (
    project_id UUID NOT NULL,
    task_id UUID NOT NULL,
    depends_on_task_id UUID NOT NULL,
    dependency_type TEXT NOT NULL DEFAULT 'REQUIRES_COMPLETION',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (task_id, depends_on_task_id),
    FOREIGN KEY (task_id, project_id)
        REFERENCES tasks(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (depends_on_task_id, project_id)
        REFERENCES tasks(id, project_id) ON DELETE CASCADE,
    CHECK (task_id <> depends_on_task_id)
);

CREATE TABLE task_budgets (
    task_id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    max_duration_seconds INTEGER NOT NULL CHECK (max_duration_seconds > 0),
    max_iterations INTEGER NOT NULL CHECK (max_iterations >= 0),
    max_tool_calls INTEGER NOT NULL CHECK (max_tool_calls >= 0),
    max_model_calls INTEGER NOT NULL CHECK (max_model_calls >= 0),
    max_retries INTEGER NOT NULL CHECK (max_retries >= 0),
    max_concurrency INTEGER NOT NULL CHECK (max_concurrency > 0),
    max_output_bytes BIGINT NOT NULL CHECK (max_output_bytes >= 0),
    max_cpu_millis BIGINT NOT NULL CHECK (max_cpu_millis >= 0),
    max_memory_bytes BIGINT NOT NULL CHECK (max_memory_bytes >= 0),
    max_disk_bytes BIGINT NOT NULL CHECK (max_disk_bytes >= 0),
    used_iterations INTEGER NOT NULL DEFAULT 0 CHECK (used_iterations >= 0),
    used_tool_calls INTEGER NOT NULL DEFAULT 0 CHECK (used_tool_calls >= 0),
    used_model_calls INTEGER NOT NULL DEFAULT 0 CHECK (used_model_calls >= 0),
    used_output_bytes BIGINT NOT NULL DEFAULT 0 CHECK (used_output_bytes >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (task_id, project_id)
        REFERENCES tasks(id, project_id) ON DELETE CASCADE
);

CREATE TABLE task_leases (
    task_id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    worker_id TEXT NOT NULL,
    lease_token_hash BYTEA NOT NULL,
    leased_until TIMESTAMPTZ NOT NULL,
    heartbeat_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (task_id, project_id)
        REFERENCES tasks(id, project_id) ON DELETE CASCADE
);

CREATE INDEX idx_task_leases_expiry
    ON task_leases(leased_until);
