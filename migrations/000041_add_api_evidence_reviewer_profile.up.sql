-- Keep the delegated API reviewer capability set within the API parent's
-- immutable allowlist so the parent can safely delegate a real child Task.
-- Migration 000028 replaced the global name constraint with a partial unique
-- index for global profiles, so use a guarded INSERT rather than ON CONFLICT.
INSERT INTO agent_profiles (
    id, name, domain, description, version, input_schema, output_schema,
    allowed_skills, requested_capabilities, budget_defaults, enabled
)
SELECT
    gen_random_uuid(),
    'API_EVIDENCE_REVIEWER',
    'API',
    'Delegated API specialist for independent OpenAPI Evidence review and Coverage correlation.',
    '1.0.0',
    '{"type":"object"}'::jsonb,
    '{"type":"object"}'::jsonb,
    '[]'::jsonb,
    '["api.schema_review","evidence.analysis","coverage.review"]'::jsonb,
    '{"max_model_calls":4,"max_tool_calls":2,"max_iterations":2,"max_duration_seconds":180,"max_output_bytes":262144}'::jsonb,
    TRUE
WHERE NOT EXISTS (
    SELECT 1 FROM agent_profiles
    WHERE name = 'API_EVIDENCE_REVIEWER' AND project_id IS NULL
);

-- The API parent must retain enough bounded model-call budget after its first
-- planning decision to reserve a child budget and still analyze the combined
-- parent/child Evidence and run its independent Finding Judge.
UPDATE agent_profiles
SET budget_defaults = jsonb_set(
        COALESCE(budget_defaults, '{}'::jsonb),
        '{max_model_calls}',
        '8'::jsonb,
        TRUE
    ),
    updated_at = NOW()
WHERE name = 'API_SECURITY_SPECIALIST' AND project_id IS NULL;
