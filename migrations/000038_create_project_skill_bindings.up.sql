CREATE TABLE project_skill_bindings (
    project_id uuid NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    skill_id uuid NOT NULL REFERENCES skills(id) ON DELETE CASCADE,
    enabled boolean NOT NULL DEFAULT TRUE,
    bound_by uuid REFERENCES users(id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT NOW(),
    updated_at timestamptz NOT NULL DEFAULT NOW(),
    PRIMARY KEY (project_id, skill_id)
);

CREATE INDEX project_skill_bindings_skill_enabled_idx
    ON project_skill_bindings(skill_id, enabled);
