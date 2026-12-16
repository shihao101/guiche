---
name: api-safe-endpoint-probe
description: Make one bounded unauthenticated HTTPS GET, HEAD or OPTIONS request selected by the AI to an exact API endpoint already authorized for the current Task.
domain: API
capability: api.safe_endpoint_probe
version: 1.2.0
---

# API Safe Endpoint Probe

## Purpose
Collect limited runtime metadata from one exact API endpoint using an AI-selected read-only HTTP method, without credentials, query parameters, request bodies or state-changing methods. This is a separate dynamic observation from static OpenAPI/Swagger review.

## Preconditions
- The Task must explicitly include the exact `API_ENDPOINT:https://...` reference in its immutable target set.
- The same exact API_ENDPOINT must be present in the active INCLUDE authorization scope and not overlap an EXCLUDE scope.
- The endpoint must be HTTPS and contain no embedded credentials, query string or fragment.
- The Agent Task must include `api.safe_endpoint_probe` in its immutable capability allowlist.

## Procedure
1. Decide whether this live observation answers an open assessment question. Existing static schema Evidence may help choose a method, but it is optional context—not a mandatory prerequisite or fixed stage.
2. Select one exact API endpoint from Task targets; do not derive sibling paths, enumerate routes or expand to the API host.
3. Choose GET, HEAD or OPTIONS based on the current assessment question, then invoke `api.safe_endpoint_probe` once for that exact API_ENDPOINT with the selected `method` parameter. The handler sends only that one method, without credentials, cookies, query parameters or request body.
4. Record status code, selected response headers, bounded response-body hash, JSON top-level key names and the handler's bounded JSON structure metadata. The structure metadata contains field paths, JSON types, object key names and array sampling counts only. Simple identifier keys use dot paths (for example `$.account.id`); keys containing punctuation or spaces use quoted bracket paths (for example `$["profile.name"]["access/token"]`). Top-level key inventory is sorted and limited to the first 100 keys.
5. Correlate unauthenticated 401/403/2xx behavior with the static schema and other evidence. A 2xx response alone does not prove broken authorization.
6. Return coverage only for the exact endpoint and the exact unauthenticated method actually observed. Do not generalize one method's result to other methods or routes.

## Output interpretation
- 401/403 is evidence that this exact unauthenticated request was challenged or denied; it does not prove all routes are protected.
- 2xx is an observation requiring operation semantics and data sensitivity review; do not infer unauthorized data access without examining authorized evidence.
- 3xx is recorded without following the redirect.
- A response hash, JSON key names and JSON type structure do not reveal response values and are not proof of sensitive-data exposure. Interpret `json_shape_status` explicitly: `COMPLETE` means the full captured body parsed as JSON; `UNAVAILABLE_NON_JSON` means it was not valid JSON; `UNAVAILABLE_TRUNCATED` means the response exceeded the capture limit and no partial structure is asserted.

## Safety limits
One HTTPS GET, HEAD or OPTIONS request only, selected by the AI. No credentials, tokens, cookies, query strings, request body, custom headers, POST/PUT/PATCH/DELETE/TRACE/CONNECT, redirect following, route discovery, parameter fuzzing, replay, brute force, state changes, exploit payloads or target expansion. JSON structure traversal is limited to 128 nodes, 5 levels, 32 keys per object and 3 sampled elements per array; omitted counts/depth limits are reported. No raw response body or response values are retained. The current shared outbound HTTP transport permits public-routable HTTPS hosts only; private, loopback and link-local targets require a future scope-aware isolated executor and are not probed by this handler.
