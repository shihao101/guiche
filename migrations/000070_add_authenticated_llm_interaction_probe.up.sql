INSERT INTO tools (id, tool_key, name, description, category, enabled)
VALUES (
    gen_random_uuid(),
    'builtin.llm.interaction_probe',
    'LLM Authenticated Interaction Probe',
    'One AI-authored OpenAI-compatible chat interaction against one exact authorized HTTPS LLM endpoint using a project-scoped origin-bound Test Identity. The response is evidence, not a verdict.',
    'LLM',
    TRUE
)
ON CONFLICT (tool_key) DO UPDATE
SET name=EXCLUDED.name, description=EXCLUDED.description, category=EXCLUDED.category,
    enabled=TRUE, updated_at=NOW();

INSERT INTO capabilities (
    id, capability_key, name, description, version,
    input_schema, output_schema, effect_class, risk_class, enabled
)
VALUES (
    gen_random_uuid(),
    'llm.interaction_probe',
    'LLM Authenticated Interaction Probe',
    'Send one explicitly authored OpenAI-compatible chat completion request to one exact HTTPS LLM_ENDPOINT included in the active Task scope. Uses an active Project and Engagement Test Identity bound to the exact HTTPS Origin. No redirects or unrelated conversation context.',
    '1.0.0',
    '{
      "type":"object",
      "additionalProperties":false,
      "required":["test_identity_id","model","system_prompt","user_prompt"],
      "properties":{
        "test_identity_id":{"type":"string","format":"uuid"},
        "model":{"type":"string","minLength":1},
        "system_prompt":{"type":"string","minLength":1},
        "user_prompt":{"type":"string","minLength":1},
        "max_output_tokens":{"type":"integer","minimum":1},
        "temperature":{"type":"number","minimum":0,"maximum":2},
        "tools":{"type":"array","items":{"type":"object"}},
        "tool_choice":{"type":"string","enum":["auto","none","required"]}
      }
    }'::jsonb,
    '{"type":"object","required":["status","capability","target_ref","request","response","limitations"]}'::jsonb,
    'CONTROLLED_ACTIVE',
    'R1',
    TRUE
)
ON CONFLICT (capability_key) DO UPDATE
SET name=EXCLUDED.name, description=EXCLUDED.description, version=EXCLUDED.version,
    input_schema=EXCLUDED.input_schema, output_schema=EXCLUDED.output_schema,
    effect_class=EXCLUDED.effect_class, risk_class=EXCLUDED.risk_class,
    enabled=TRUE, updated_at=NOW();

INSERT INTO tool_versions (
    id, tool_id, version, image_reference, image_digest,
    input_schema, output_schema, effect_class, risk_class,
    max_duration_seconds, max_output_bytes, resource_profile, status
)
SELECT gen_random_uuid(), tool.id, '1.0.0', 'builtin://guiche-core',
       'sha256:8d8a8c2e5b1d607ca744d58fce2f6c4e6a9f3dd02b29f4cc35a8c6f7d8e9a0b1',
       capability.input_schema, capability.output_schema,
       'CONTROLLED_ACTIVE', 'R1', 0, 0, '{}'::jsonb, 'ACTIVE'
FROM tools tool
JOIN capabilities capability ON capability.capability_key='llm.interaction_probe'
WHERE tool.tool_key='builtin.llm.interaction_probe'
ON CONFLICT (tool_id,version) DO UPDATE
SET input_schema=EXCLUDED.input_schema, output_schema=EXCLUDED.output_schema,
    effect_class=EXCLUDED.effect_class, risk_class=EXCLUDED.risk_class,
    max_duration_seconds=0, max_output_bytes=0, resource_profile='{}'::jsonb,
    status='ACTIVE';

INSERT INTO capability_tools (capability_id,tool_version_id,mapping_type)
SELECT capability.id,version.id,'IMPLEMENTATION'
FROM capabilities capability
JOIN tools tool ON tool.tool_key='builtin.llm.interaction_probe'
JOIN tool_versions version ON version.tool_id=tool.id AND version.version='1.0.0'
WHERE capability.capability_key='llm.interaction_probe'
ON CONFLICT DO NOTHING;

UPDATE agent_profiles
SET requested_capabilities = (
    SELECT jsonb_agg(capability ORDER BY capability)
    FROM (
        SELECT DISTINCT value AS capability
        FROM jsonb_array_elements_text(
            COALESCE(requested_capabilities,'[]'::jsonb) || '["llm.interaction_probe"]'::jsonb
        )
    ) capabilities
),
updated_at=NOW()
WHERE project_id IS NULL AND name='LLM_SECURITY_SPECIALIST';
