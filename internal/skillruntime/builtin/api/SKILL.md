---
name: api-schema-review
description: Review user-provided OpenAPI and Swagger documents without contacting live endpoints.
domain: API
capability: api.schema_review
version: 1.0.0
---

# API Schema Review

## Purpose
Perform static analysis of user-supplied OpenAPI or Swagger JSON and YAML documents.

## Required input
- An Evidence ID in the current authorized Engagement.
- Registered capability: `api.schema_review`.

## Procedure
1. Read only the referenced Evidence through Evidence Store integrity checks.
2. Parse the JSON or YAML document, then declared API paths, methods, operation IDs, parameters, request/response schemas, servers and security requirements.
3. Check global and operation-level security declarations, but treat missing declarations as a schema observation, not proof that a live endpoint is unauthenticated.
4. Note dangerous or overly broad schema patterns, deprecated operations, undocumented responses and inconsistent versioning.
5. Identify coverage gaps that require separate, explicit authorization and runtime credentials.

## Output
- Facts linked to the exact Evidence ID and relevant path/method.
- Candidate issues with confidence and impact limitations.
- Coverage state only for schema criteria actually analyzed.

## Safety limits
Do not contact API servers, enumerate live endpoints, send requests, fuzz parameters, replay tokens or bypass authentication. A schema is not runtime proof.
