INSERT INTO capabilities (
    id, capability_key, name, description, version,
    input_schema, output_schema, effect_class, risk_class, enabled
)
VALUES
(gen_random_uuid(), 'web.passive_surface_review', 'Web Passive Surface Review',
 'One exact-target, single-request HTTPS metadata and security-header review with no crawling or state-changing requests.',
 '1.0.0', '{"type":"object","additionalProperties":false}'::jsonb,
 '{"type":"object"}'::jsonb, 'READ_ONLY', 'R0', TRUE),
(gen_random_uuid(), 'api.schema_review', 'API Schema Review',
 'Static review of user-supplied OpenAPI or Swagger JSON documents without contacting the API endpoint.',
 '1.0.0', '{"type":"object","additionalProperties":false}'::jsonb,
 '{"type":"object"}'::jsonb, 'READ_ONLY', 'R0', TRUE),
(gen_random_uuid(), 'cloud.configuration_review', 'Cloud Configuration Review',
 'Static review of user-supplied cloud policy and configuration files.',
 '1.0.0', '{"type":"object","additionalProperties":false}'::jsonb,
 '{"type":"object"}'::jsonb, 'READ_ONLY', 'R0', TRUE),
(gen_random_uuid(), 'mobile.app_structure_review', 'Mobile App Static Review',
 'Static indexing and metadata review of user-supplied APK or IPA archives.',
 '1.0.0', '{"type":"object","additionalProperties":false}'::jsonb,
 '{"type":"object"}'::jsonb, 'READ_ONLY', 'R0', TRUE),
(gen_random_uuid(), 'mini_program.surface_review', 'Mini Program Static Review',
 'Static review of user-supplied mini-program packages and configuration.',
 '1.0.0', '{"type":"object","additionalProperties":false}'::jsonb,
 '{"type":"object"}'::jsonb, 'READ_ONLY', 'R0', TRUE),
(gen_random_uuid(), 'llm.application_surface_review', 'LLM Application Static Review',
 'Static review of user-supplied LLM application configuration, prompts, tool declarations and guardrails.',
 '1.0.0', '{"type":"object","additionalProperties":false}'::jsonb,
 '{"type":"object"}'::jsonb, 'READ_ONLY', 'R0', TRUE),
(gen_random_uuid(), 'evidence.analysis', 'Evidence Static Analysis',
 'Extract and analyze structured information from evidence already attached to the current Engagement.',
 '1.0.0', '{"type":"object","additionalProperties":false}'::jsonb,
 '{"type":"object"}'::jsonb, 'READ_ONLY', 'R0', TRUE),
(gen_random_uuid(), 'coverage.review', 'Coverage Review',
 'Read current coverage items and identify planned, untested, blocked and completed criteria.',
 '1.0.0', '{"type":"object","additionalProperties":false}'::jsonb,
 '{"type":"object"}'::jsonb, 'READ_ONLY', 'R0', TRUE),
(gen_random_uuid(), 'report.generation', 'Report Draft Context',
 'Prepare a report draft context from existing findings, evidence and coverage without confirming vulnerabilities.',
 '1.0.0', '{"type":"object","additionalProperties":false}'::jsonb,
 '{"type":"object"}'::jsonb, 'READ_ONLY', 'R0', TRUE)
ON CONFLICT (capability_key) DO UPDATE
SET name = EXCLUDED.name,
    description = EXCLUDED.description,
    version = EXCLUDED.version,
    input_schema = EXCLUDED.input_schema,
    output_schema = EXCLUDED.output_schema,
    effect_class = EXCLUDED.effect_class,
    risk_class = EXCLUDED.risk_class,
    enabled = TRUE,
    updated_at = NOW();

INSERT INTO capability_tools (capability_id, tool_version_id, mapping_type)
SELECT capability.id, version.id, 'IMPLEMENTATION'
FROM capabilities capability
JOIN tools tool ON tool.tool_key = CASE capability.capability_key
    WHEN 'web.passive_surface_review' THEN 'builtin.web.passive_metadata'
    WHEN 'api.schema_review' THEN 'builtin.api.schema_review'
    WHEN 'cloud.configuration_review' THEN 'builtin.cloud.configuration_review'
    WHEN 'mobile.app_structure_review' THEN 'builtin.mobile.static_review'
    WHEN 'mini_program.surface_review' THEN 'builtin.mini_program.static_review'
    WHEN 'llm.application_surface_review' THEN 'builtin.llm.application_review'
    WHEN 'evidence.analysis' THEN 'builtin.evidence.analysis'
    WHEN 'coverage.review' THEN 'builtin.coverage.review'
    WHEN 'report.generation' THEN 'builtin.report.draft'
END
JOIN tool_versions version ON version.tool_id = tool.id AND version.version = '1.0.0'
WHERE capability.capability_key IN (
    'web.passive_surface_review','api.schema_review','cloud.configuration_review',
    'mobile.app_structure_review','mini_program.surface_review','llm.application_surface_review',
    'evidence.analysis','coverage.review','report.generation'
)
ON CONFLICT DO NOTHING;

INSERT INTO agent_profiles (
    id, name, domain, description, version, input_schema, output_schema,
    allowed_skills, requested_capabilities, budget_defaults, enabled
)
VALUES
(gen_random_uuid(), 'WEB_SECURITY_SPECIALIST', 'WEB',
 'Specialist Agent for bounded passive Web surface review, header analysis and Evidence correlation.',
 '1.0.0', '{"type":"object"}'::jsonb, '{"type":"object"}'::jsonb,
 '[]'::jsonb, '["web.passive_surface_review","evidence.analysis","coverage.review"]'::jsonb,
 '{"max_model_calls":2,"max_tool_calls":4,"max_iterations":3,"max_duration_seconds":180,"max_output_bytes":524288}'::jsonb, TRUE),
(gen_random_uuid(), 'API_SECURITY_SPECIALIST', 'API',
 'Specialist Agent for OpenAPI and Swagger schema review, authorization requirements and API evidence analysis.',
 '1.0.0', '{"type":"object"}'::jsonb, '{"type":"object"}'::jsonb,
 '[]'::jsonb, '["api.schema_review","evidence.analysis","coverage.review"]'::jsonb,
 '{"max_model_calls":2,"max_tool_calls":4,"max_iterations":3,"max_duration_seconds":180,"max_output_bytes":524288}'::jsonb, TRUE),
(gen_random_uuid(), 'CLOUD_SECURITY_SPECIALIST', 'CLOUD',
 'Specialist Agent for static cloud IAM, network and resource configuration review.',
 '1.0.0', '{"type":"object"}'::jsonb, '{"type":"object"}'::jsonb,
 '[]'::jsonb, '["cloud.configuration_review","evidence.analysis","coverage.review"]'::jsonb,
 '{"max_model_calls":2,"max_tool_calls":4,"max_iterations":3,"max_duration_seconds":180,"max_output_bytes":524288}'::jsonb, TRUE),
(gen_random_uuid(), 'MOBILE_APP_SECURITY_SPECIALIST', 'MOBILE_APP',
 'Specialist Agent for static Android and iOS package structure review.',
 '1.0.0', '{"type":"object"}'::jsonb, '{"type":"object"}'::jsonb,
 '[]'::jsonb, '["mobile.app_structure_review","evidence.analysis","coverage.review"]'::jsonb,
 '{"max_model_calls":2,"max_tool_calls":4,"max_iterations":3,"max_duration_seconds":180,"max_output_bytes":524288}'::jsonb, TRUE),
(gen_random_uuid(), 'MINI_PROGRAM_SECURITY_SPECIALIST', 'MINI_PROGRAM',
 'Specialist Agent for static mini-program package and manifest review.',
 '1.0.0', '{"type":"object"}'::jsonb, '{"type":"object"}'::jsonb,
 '[]'::jsonb, '["mini_program.surface_review","evidence.analysis","coverage.review"]'::jsonb,
 '{"max_model_calls":2,"max_tool_calls":4,"max_iterations":3,"max_duration_seconds":180,"max_output_bytes":524288}'::jsonb, TRUE),
(gen_random_uuid(), 'LLM_SECURITY_SPECIALIST', 'LLM',
 'Specialist Agent for static LLM application prompt, tool and guardrail configuration review.',
 '1.0.0', '{"type":"object"}'::jsonb, '{"type":"object"}'::jsonb,
 '[]'::jsonb, '["llm.application_surface_review","evidence.analysis","coverage.review"]'::jsonb,
 '{"max_model_calls":2,"max_tool_calls":4,"max_iterations":3,"max_duration_seconds":180,"max_output_bytes":524288}'::jsonb, TRUE),
(gen_random_uuid(), 'GENERAL_EVIDENCE_ANALYST', 'GENERAL',
 'General Agent for cross-domain Evidence synthesis, coverage review and report context assembly.',
 '1.0.0', '{"type":"object"}'::jsonb, '{"type":"object"}'::jsonb,
 '[]'::jsonb, '["evidence.analysis","coverage.review","report.generation"]'::jsonb,
 '{"max_model_calls":2,"max_tool_calls":2,"max_iterations":2,"max_duration_seconds":120,"max_output_bytes":262144}'::jsonb, TRUE)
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
