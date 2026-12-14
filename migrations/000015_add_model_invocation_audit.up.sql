ALTER TABLE model_providers
    ADD COLUMN configuration_version BIGINT NOT NULL DEFAULT 1,
    ADD COLUMN last_tested_at TIMESTAMPTZ,
    ADD COLUMN last_test_status TEXT
        CHECK (last_test_status IS NULL OR last_test_status IN ('SUCCESS', 'FAILED'));

ALTER TABLE model_configs
    ADD COLUMN capability_source TEXT NOT NULL DEFAULT 'ADMIN_DECLARED'
        CHECK (capability_source IN ('PROVIDER_METADATA', 'ADMIN_DECLARED', 'PROBED', 'OBSERVED')),
    ADD COLUMN capability_verified_at TIMESTAMPTZ;

CREATE TABLE model_capability_snapshots (
    id UUID PRIMARY KEY,
    provider_id UUID NOT NULL REFERENCES model_providers(id),
    model_config_id UUID NOT NULL REFERENCES model_configs(id),
    adapter_version TEXT NOT NULL,
    probe_version TEXT,
    capabilities JSONB NOT NULL,
    verification_status TEXT NOT NULL
        CHECK (verification_status IN ('DECLARED', 'VERIFIED', 'PARTIAL', 'FAILED')),
    verified_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_model_capability_snapshots_model
    ON model_capability_snapshots(model_config_id, created_at DESC);

CREATE TABLE llm_invocations (
    id UUID PRIMARY KEY,
    request_id TEXT NOT NULL UNIQUE,
    project_id UUID REFERENCES projects(id) ON DELETE CASCADE,
    run_id UUID,
    turn_id UUID,
    task_id UUID,
    agent_execution_id UUID,
    provider_id UUID NOT NULL REFERENCES model_providers(id),
    model_config_id UUID NOT NULL REFERENCES model_configs(id),
    provider_request_id TEXT,
    task_profile TEXT NOT NULL,
    routing_policy_version TEXT NOT NULL,
    capability_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
    invocation_status TEXT NOT NULL
        CHECK (invocation_status IN (
            'CREATED', 'RESERVED', 'SENT', 'STREAMING',
            'COMPLETED', 'FAILED', 'CANCELLED', 'RESULT_UNKNOWN'
        )),
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ,
    input_tokens BIGINT,
    output_tokens BIGINT,
    total_tokens BIGINT,
    latency_ms BIGINT,
    retry_count INTEGER NOT NULL DEFAULT 0,
    error_code TEXT,
    error_summary TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (input_tokens IS NULL OR input_tokens >= 0),
    CHECK (output_tokens IS NULL OR output_tokens >= 0),
    CHECK (total_tokens IS NULL OR total_tokens >= 0),
    CHECK (latency_ms IS NULL OR latency_ms >= 0),
    CHECK (retry_count >= 0),
    CHECK (finished_at IS NULL OR finished_at >= started_at)
);

CREATE INDEX idx_llm_invocations_project_time
    ON llm_invocations(project_id, created_at DESC)
    WHERE project_id IS NOT NULL;

CREATE INDEX idx_llm_invocations_provider_model_time
    ON llm_invocations(provider_id, model_config_id, created_at DESC);

CREATE INDEX idx_llm_invocations_status
    ON llm_invocations(invocation_status, created_at DESC);
