-- Run as the database owner/admin after the Guiche schema exists.
-- Set the LOGIN password out-of-band (for example with psql's \\password command
-- or the deployment secret manager). Do not place a password in this file.
CREATE ROLE guiche_executor_reader LOGIN;

GRANT CONNECT ON DATABASE guiche TO guiche_executor_reader;
GRANT USAGE ON SCHEMA public TO guiche_executor_reader;

-- Migration runner readiness check. This table contains only schema migration metadata.
GRANT SELECT ON TABLE guiche_schema_migrations TO guiche_executor_reader;

-- Last-boundary execution authorization. Grant only the columns used by
-- PostgresExecutionAuthorizer; do not grant access to model credentials,
-- user password hashes, project files, Evidence contents, Memory or findings.
GRANT SELECT (id, policy_decision_id, project_id, engagement_id, task_id, agent_run_id,
              capability_key, target_refs, status, tool_id, tool_version_id)
    ON TABLE tool_runs TO guiche_executor_reader;

GRANT SELECT (id, project_id, engagement_id, task_id, agent_run_id, capability_key,
              target_refs, effect_class, risk_class, decision)
    ON TABLE policy_decisions TO guiche_executor_reader;

GRANT SELECT (id, project_id, runtime_run_id, engagement_id, status, target_refs,
              required_capabilities, lease_generation)
    ON TABLE tasks TO guiche_executor_reader;

GRANT SELECT (id, project_id, task_id, runtime_run_id, status, lease_generation,
              capability_snapshot)
    ON TABLE agent_runs TO guiche_executor_reader;

GRANT SELECT (task_id, project_id, agent_run_id, lease_generation, leased_until)
    ON TABLE task_leases TO guiche_executor_reader;

GRANT SELECT (id, project_id, status)
    ON TABLE runtime_runs TO guiche_executor_reader;

GRANT SELECT (id, project_id, authorization_id, status)
    ON TABLE engagements TO guiche_executor_reader;

GRANT SELECT (id, project_id, status, confirmed_at, confirmed_by_user_id,
              valid_from, valid_until)
    ON TABLE authorizations TO guiche_executor_reader;

GRANT SELECT (id, status)
    ON TABLE projects TO guiche_executor_reader;

GRANT SELECT (project_id, authorization_id, scope_action, target_type, normalized_value)
    ON TABLE authorization_scopes TO guiche_executor_reader;

GRANT SELECT (id, tool_key, enabled)
    ON TABLE tools TO guiche_executor_reader;

GRANT SELECT (id, tool_id, status, effect_class, risk_class)
    ON TABLE tool_versions TO guiche_executor_reader;

-- Do not add default privileges. When the authorizer gains a new query
-- dependency, review and grant only the required columns explicitly.
