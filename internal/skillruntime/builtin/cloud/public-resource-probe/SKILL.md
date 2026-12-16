---
name: cloud-public-resource-probe
description: Observe unauthenticated access to one exact authorized cloud resource URL without listing or downloading resource contents.
domain: CLOUD
capability: cloud.public_resource_probe
version: 1.0.0
---

# Cloud Public Resource Probe

## Purpose
Provide one live, unauthenticated observation of a specific cloud-hosted resource endpoint. This is a narrow public-resource exposure check, not cloud-account inventory or control-plane IAM analysis.

## When to use
- The current Task already contains one exact HTTPS CLOUD_RESOURCE_ENDPOINT.
- The endpoint is in the active INCLUDE authorization scope and does not overlap EXCLUDE scope.
- The AI has a concrete unanswered question about whether this exact resource responds without credentials.
- Existing Evidence does not already answer the question.

## AI decision guidance
Choose HEAD when response headers and status are sufficient. Choose GET only when an actual read observation is needed; the handler automatically adds Range: bytes=0-0 to minimize transfer. Decide whether the observation is relevant; do not call this capability merely because it is available. Afterward, interpret the result in the context of the exact resource and decide independently whether more evidence is needed.

## Execution contract
- Exactly one unauthenticated HTTPS HEAD or GET to the exact supplied CLOUD_RESOURCE_ENDPOINT.
- GET includes Range: bytes=0-0; response capture is capped at 64 KiB.
- No credentials, cookies, query parameters, request body, redirects, bucket/container listing, object enumeration, resource mutation or target expansion.
- Raw response body is never returned; only selected headers, status, byte count and SHA-256 are retained.
- Private, loopback and link-local targets are rejected by the shared outbound transport.

## Interpretation
- HTTP 200/206 means this exact unauthenticated request was accepted; it does not establish that an entire bucket/container is public.
- HTTP 401/403 means this request was denied; it does not establish that every resource is protected.
- HTTP 404/410 may indicate absence or concealment.
- Provider hints are header-derived and may be missing or spoofed.
- Tool output is Evidence, not a vulnerability verdict. The AI must correlate ownership, resource sensitivity and authorization context before judging impact.
