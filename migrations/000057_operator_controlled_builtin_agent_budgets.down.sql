-- Restore the pre-000057 defaults for the profiles whose budgets were
-- still non-zero after migration 000056. The six domain specialists and the
-- General Evidence Analyst remain at the zero/unlimited values established
-- by migration 000056.
UPDATE agent_profiles
SET budget_defaults = CASE name
    WHEN 'SUPERVISOR' THEN '{"max_iterations":4,"max_model_calls":8}'::jsonb
    WHEN 'PLANNER_SPECIALIST' THEN '{"max_iterations":2,"max_model_calls":4}'::jsonb
    WHEN 'API_EVIDENCE_REVIEWER' THEN
        '{"max_model_calls":4,"max_tool_calls":2,"max_iterations":2,"max_duration_seconds":180,"max_output_bytes":262144}'::jsonb
    ELSE budget_defaults
END,
updated_at = NOW()
WHERE project_id IS NULL
  AND is_dynamic = FALSE
  AND name IN ('SUPERVISOR','PLANNER_SPECIALIST','API_EVIDENCE_REVIEWER');
