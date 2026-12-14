CREATE TABLE model_providers (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL,
    protocol TEXT NOT NULL
        CHECK (
            protocol IN (
                'OPENAI_COMPATIBLE',
                'ANTHROPIC',
                'GEMINI',
                'OLLAMA'
            )
        ),
    base_url TEXT NOT NULL,
    auth_mode TEXT NOT NULL,
    credential_ciphertext BYTEA,
    encryption_key_version TEXT,
    status TEXT NOT NULL DEFAULT 'ACTIVE'
        CHECK (status IN ('ACTIVE', 'DISABLED', 'UNAVAILABLE')),
    settings JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE model_configs (
    id UUID PRIMARY KEY,
    provider_id UUID NOT NULL
        REFERENCES model_providers(id) ON DELETE CASCADE,
    model_name TEXT NOT NULL,
    display_name TEXT NOT NULL,
    capabilities JSONB NOT NULL DEFAULT '{}'::jsonb,
    context_window INTEGER,
    max_output_tokens INTEGER,
    routing_priority INTEGER NOT NULL DEFAULT 50,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (provider_id, model_name),
    CHECK (context_window IS NULL OR context_window > 0),
    CHECK (max_output_tokens IS NULL OR max_output_tokens > 0)
);

CREATE INDEX idx_model_configs_enabled
    ON model_configs(enabled, routing_priority);

CREATE TABLE agent_profiles (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    domain TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    version TEXT NOT NULL,
    input_schema JSONB NOT NULL,
    output_schema JSONB NOT NULL,
    allowed_skills JSONB NOT NULL DEFAULT '[]'::jsonb,
    requested_capabilities JSONB NOT NULL DEFAULT '[]'::jsonb,
    budget_defaults JSONB NOT NULL DEFAULT '{}'::jsonb,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE agent_runs (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    engagement_id UUID NOT NULL,
    task_id UUID NOT NULL,
    agent_profile_id UUID NOT NULL REFERENCES agent_profiles(id),
    parent_agent_run_id UUID,
    model_config_id UUID REFERENCES model_configs(id),
    status TEXT NOT NULL
        CHECK (
            status IN (
                'CREATED',
                'INITIALIZING',
                'RUNNING',
                'WAITING_APPROVAL',
                'PAUSED',
                'COMPLETED',
                'FAILED',
                'CANCELLED'
            )
        ),
    input_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
    output_summary JSONB NOT NULL DEFAULT '{}'::jsonb,
    prompt_version TEXT,
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    error_code TEXT,
    error_summary TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (task_id, project_id)
        REFERENCES tasks(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (engagement_id, project_id)
        REFERENCES engagements(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (parent_agent_run_id, project_id)
        REFERENCES agent_runs(id, project_id),
    UNIQUE (id, project_id)
);

CREATE INDEX idx_agent_runs_task
    ON agent_runs(task_id, created_at);

CREATE INDEX idx_agent_runs_project_status
    ON agent_runs(project_id, status);

CREATE TABLE agent_run_skills (
    agent_run_id UUID NOT NULL REFERENCES agent_runs(id) ON DELETE CASCADE,
    skill_version_id UUID NOT NULL,
    loaded_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (agent_run_id, skill_version_id)
);

CREATE TABLE model_usage (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    engagement_id UUID,
    task_id UUID,
    agent_run_id UUID,
    model_config_id UUID NOT NULL REFERENCES model_configs(id),
    operation_type TEXT NOT NULL,
    input_tokens BIGINT NOT NULL DEFAULT 0,
    output_tokens BIGINT NOT NULL DEFAULT 0,
    duration_ms BIGINT,
    status TEXT NOT NULL,
    error_code TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (project_id)
        REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (task_id, project_id)
        REFERENCES tasks(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (agent_run_id, project_id)
        REFERENCES agent_runs(id, project_id) ON DELETE CASCADE,
    CHECK (input_tokens >= 0),
    CHECK (output_tokens >= 0),
    CHECK (duration_ms IS NULL OR duration_ms >= 0)
);

CREATE INDEX idx_model_usage_project_time
    ON model_usage(project_id, created_at DESC);
