CREATE TABLE projects (
    id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL REFERENCES workspaces(id),
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    storage_key TEXT NOT NULL UNIQUE,
    status TEXT NOT NULL DEFAULT 'ACTIVE'
        CHECK (status IN ('ACTIVE', 'PAUSED', 'DELETING')),
    event_sequence BIGINT NOT NULL DEFAULT 0
        CHECK (event_sequence >= 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (id, workspace_id),
    UNIQUE (id, storage_key)
);

CREATE INDEX idx_projects_workspace
    ON projects(workspace_id, created_at DESC);

CREATE INDEX idx_projects_status
    ON projects(status);

CREATE TABLE authorizations (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    name TEXT NOT NULL,
    authority_name TEXT NOT NULL,
    authorization_reference TEXT NOT NULL DEFAULT '',
    valid_from TIMESTAMPTZ NOT NULL,
    valid_until TIMESTAMPTZ,
    status TEXT NOT NULL
        CHECK (status IN ('DRAFT', 'ACTIVE', 'EXPIRED', 'REVOKED')),
    policy_profile TEXT NOT NULL DEFAULT 'standard-assessment',
    approved_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (project_id)
        REFERENCES projects(id) ON DELETE CASCADE,
    UNIQUE (id, project_id),
    CHECK (valid_until IS NULL OR valid_until > valid_from)
);

CREATE INDEX idx_authorizations_project_status
    ON authorizations(project_id, status);

CREATE TABLE authorization_scopes (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    authorization_id UUID NOT NULL,
    target_type TEXT NOT NULL,
    target_value TEXT NOT NULL,
    normalized_value TEXT NOT NULL,
    scope_action TEXT NOT NULL
        CHECK (scope_action IN ('INCLUDE', 'EXCLUDE')),
    constraints JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (authorization_id, project_id)
        REFERENCES authorizations(id, project_id) ON DELETE CASCADE,
    UNIQUE (id, project_id)
);

CREATE INDEX idx_authorization_scopes_lookup
    ON authorization_scopes(
        project_id,
        authorization_id,
        target_type,
        normalized_value
    );

CREATE TABLE engagements (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    authorization_id UUID,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    domains JSONB NOT NULL DEFAULT '[]'::jsonb,
    status TEXT NOT NULL DEFAULT 'DRAFT'
        CHECK (
            status IN (
                'DRAFT',
                'READY',
                'RUNNING',
                'PAUSED',
                'COMPLETED',
                'CANCELLED'
            )
        ),
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (project_id)
        REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (authorization_id, project_id)
        REFERENCES authorizations(id, project_id),
    UNIQUE (id, project_id)
);

CREATE INDEX idx_engagements_project
    ON engagements(project_id, created_at DESC);

CREATE INDEX idx_engagements_status
    ON engagements(project_id, status);

CREATE TABLE test_identities (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    engagement_id UUID,
    name TEXT NOT NULL,
    identity_type TEXT NOT NULL
        CHECK (
            identity_type IN (
                'USERNAME_PASSWORD',
                'TOKEN',
                'CERTIFICATE',
                'TEST_ACCOUNT',
                'OTHER'
            )
        ),
    username TEXT,
    secret_ciphertext BYTEA,
    encryption_key_version TEXT,
    roles JSONB NOT NULL DEFAULT '[]'::jsonb,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    status TEXT NOT NULL DEFAULT 'ACTIVE'
        CHECK (status IN ('ACTIVE', 'DISABLED')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (project_id)
        REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (engagement_id, project_id)
        REFERENCES engagements(id, project_id),
    UNIQUE (id, project_id)
);

CREATE INDEX idx_test_identities_project
    ON test_identities(project_id, status);

-- Storage paths are immutable after the project row is created.
CREATE FUNCTION prevent_project_storage_key_change()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF NEW.storage_key IS DISTINCT FROM OLD.storage_key THEN
        RAISE EXCEPTION 'project storage_key is immutable'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_projects_storage_key_immutable
BEFORE UPDATE OF storage_key ON projects
FOR EACH ROW
EXECUTE FUNCTION prevent_project_storage_key_change();
