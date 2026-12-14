-- Development and isolated test databases only.
DROP TABLE IF EXISTS capability_tools;
DROP TABLE IF EXISTS tool_versions;
DROP TABLE IF EXISTS tools;
DROP TABLE IF EXISTS capabilities;
DROP TABLE IF EXISTS project_skill_bindings;
ALTER TABLE agent_run_skills
    DROP CONSTRAINT IF EXISTS fk_agent_run_skills_version;
ALTER TABLE skills
    DROP CONSTRAINT IF EXISTS fk_skill_current_version;
DROP TABLE IF EXISTS skill_versions;
DROP TABLE IF EXISTS skills;
