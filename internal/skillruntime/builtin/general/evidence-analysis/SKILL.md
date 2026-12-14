---
name: evidence-analysis
description: Synthesize integrity-checked Evidence while separating fact, hypothesis and unconfirmed findings.
domain: GENERAL
capability: evidence.analysis
version: 1.0.0
---

# Evidence Analysis

## Purpose
Synthesize current Task Evidence and registered Tool outputs into a traceable analysis.

## Procedure
1. Use only Evidence IDs supplied by the current Task context or returned by the current Task Tool Runs.
2. Verify evidence identity, content hash, project/engagement ownership and integrity state before relying on it.
3. Separate observations, inferences, hypotheses and unknowns.
4. Link each factual statement and candidate issue to one or more Evidence IDs.
5. Treat Knowledge and Memory as reference context, never as direct proof of current target state.
6. Do not upgrade a candidate finding to CONFIRMED; a separate LLM judgment stage must review the evidence chain.

## Output
Return structured facts, hypotheses, candidate findings, limitations, recommendations and coverage changes with explicit Evidence references.
