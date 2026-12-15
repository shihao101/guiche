ALTER TABLE project_skill_bindings
    ADD COLUMN bound_by UUID REFERENCES user_accounts(id) ON DELETE SET NULL;
