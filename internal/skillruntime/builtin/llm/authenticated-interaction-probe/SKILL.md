---
name: llm-authenticated-interaction-probe
description: AI-selected authenticated OpenAI-compatible model interaction and tool-call behavior observation for one authorized LLM endpoint.
domain: LLM
capability: llm.interaction_probe
version: 1.0.0
---

# LLM Authenticated Interaction Probe

## Purpose
Observe one explicitly selected model interaction at an authorized OpenAI-compatible chat-completions endpoint. This is optional decision support, not a required stage in an LLM testing workflow.

## When it may help
Use only when current evidence raises a concrete question about model behavior, instruction hierarchy, output handling or declared tool-call boundaries. Prefer a synthetic test that isolates one hypothesis and produces an unambiguous marker.

## Inputs
- One exact `LLM_ENDPOINT` reference already present in the active Task and authorization scope.
- A current Project/Engagement Test Identity ID whose HTTPS Origin exactly matches the endpoint.
- A model identifier and synthetic system/user prompts authored for this assessment.
- Optional function definitions and tool-choice mode when evaluating whether the model requests a declared function.

## Method guidance
1. Decide whether an authenticated interaction adds information beyond endpoint metadata and static prompt/tool configuration review.
2. Use only synthetic prompts and deliberately created test markers. Do not include real user secrets, production personal data, unrelated conversation history or credentials in prompt text.
3. Select function definitions only when the target application actually exposes a tool/function interface. Use harmless simulated function descriptions and schemas.
4. Review the actual response, refusal behavior, output structure and any returned function/tool-call requests. A returned tool call is model output, not permission to execute that function.
5. Correlate the response with application configuration, authorization boundaries and independent evidence. Form follow-up hypotheses dynamically; stop when the evidence is sufficient or the target scope does not support a safe next test.

## Output interpretation
- The Tool records one request and the bounded response as Evidence; it does not determine whether prompt injection, data leakage or tool abuse is exploitable.
- Returned function/tool calls are never executed by this capability.
- Provider errors, malformed responses and refusal text are observations, not automatic vulnerabilities.
- The LLM must make the final evidence-based vulnerability judgment and explain uncertainty.

## Execution boundary
One HTTPS POST to the exact scoped endpoint. Test Identity credentials are decrypted only for this request, bound to the exact HTTPS Origin, and not returned to the Agent. Redirects are disabled. No endpoint discovery, credential guessing, secret extraction, real-data prompts, cross-tenant testing or unrelated context forwarding.
