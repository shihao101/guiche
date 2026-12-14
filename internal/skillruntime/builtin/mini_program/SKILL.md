---
name: mini-program-static-review
description: Review user-supplied mini-program packages and configuration without network access.
domain: MINI_PROGRAM
capability: mini_program.surface_review
version: 1.0.0
---

# Mini Program Static Review

## Purpose
Review user-supplied mini-program packages and configuration files.

## Required input
- Uploaded mini-program package or JSON configuration Evidence.
- Registered capability: `mini_program.surface_review`.

## Procedure
1. Verify Evidence integrity and inspect the package index.
2. Parse app configuration, page routes, subpackages, request-domain declarations, debug settings and URL-check configuration where present.
3. Compare declared network domains with the supplied authorized scope only; do not infer ownership or authorization.
4. Identify exposed configuration values as potential information disclosure only after confirming they are not placeholders or public identifiers.
5. Mark runtime API authorization, server-side access control and client behavior as NOT_TESTED unless separate approved evidence exists.

## Output
- Facts linked to configuration Evidence and file paths.
- Candidate findings with confidence and limitations.
- Coverage updates only for static criteria actually analyzed.

## Safety limits
No mini-program runtime launch, account login, network request, server enumeration or attempt to bypass platform controls.
