---
name: api-openapi-live-review
description: Retrieve one explicitly authorized OpenAPI or Swagger document URL and map declared API surface and security requirements.
domain: API
capability: api.openapi_document_review
version: 1.0.0
---

# Live OpenAPI Document Review

## Purpose
Use a single bounded live request to retrieve an API specification from an exact URL already included in the current authorized Task. This is a document-surface observation, not a test of the operations described by the document.

## When to use
- The Task includes one exact HTTPS API_ENDPOINT that appears to serve an OpenAPI 3.x or Swagger 2.0 document.
- The specification could answer a concrete question about declared paths, methods, request/response shapes, or authentication requirements.
- The information is not already present in trustworthy Evidence.

## Decision procedure
1. Decide whether fetching this exact document is relevant; do not invoke the capability merely because it is available.
2. Confirm the exact API_ENDPOINT is already in the Task target set and active authorization scope.
3. Invoke `api.openapi_document_review` once for that exact URL.
4. Review the returned path/method inventory, declared security schemes, anonymous operation declarations, and limitations.
5. Correlate the new Evidence with other API Evidence. Treat declared security as a hypothesis to validate, not proof of runtime enforcement.
6. Decide independently whether another capability or delegated specialist is needed, or whether the available Evidence is sufficient.

## Execution contract
- Exactly one unauthenticated HTTPS GET to the supplied document URL.
- No redirects, credentials, cookies, query parameters, request body, route discovery, operation requests, or external reference resolution.
- The response is bounded to 1 MiB. Only structural metadata and a content hash are retained; raw document content and example values are not returned.
- Documented paths are inventory data only. Never automatically request them or infer that they are authorized targets.

## Output interpretation
- Distinguish parsed OpenAPI 3.x / Swagger 2.0 documents from truncated, non-success, or unparseable responses.
- Distinguish explicitly anonymous operations, operations with declared security requirements, and operations whose security is unspecified.
- A document can be stale, incomplete, misleading, or different from deployed runtime behavior.
- Tool output is Evidence, not a vulnerability verdict. The AI remains responsible for deciding what it means and what to do next.
