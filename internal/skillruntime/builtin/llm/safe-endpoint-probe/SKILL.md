---
name: llm-safe-endpoint-probe
description: AI-selected unauthenticated endpoint observation for one explicitly authorized LLM endpoint.
domain: LLM
capability: llm.safe_endpoint_probe
version: 1.0.0
---

# LLM Safe Endpoint Probe

## Purpose
Observe reachability and response metadata for one exact LLM endpoint already present in the current Task and active authorization scope. This Skill is optional guidance, not a mandatory workflow and cannot grant authorization or override Policy Engine decisions.

## AI method selection
Choose GET, HEAD or OPTIONS only when the expected information gain justifies an unauthenticated request. Consider current endpoint evidence, documented API shape and unanswered questions. Do not invoke the probe simply because an LLM target exists.

## Execution
1. Confirm the exact typed `LLM_ENDPOINT` reference is in the immutable Task target set and active INCLUDE scope, and is not excluded.
2. Invoke `llm.safe_endpoint_probe` with an AI-selected `method` of GET, HEAD or OPTIONS.
3. Inspect status, selected response headers, JSON key names and captured-body hash. The raw response body is not returned.
4. Treat authentication challenges, unsupported methods and server errors as observations, not vulnerability conclusions.
5. Decide whether the available evidence justifies a separate authorized model-behavior assessment capability. This probe does not send prompts or invoke model tools.

## Output
- Exact endpoint reference and selected method.
- HTTP status, response metadata, JSON key names and body hash.
- Explicit limitations and follow-up hypotheses.
- Candidate observations only; the LLM determines whether evidence supports a vulnerability.

## Execution boundary
Exactly one HTTPS GET, HEAD or OPTIONS request to one exact LLM_ENDPOINT. No credentials, cookies, query parameters, request body, prompt, model invocation, tool call, redirect following, endpoint discovery or target expansion. Resource budgets are operator-configurable; authorization scope and Policy Engine decisions remain mandatory.
