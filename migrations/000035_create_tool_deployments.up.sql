CREATE TABLE tool_deployments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tool_id UUID NOT NULL REFERENCES tools(id) ON DELETE RESTRICT,
    tool_version_id UUID NOT NULL REFERENCES tool_versions(id) ON DELETE RESTRICT,
    status TEXT NOT NULL CHECK (status IN ('INSTALLING', 'INSTALLED', 'FAILED')),
    image_digest TEXT NOT NULL CHECK (image_digest ~ '^sha256:[a-fA-F0-9]{64}$'),
    last_healthcheck_at TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    requested_by UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tool_version_id)
);

CREATE INDEX tool_deployments_tool_updated_idx
    ON tool_deployments (tool_id, updated_at DESC);

CREATE TABLE tool_deployment_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    deployment_id UUID NOT NULL REFERENCES tool_deployments(id) ON DELETE CASCADE,
    event_type TEXT NOT NULL CHECK (event_type IN ('INSTALL_REQUESTED', 'INSTALL_SUCCEEDED', 'INSTALL_FAILED')),
    status TEXT NOT NULL CHECK (status IN ('INSTALLING', 'INSTALLED', 'FAILED')),
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    actor_user_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX tool_deployment_events_history_idx
    ON tool_deployment_events (deployment_id, created_at DESC);
