CREATE TABLE skills (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL UNIQUE,
    domain TEXT NOT NULL,
    description TEXT NOT NULL,
    source_type TEXT NOT NULL
        CHECK (source_type IN ('BUILTIN', 'USER_GLOBAL', 'PROJECT')),
    trust_level TEXT NOT NULL
        CHECK (trust_level IN ('T1', 'T2', 'T3', 'T4')),
    status TEXT NOT NULL
        CHECK (status IN ('ACTIVE', 'DISABLED', 'QUARANTINED')),
    current_version_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE skill_versions (
    id UUID PRIMARY KEY,
    skill_id UUID NOT NULL REFERENCES skills(id) ON DELETE CASCADE,
    version TEXT NOT NULL,
    content_hash TEXT NOT NULL,
    manifest JSONB NOT NULL,
    directory_key TEXT NOT NULL,
    validator_status TEXT NOT NULL
        CHECK (
            validator_status IN (
                'PENDING',
                'VALID',
                'INVALID',
                'QUARANTINED'
            )
        ),
    validation_report JSONB NOT NULL DEFAULT '{}'::jsonb,
    imported_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (skill_id, version),
    UNIQUE (skill_id, content_hash),
    UNIQUE (id, skill_id)
);

ALTER TABLE skills
    ADD CONSTRAINT fk_skill_current_version
    FOREIGN KEY (current_version_id)
    REFERENCES skill_versions(id);

ALTER TABLE agent_run_skills
    ADD CONSTRAINT fk_agent_run_skills_version
    FOREIGN KEY (skill_version_id)
    REFERENCES skill_versions(id);

CREATE TABLE project_skill_bindings (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    skill_id UUID NOT NULL REFERENCES skills(id),
    skill_version_id UUID NOT NULL REFERENCES skill_versions(id),
    binding_type TEXT NOT NULL
        CHECK (binding_type IN ('ENABLED', 'OVERRIDE')),
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (project_id, skill_id)
);

CREATE TABLE capabilities (
    id UUID PRIMARY KEY,
    capability_key TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    version TEXT NOT NULL,
    input_schema JSONB NOT NULL,
    output_schema JSONB NOT NULL,
    effect_class TEXT NOT NULL,
    risk_class TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE tools (
    id UUID PRIMARY KEY,
    tool_key TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    category TEXT NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE tool_versions (
    id UUID PRIMARY KEY,
    tool_id UUID NOT NULL REFERENCES tools(id) ON DELETE CASCADE,
    version TEXT NOT NULL,
    image_reference TEXT NOT NULL,
    image_digest TEXT NOT NULL,
    input_schema JSONB NOT NULL,
    output_schema JSONB NOT NULL,
    effect_class TEXT NOT NULL,
    risk_class TEXT NOT NULL,
    max_duration_seconds INTEGER NOT NULL CHECK (max_duration_seconds > 0),
    max_output_bytes BIGINT NOT NULL CHECK (max_output_bytes >= 0),
    resource_profile JSONB NOT NULL DEFAULT '{}'::jsonb,
    status TEXT NOT NULL
        CHECK (status IN ('ACTIVE', 'DISABLED', 'RETIRED')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tool_id, version),
    UNIQUE (id, tool_id)
);

CREATE TABLE capability_tools (
    capability_id UUID NOT NULL
        REFERENCES capabilities(id) ON DELETE CASCADE,
    tool_version_id UUID NOT NULL REFERENCES tool_versions(id),
    mapping_type TEXT NOT NULL DEFAULT 'IMPLEMENTATION',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (capability_id, tool_version_id)
);

CREATE INDEX idx_skills_status_domain
    ON skills(status, domain);

CREATE INDEX idx_skill_versions_hash
    ON skill_versions(content_hash);

CREATE INDEX idx_project_skill_bindings_project
    ON project_skill_bindings(project_id, enabled);

CREATE INDEX idx_tool_versions_status
    ON tool_versions(status, tool_id);
