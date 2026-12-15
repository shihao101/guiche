-- Keep the delegated API reviewer capability set within the API parent's
-- immutable allowlist so the parent can safely delegate a real child Task.
INSERT INTO agent_profiles (
    id, name, domain, description, version, input_schema, output_schema,
    allowed_skills, requested_capabilities, budget_defaults, enabled
)
VALUES (
    gen_random_uuid(),
    'API_EVIDENCE_REVIEWER',
    'API',
    'Delegated API specialist for independent OpenAPI Evidence review and Coverage correlation.',
    '1.0.0',
    '{"type":"object"}'::jsonb,
    '{"type":"object"}'::jsonb,
    '[]'::jsonb,
    '["api.schema_review","evidence.analysis","coverage.review"]'::jsonb,
    '{"max_model_calls":4,"max_tool_calls":2,"max_iterations":3,"max_duration_seconds":180,"max_output_bytes":262144}'::jsonb,
    TRUE
)
ON CONFLICT (name) DO UPDATE
SET domain = EXCLUDED.domain,
    description = EXCLUDED.description,
    version = EXCLUDED.version,
    input_schema = EXCLUDED.input_schema,
    output_schema = EXCLUDED.output_schema,
    allowed_skills = EXCLUDED.allowed_skills,
    requested_capabilities = EXCLUDED.requested_capabilities,
    budget_defaults = EXCLUDED.budget_defaults,
    enabled = TRUE,
    updated_at = NOW();
