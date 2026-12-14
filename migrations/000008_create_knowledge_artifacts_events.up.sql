CREATE TABLE knowledge_sources (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL,
    source_type TEXT NOT NULL,
    source_uri TEXT,
    trust_level TEXT NOT NULL
        CHECK (trust_level IN ('T1', 'T2', 'T3', 'T4')),
    status TEXT NOT NULL
        CHECK (status IN ('ACTIVE', 'DISABLED', 'EXPIRED', 'REVOKED')),
    last_checked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE knowledge_documents (
    id UUID PRIMARY KEY,
    source_id UUID NOT NULL REFERENCES knowledge_sources(id),
    domain TEXT NOT NULL,
    category TEXT NOT NULL,
    title TEXT NOT NULL,
    summary TEXT NOT NULL DEFAULT '',
    content_ref TEXT NOT NULL,
    content_hash TEXT NOT NULL,
    document_version TEXT NOT NULL,
    applicability JSONB NOT NULL DEFAULT '{}'::jsonb,
    trust_level TEXT NOT NULL
        CHECK (trust_level IN ('T1', 'T2', 'T3', 'T4')),
    status TEXT NOT NULL
        CHECK (status IN ('ACTIVE', 'DISABLED', 'EXPIRED', 'REVIEW_REQUIRED')),
    collected_at TIMESTAMPTZ,
    verified_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source_id, content_hash)
);

CREATE INDEX idx_knowledge_domain_category
    ON knowledge_documents(domain, category, status);

CREATE TABLE artifacts (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    engagement_id UUID,
    task_id UUID,
    artifact_type TEXT NOT NULL,
    filename TEXT NOT NULL,
    file_key TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    size_bytes BIGINT NOT NULL CHECK (size_bytes >= 0),
    content_hash TEXT NOT NULL,
    generation_status TEXT NOT NULL
        CHECK (
            generation_status IN (
                'PENDING',
                'GENERATING',
                'COMPLETED',
                'FAILED'
            )
        ),
    generated_by TEXT NOT NULL,
    generated_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (project_id)
        REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (engagement_id, project_id)
        REFERENCES engagements(id, project_id),
    FOREIGN KEY (task_id, project_id)
        REFERENCES tasks(id, project_id),
    UNIQUE (id, project_id)
);

CREATE INDEX idx_artifacts_project
    ON artifacts(project_id, created_at DESC);

CREATE TABLE activity_events (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    engagement_id UUID,
    task_id UUID,
    agent_run_id UUID,
    tool_run_id UUID,
    sequence_no BIGINT NOT NULL,
    event_type TEXT NOT NULL,
    severity TEXT NOT NULL
        CHECK (
            severity IN ('INFO', 'NOTICE', 'WARNING', 'ERROR', 'CRITICAL')
        ),
    summary TEXT NOT NULL,
    detail JSONB NOT NULL DEFAULT '{}'::jsonb,
    detail_ref TEXT,
    occurred_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (project_id)
        REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (engagement_id, project_id)
        REFERENCES engagements(id, project_id),
    FOREIGN KEY (task_id, project_id)
        REFERENCES tasks(id, project_id),
    FOREIGN KEY (agent_run_id, project_id)
        REFERENCES agent_runs(id, project_id),
    FOREIGN KEY (tool_run_id, project_id)
        REFERENCES tool_runs(id, project_id),
    UNIQUE (project_id, sequence_no),
    UNIQUE (id, project_id)
);

CREATE INDEX idx_activity_events_project_sequence
    ON activity_events(project_id, sequence_no DESC);

CREATE INDEX idx_activity_events_project_time
    ON activity_events(project_id, occurred_at DESC);

CREATE INDEX idx_activity_events_task
    ON activity_events(task_id, sequence_no);

CREATE TABLE event_outbox (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    event_id UUID NOT NULL,
    status TEXT NOT NULL DEFAULT 'PENDING'
        CHECK (status IN ('PENDING', 'PUBLISHING', 'PUBLISHED', 'FAILED')),
    attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    available_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    locked_at TIMESTAMPTZ,
    locked_by TEXT,
    published_at TIMESTAMPTZ,
    last_error_code TEXT,
    last_error_summary TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (event_id, project_id)
        REFERENCES activity_events(id, project_id) ON DELETE CASCADE,
    UNIQUE (event_id),
    UNIQUE (id, project_id)
);

CREATE INDEX idx_event_outbox_dispatch
    ON event_outbox(status, available_at, created_at)
    WHERE status IN ('PENDING', 'FAILED');
