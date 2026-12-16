---
name: web-safe-endpoint-probe
description: Bounded live metadata observation for one exact authorized Web endpoint.
domain: WEB
capability: web.safe_endpoint_probe
version: 1.0.0
---

Use this capability when a specific Web path or response behavior needs a live observation. Choose GET, HEAD or OPTIONS based on the current hypothesis; there is no required order. Supply one exact HTTPS WEB_ENDPOINT already in the Task target set. No credentials, cookies, query parameters, request body or custom headers are used. No redirects are followed; there is no crawling or state-changing request. The result contains selected headers, response status, a bounded body hash and JSON structure metadata, not raw response values. Treat the observation as evidence for your own analysis, not as a vulnerability verdict; decide whether another method, endpoint or specialist is justified.
