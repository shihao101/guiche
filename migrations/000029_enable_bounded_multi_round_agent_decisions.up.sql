-- Enable bounded evidence-driven Agent decision rounds. The Agent Worker
-- reserves one final analysis call, so at least two planning rounds require
-- more than two model calls. This migration only raises the ceiling for the
-- fixed built-in base Definitions; Dynamic Profiles still inherit and may
-- only narrow these values. Run-level budgets and Policy Engine gates remain
-- authoritative.
UPDATE agent_profiles
SET budget_defaults = budget_defaults || jsonb_build_object(
    'max_model_calls', 8,
    'max_tool_calls', 12,
    'max_iterations', 4,
    'max_duration_seconds', 900,
    'max_output_bytes', 1048576
),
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
    'GENERAL_EVIDENCE_ANALYST'
  );
