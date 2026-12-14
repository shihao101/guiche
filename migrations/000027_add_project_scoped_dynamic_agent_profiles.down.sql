DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM agent_profiles WHERE is_dynamic = TRUE) THEN
        RAISE EXCEPTION
            'cannot roll back dynamic Agent Profile migration while project-scoped dynamic profiles exist';
    END IF;
END;
$$;

DROP INDEX IF EXISTS idx_agent_profiles_run_scope;
DROP INDEX IF EXISTS idx_agent_profiles_creation_key;
DROP INDEX IF EXISTS idx_agent_profiles_project_name;
DROP INDEX IF EXISTS idx_agent_profiles_global_name;

ALTER TABLE agent_profiles
    DROP CONSTRAINT IF EXISTS chk_agent_profiles_dynamic_scope,
    DROP CONSTRAINT IF EXISTS fk_agent_profiles_base_profile,
    DROP CONSTRAINT IF EXISTS fk_agent_profiles_created_by_run,
    DROP CONSTRAINT IF EXISTS fk_agent_profiles_project,
    DROP COLUMN IF EXISTS dynamic_instructions,
    DROP COLUMN IF EXISTS is_dynamic,
    DROP COLUMN IF EXISTS creation_key,
    DROP COLUMN IF EXISTS base_profile_id,
    DROP COLUMN IF EXISTS created_by_run_id,
    DROP COLUMN IF EXISTS project_id;

ALTER TABLE agent_profiles
    ADD CONSTRAINT agent_profiles_name_key UNIQUE (name);
