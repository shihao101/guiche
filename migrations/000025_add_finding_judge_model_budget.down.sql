UPDATE agent_profiles
SET budget_defaults = jsonb_set(
    COALESCE(budget_defaults, '{}'::jsonb),
    '{max_model_calls}',
    '2'::jsonb,
    TRUE
),
updated_at = NOW()
WHERE enabled = TRUE
  AND budget_defaults ? 'max_model_calls';
