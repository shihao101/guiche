ALTER TABLE agent_profiles
    DROP CONSTRAINT IF EXISTS agent_profiles_name_key;

ALTER TABLE agent_profiles
    ADD COLUMN project_id UUID,
    ADD COLUMN created_by_run_id UUID,
    ADD COLUMN base_profile_id UUID,
    ADD COLUMN creation_key TEXT,
    ADD COLUMN is_dynamic BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN dynamic_instructions TEXT NOT NULL DEFAULT '';

ALTER TABLE agent_profiles
    ADD CONSTRAINT fk_agent_profiles_project
        FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE,
    ADD CONSTRAINT fk_agent_profiles_created_by_run
        FOREIGN KEY (created_by_run_id, project_id)
        REFERENCES runtime_runs(id, project_id) ON DELETE CASCADE,
    ADD CONSTRAINT fk_agent_profiles_base_profile
        FOREIGN KEY (base_profile_id) REFERENCES agent_profiles(id),
    ADD CONSTRAINT chk_agent_profiles_dynamic_scope
        CHECK (
            (is_dynamic = FALSE
                AND project_id IS NULL
                AND created_by_run_id IS NULL
                AND base_profile_id IS NULL
                AND creation_key IS NULL
                AND dynamic_instructions = '')
            OR
            (is_dynamic = TRUE
                AND project_id IS NOT NULL
                AND created_by_run_id IS NOT NULL
                AND base_profile_id IS NOT NULL
                AND creation_key IS NOT NULL
                AND length(creation_key) = 64)
        );

CREATE UNIQUE INDEX idx_agent_profiles_global_name
    ON agent_profiles(name)
    WHERE project_id IS NULL;

CREATE UNIQUE INDEX idx_agent_profiles_project_name
    ON agent_profiles(project_id, name)
    WHERE project_id IS NOT NULL;

CREATE UNIQUE INDEX idx_agent_profiles_creation_key
    ON agent_profiles(project_id, created_by_run_id, creation_key)
    WHERE is_dynamic = TRUE;

CREATE INDEX idx_agent_profiles_run_scope
    ON agent_profiles(project_id, created_by_run_id, enabled)
    WHERE is_dynamic = TRUE;
