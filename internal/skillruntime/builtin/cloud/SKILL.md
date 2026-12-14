---
name: cloud-configuration-review
description: Statically review user-supplied cloud IAM, network and resource configuration evidence.
domain: CLOUD
capability: cloud.configuration_review
version: 1.0.0
---

# Cloud Configuration Review

## Purpose
Statically review user-supplied cloud IAM, network and resource configuration evidence.

## Required input
- User-uploaded JSON/YAML configuration or policy Evidence.
- Registered capability: `cloud.configuration_review`.

## Procedure
1. Verify Evidence integrity and identify the provider/file type where possible.
2. Inspect IAM actions, resources, principals, trust policies, public access settings, network CIDRs, encryption and logging declarations.
3. Flag wildcard permissions, world-open network rules and public resource settings as observations requiring provider-specific context.
4. Consider explicit deny rules, conditions, organization policies, inherited controls and environment boundaries before forming a hypothesis.
5. Record the exact file and JSON/YAML path for each observation.

## Output
- Observed configuration facts, assumptions and candidate findings separated.
- Evidence IDs and field paths on all claims.
- Unsupported provider semantics and missing context clearly stated.

## Safety limits
No cloud control-plane API calls, credential use, IAM mutation, secret retrieval, role assumption or resource changes. Static configuration findings are not confirmation of exploitability.
