---
name: web-tcp-service-fingerprint
description: AI-directed TCP service discovery for one explicitly authorized Web host.
domain: WEB
capability: web.tcp_service_fingerprint
version: 1.0.0
---

# Web TCP Service Fingerprint

## Purpose
Provide TCP service and version evidence for one exact host already authorized for the current Task. This Skill is advisory domain knowledge, not a mandatory workflow and cannot grant authorization or override Policy Engine decisions.

## AI-selected parameters
The Agent should choose parameters based on the target, current evidence, uncertainty and expected information gain:
- `ports`: required TCP port expression, such as `80,443`, `1-1024`, `22,80,443,8000-8100`, or `all`.
- `service_detection`: whether Nmap service/version detection is useful.
- `timing_template`: optional Nmap timing template from 0 through 5; choose deliberately for the authorized environment.
- `max_retries`: optional non-negative retry count.
- `host_timeout_seconds`: optional per-host timeout in seconds; zero or omitted means no additional per-host timeout.

Do not blindly select all ports or the most aggressive timing. Explain why the selected coverage is relevant. Reconsider parameters when new evidence changes the hypothesis. The Runtime and deployment configuration, not this Skill, govern resource budgets.

## Execution
1. Confirm the exact target reference against Task targets and active INCLUDE/EXCLUDE scope.
2. Invoke only `web.tcp_service_fingerprint` through Tool Gateway. The Executor resolves a domain to one IPv4 address and pins that address for execution.
3. Inspect the returned port set, service/version observations, exit status, output and timestamps as Tool Evidence.
4. Correlate observations with other authorized evidence. Banners and fingerprints are leads, not proof of vulnerability or exploitability.
5. Mark unexamined ports, UDP, other hosts, authenticated behavior and application-layer behavior as NOT_TESTED unless separate registered capabilities and authorization cover them.

## Output
- Selected TCP port expression and service/version observations with Evidence IDs.
- Coverage and fingerprint limitations.
- Candidate findings only; the LLM must assess evidence and determine vulnerability status.
- Coverage updates only for the exact host and ports actually examined.

## Execution boundary
This capability performs TCP connect scanning and optional service/version detection on one explicitly authorized host. No UDP scanning is performed by this capability. It does not accept arbitrary shell commands, executables, Nmap scripts, UDP flags, credential attacks or target expansion. Resource budgets and execution deadlines are operator-configurable; authorization scope and Policy Engine decisions remain mandatory.
