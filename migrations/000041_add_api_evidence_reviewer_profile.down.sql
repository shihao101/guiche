-- Keep historical Agent Run foreign keys valid when rolling back the profile seed.
UPDATE agent_profiles SET enabled = FALSE, updated_at = NOW()
WHERE name = 'API_EVIDENCE_REVIEWER' AND project_id IS NULL;

-- Restore the original API specialist model-call ceiling from migration 000022.
UPDATE agent_profiles
SET budget_defaults = jsonb_set(
        COALESCE(budget_defaults, '{}'::jsonb),
        '{max_model_calls}',
        '2'::jsonb,
        TRUE
    ),
    updated_at = NOW()
WHERE name = 'API_SECURITY_SPECIALIST' AND project_id IS NULL;
