CREATE TABLE coverage_items (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    engagement_id UUID NOT NULL,
    asset_id UUID,
    domain TEXT NOT NULL,
    category TEXT NOT NULL,
    test_dimension TEXT NOT NULL,
    test_case_key TEXT NOT NULL,
    description TEXT NOT NULL,
    priority INTEGER NOT NULL DEFAULT 50
        CHECK (priority BETWEEN 0 AND 100),
    status TEXT NOT NULL
        CHECK (
            status IN (
                'NOT_ASSESSED',
                'PLANNED',
                'IN_PROGRESS',
                'TESTED_NO_ISSUE',
                'CANDIDATE_FOUND',
                'CONFIRMED',
                'NOT_APPLICABLE',
                'BLOCKED',
                'NOT_TESTED',
                'EXCLUDED'
            )
        ),
    applicability_reason TEXT,
    blocker_reason TEXT,
    latest_task_id UUID,
    latest_evidence_id UUID,
    last_assessed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (project_id)
        REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (engagement_id, project_id)
        REFERENCES engagements(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (asset_id, project_id)
        REFERENCES assets(id, project_id),
    FOREIGN KEY (latest_task_id, project_id)
        REFERENCES tasks(id, project_id),
    UNIQUE (id, project_id),
    UNIQUE NULLS NOT DISTINCT (
        engagement_id,
        asset_id,
        domain,
        category,
        test_case_key
    )
);

CREATE INDEX idx_coverage_engagement_status
    ON coverage_items(engagement_id, status);

CREATE INDEX idx_coverage_project_domain
    ON coverage_items(project_id, domain, status);

CREATE TABLE evidence (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    engagement_id UUID,
    task_id UUID,
    asset_id UUID,
    source_type TEXT NOT NULL,
    source_ref TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL,
    summary TEXT NOT NULL DEFAULT '',
    file_key TEXT NOT NULL,
    content_hash TEXT NOT NULL,
    content_type TEXT NOT NULL,
    size_bytes BIGINT NOT NULL CHECK (size_bytes >= 0),
    redaction_state TEXT NOT NULL
        CHECK (
            redaction_state IN (
                'NOT_REQUIRED',
                'PENDING',
                'REDACTED',
                'FAILED'
            )
        ),
    integrity_state TEXT NOT NULL
        CHECK (
            integrity_state IN (
                'VALID',
                'CHECK_PENDING',
                'INVALID',
                'MISSING'
            )
        ),
    collected_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (project_id)
        REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (engagement_id, project_id)
        REFERENCES engagements(id, project_id),
    FOREIGN KEY (task_id, project_id)
        REFERENCES tasks(id, project_id),
    FOREIGN KEY (asset_id, project_id)
        REFERENCES assets(id, project_id),
    UNIQUE (id, project_id)
);

CREATE INDEX idx_evidence_project_time
    ON evidence(project_id, created_at DESC);

CREATE INDEX idx_evidence_task
    ON evidence(task_id);

ALTER TABLE coverage_items
    ADD CONSTRAINT fk_coverage_latest_evidence
    FOREIGN KEY (latest_evidence_id, project_id)
    REFERENCES evidence(id, project_id);

CREATE TABLE findings (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    engagement_id UUID,
    title TEXT NOT NULL,
    description TEXT NOT NULL,
    domain TEXT NOT NULL,
    vulnerability_category TEXT NOT NULL,
    cwe_id TEXT,
    severity TEXT NOT NULL
        CHECK (severity IN ('CRITICAL', 'HIGH', 'MEDIUM', 'LOW', 'INFO')),
    confidence TEXT NOT NULL
        CHECK (confidence IN ('HIGH', 'MEDIUM', 'LOW')),
    status TEXT NOT NULL
        CHECK (
            status IN (
                'CANDIDATE',
                'UNDER_REVIEW',
                'CONFIRMED',
                'REJECTED',
                'DUPLICATE',
                'ACCEPTED_RISK'
            )
        ),
    affected_assets JSONB NOT NULL DEFAULT '[]'::jsonb,
    reasoning TEXT NOT NULL,
    impact TEXT NOT NULL,
    remediation TEXT NOT NULL DEFAULT '',
    judge_model_id UUID REFERENCES model_configs(id),
    judge_prompt_version TEXT,
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (project_id)
        REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (engagement_id, project_id)
        REFERENCES engagements(id, project_id),
    UNIQUE (id, project_id)
);

CREATE INDEX idx_findings_project_status
    ON findings(project_id, status);

CREATE INDEX idx_findings_engagement_severity
    ON findings(engagement_id, severity);

CREATE TABLE finding_evidence (
    project_id UUID NOT NULL,
    finding_id UUID NOT NULL,
    evidence_id UUID NOT NULL,
    relationship_type TEXT NOT NULL DEFAULT 'SUPPORTS',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (finding_id, evidence_id),
    FOREIGN KEY (finding_id, project_id)
        REFERENCES findings(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (evidence_id, project_id)
        REFERENCES evidence(id, project_id) ON DELETE CASCADE
);

CREATE TABLE coverage_events (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    coverage_item_id UUID NOT NULL,
    previous_status TEXT,
    new_status TEXT NOT NULL,
    changed_by TEXT NOT NULL,
    related_task_id UUID,
    related_evidence_id UUID,
    reason TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (coverage_item_id, project_id)
        REFERENCES coverage_items(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (related_task_id, project_id)
        REFERENCES tasks(id, project_id),
    FOREIGN KEY (related_evidence_id, project_id)
        REFERENCES evidence(id, project_id),
    UNIQUE (id, project_id)
);

CREATE INDEX idx_coverage_events_item
    ON coverage_events(coverage_item_id, created_at DESC);
