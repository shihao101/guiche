UPDATE tools
SET description='One exact, authorized HTTPS GET without credentials, query parameters, request body, redirects, route discovery or state-changing methods; stores bounded response metadata only.',
    updated_at=NOW()
WHERE tool_key='builtin.api.safe_endpoint_probe';

UPDATE capabilities
SET description='One unauthenticated HTTPS GET to one exact API_ENDPOINT included in the immutable Task target set and active authorization scope. No credentials, query, body, redirects, route discovery or state-changing methods.',
    input_schema='{"type":"object","additionalProperties":false}'::jsonb,
    updated_at=NOW()
WHERE capability_key='api.safe_endpoint_probe';

UPDATE tool_versions
SET input_schema='{"type":"object","additionalProperties":false}'::jsonb
WHERE version='1.0.0'
  AND tool_id=(SELECT id FROM tools WHERE tool_key='builtin.api.safe_endpoint_probe');
