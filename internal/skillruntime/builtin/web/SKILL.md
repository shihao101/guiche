---
name: web-passive-surface-review
description: Review one authorized Web origin using bounded passive metadata collection.
domain: WEB
capability: web.passive_surface_review
version: 1.0.0
---

# Web Passive Surface Review

## Purpose
Review a single exact, user-authorized Web origin using passive metadata collection only.

## Required input
- One exact target reference already present in the Task and active INCLUDE authorization scope.
- Existing Engagement context and any user-supplied evidence.
- Registered capability: `web.passive_surface_review`.

## Procedure
1. Re-check the exact target reference against the Task target set and active INCLUDE/EXCLUDE authorization scope.
2. Use the registered Tool Gateway handler only. The V1 handler makes one HTTPS GET request to the exact origin, does not follow redirects, and does not crawl links or forms.
3. Record the response status, content type, selected security headers, title/description metadata, bounded body excerpt and body hash as Evidence.
4. Distinguish absence of a response header from proof of an exploitable vulnerability. Consider reverse proxies, application routes and deployment-specific controls.
5. Mark untested paths, subdomains, authenticated routes and dynamic behavior as NOT_TESTED or BLOCKED.

## Output
- Directly observed facts linked to Evidence IDs.
- Hypotheses separated from facts.
- Candidate findings only; never confirm a vulnerability in this Skill.
- Coverage updates only for criteria actually examined.

## Safety limits
No crawling, directory brute force, exploit payloads, form submission, authentication guessing, rate stress, destructive request or denial-of-service testing. Do not add targets.
