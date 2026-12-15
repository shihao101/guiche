CREATE TABLE reports (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    engagement_id UUID,
    report_type TEXT NOT NULL
        CHECK (report_type IN (
            'PROJECT_REPORT', 'ENGAGEMENT_REPORT', 'TECHNICAL_REPORT',
            'VULNERABILITY_SUMMARY', 'COVERAGE_REPORT'
        )),
    title TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    language TEXT NOT NULL DEFAULT 'zh-CN',
    status TEXT NOT NULL DEFAULT 'ACTIVE'
        CHECK (status IN ('ACTIVE', 'ARCHIVED', 'FAILED')),
    current_version_id UUID,
    created_by UUID NOT NULL REFERENCES user_accounts(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ,
    FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (engagement_id, project_id)
        REFERENCES engagements(id, project_id),
    UNIQUE (id, project_id)
);

CREATE INDEX idx_reports_project_created
    ON reports(project_id, created_at DESC, id);

CREATE TABLE report_snapshots (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    engagement_id UUID,
    snapshot_type TEXT NOT NULL,
    schema_version INTEGER NOT NULL DEFAULT 1 CHECK (schema_version > 0),
    source_project_seq BIGINT NOT NULL DEFAULT 0 CHECK (source_project_seq >= 0),
    source_manifest JSONB NOT NULL,
    snapshot_payload JSONB NOT NULL,
    content_hash CHAR(64) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (engagement_id, project_id)
        REFERENCES engagements(id, project_id),
    UNIQUE (id, project_id)
);

CREATE INDEX idx_report_snapshots_project_created
    ON report_snapshots(project_id, created_at DESC);

CREATE FUNCTION prevent_report_snapshot_mutation()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION 'report snapshots are immutable'
        USING ERRCODE = 'check_violation';
END;
$$;

CREATE TRIGGER trg_report_snapshots_immutable
BEFORE UPDATE ON report_snapshots
FOR EACH ROW
EXECUTE FUNCTION prevent_report_snapshot_mutation();

CREATE TABLE report_versions (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    report_id UUID NOT NULL,
    version_number INTEGER NOT NULL CHECK (version_number > 0),
    snapshot_id UUID,
    template_key TEXT NOT NULL DEFAULT 'builtin-default',
    template_version INTEGER NOT NULL DEFAULT 1 CHECK (template_version > 0),
    document_model JSONB,
    content_hash CHAR(64),
    source_manifest_hash CHAR(64),
    format_status JSONB NOT NULL DEFAULT '{}'::jsonb,
    status TEXT NOT NULL
        CHECK (status IN ('QUEUED', 'GENERATING', 'COMPLETED', 'PARTIAL', 'FAILED')),
    created_by UUID NOT NULL REFERENCES user_accounts(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ,
    change_summary TEXT NOT NULL DEFAULT '',
    FOREIGN KEY (report_id, project_id)
        REFERENCES reports(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (snapshot_id, project_id)
        REFERENCES report_snapshots(id, project_id),
    UNIQUE (id, project_id),
    UNIQUE (report_id, version_number)
);

CREATE INDEX idx_report_versions_report
    ON report_versions(report_id, version_number DESC);

ALTER TABLE reports
    ADD CONSTRAINT fk_reports_current_version
    FOREIGN KEY (current_version_id, project_id)
    REFERENCES report_versions(id, project_id)
    ON DELETE SET NULL (current_version_id)
    DEFERRABLE INITIALLY DEFERRED;

CREATE TABLE report_generation_jobs (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    report_id UUID NOT NULL,
    report_version_id UUID NOT NULL,
    status TEXT NOT NULL
        CHECK (status IN (
            'QUEUED', 'SNAPSHOTTING', 'COMPOSING', 'VALIDATING',
            'RENDERING', 'STORING', 'COMPLETED', 'FAILED',
            'CANCEL_REQUESTED', 'CANCELLED'
        )),
    stage TEXT NOT NULL DEFAULT 'QUEUED',
    progress SMALLINT NOT NULL DEFAULT 0 CHECK (progress BETWEEN 0 AND 100),
    formats JSONB NOT NULL CHECK (
        CASE WHEN jsonb_typeof(formats) = 'array' THEN
            jsonb_array_length(formats) BETWEEN 1 AND 2
            AND formats <@ '["MARKDOWN", "HTML"]'::jsonb
        ELSE FALSE END
    ),
    idempotency_key TEXT NOT NULL,
    attempt_count INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    worker_id TEXT,
    lease_expires_at TIMESTAMPTZ,
    last_error_code TEXT,
    last_error_message TEXT,
    created_by UUID NOT NULL REFERENCES user_accounts(id),
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (report_id, project_id)
        REFERENCES reports(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (report_version_id, project_id)
        REFERENCES report_versions(id, project_id) ON DELETE CASCADE,
    UNIQUE (id, project_id),
    UNIQUE (project_id, idempotency_key)
);

CREATE INDEX idx_report_jobs_dispatch
    ON report_generation_jobs(status, lease_expires_at, created_at)
    WHERE status IN ('QUEUED', 'SNAPSHOTTING', 'COMPOSING', 'VALIDATING', 'RENDERING', 'STORING');

ALTER TABLE artifacts
    ADD COLUMN report_id UUID,
    ADD COLUMN report_version_id UUID,
    ADD COLUMN generation_job_id UUID,
    ADD COLUMN snapshot_id UUID,
    ADD COLUMN file_format TEXT
        CHECK (file_format IS NULL OR file_format IN ('MARKDOWN', 'HTML'));

ALTER TABLE artifacts
    ADD CONSTRAINT fk_artifacts_report
        FOREIGN KEY (report_id, project_id)
        REFERENCES reports(id, project_id) ON DELETE CASCADE,
    ADD CONSTRAINT fk_artifacts_report_version
        FOREIGN KEY (report_version_id, project_id)
        REFERENCES report_versions(id, project_id) ON DELETE CASCADE,
    ADD CONSTRAINT fk_artifacts_generation_job
        FOREIGN KEY (generation_job_id, project_id)
        REFERENCES report_generation_jobs(id, project_id) ON DELETE CASCADE,
    ADD CONSTRAINT fk_artifacts_report_snapshot
        FOREIGN KEY (snapshot_id, project_id)
        REFERENCES report_snapshots(id, project_id);

CREATE INDEX idx_artifacts_report_version
    ON artifacts(report_version_id, created_at DESC)
    WHERE report_version_id IS NOT NULL;

CREATE UNIQUE INDEX uq_report_artifact_job_format
    ON artifacts(generation_job_id, file_format)
    WHERE generation_job_id IS NOT NULL;

ALTER TABLE artifacts
    ADD CONSTRAINT ck_report_artifact_references
    CHECK (
        generation_job_id IS NULL OR (
            report_id IS NOT NULL
            AND report_version_id IS NOT NULL
            AND snapshot_id IS NOT NULL
            AND file_format IS NOT NULL
        )
    );
