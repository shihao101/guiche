-- Built-in Agent Profiles must not impose hidden workload ceilings.
-- A zero or omitted Operator budget means unlimited; authorization scope and
-- the Policy Engine remain the boundaries for what the Agent may test.
UPDATE agent_profiles
SET budget_defaults = '{}'::jsonb,
    updated_at = NOW()
WHERE project_id IS NULL
  AND is_dynamic = FALSE
  AND name IN (
    'WEB_SECURITY_SPECIALIST',
    'API_SECURITY_SPECIALIST',
    'CLOUD_SECURITY_SPECIALIST',
    'MOBILE_APP_SECURITY_SPECIALIST',
    'MINI_PROGRAM_SECURITY_SPECIALIST',
    'LLM_SECURITY_SPECIALIST',
    'GENERAL_EVIDENCE_ANALYST',
    'API_EVIDENCE_REVIEWER'
  );
