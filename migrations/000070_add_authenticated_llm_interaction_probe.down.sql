DELETE FROM capability_tools mapping
USING capabilities capability
WHERE mapping.capability_id=capability.id
  AND capability.capability_key='llm.interaction_probe';

DELETE FROM capabilities WHERE capability_key='llm.interaction_probe';
DELETE FROM tools WHERE tool_key='builtin.llm.interaction_probe';

UPDATE agent_profiles
SET requested_capabilities = COALESCE((
    SELECT jsonb_agg(value ORDER BY value)
    FROM jsonb_array_elements_text(COALESCE(requested_capabilities,'[]'::jsonb)) item(value)
    WHERE value <> 'llm.interaction_probe'
),'[]'::jsonb),
updated_at=NOW()
WHERE project_id IS NULL AND name='LLM_SECURITY_SPECIALIST';
