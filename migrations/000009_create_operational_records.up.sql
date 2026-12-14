CREATE TABLE system_settings (
    setting_key TEXT PRIMARY KEY,
    setting_value JSONB NOT NULL,
    updated_by UUID REFERENCES user_accounts(id),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE system_audit_events (
    id UUID PRIMARY KEY,
    actor_type TEXT NOT NULL,
    actor_id UUID,
    action TEXT NOT NULL,
    subject_type TEXT NOT NULL,
    subject_id UUID,
    project_id_snapshot UUID,
    outcome TEXT NOT NULL,
    reason_code TEXT,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    request_id TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_system_audit_created
    ON system_audit_events(created_at DESC);

CREATE INDEX idx_system_audit_subject
    ON system_audit_events(subject_type, subject_id, created_at DESC);

CREATE INDEX idx_system_audit_project_snapshot
    ON system_audit_events(project_id_snapshot, created_at DESC);

CREATE TABLE project_deletion_jobs (
    id UUID PRIMARY KEY,
    project_id_snapshot UUID NOT NULL,
    requested_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    requested_by TEXT NOT NULL,
    status TEXT NOT NULL
        CHECK (
            status IN (
                'REQUESTED',
                'STOPPING_TASKS',
                'REMOVING_FILES',
                'REMOVING_DATABASE_ROWS',
                'COMPLETED',
                'FAILED'
            )
        ),
    current_step TEXT NOT NULL,
    last_error_code TEXT,
    last_error_summary TEXT,
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_project_deletion_status
    ON project_deletion_jobs(status, requested_at);
