---
name: web-tcp-service-fingerprint
description: Choose a bounded TCP service-fingerprint profile for one explicitly authorized Web host.
domain: WEB
capability: web.tcp_service_fingerprint
version: 1.0.0
---

# Web TCP Service Fingerprint

## Purpose
Use the registered Kali Nmap capability to identify TCP services on one exact host already authorized for the current Task. This Skill provides procedural guidance only; it cannot grant authorization or override Policy Engine decisions.

## Required input
- Exactly one target reference already present in the immutable Task target set.
- The same exact target reference in the active INCLUDE authorization scope.
- A single IP, DOMAIN or SUBDOMAIN scope; IP ranges and CIDRs are not accepted by this capability.
- Registered capability: `web.tcp_service_fingerprint`.

## Profile selection
- Prefer `tcp-top100` for initial service discovery and routine assessments. This is the default.
- Select `tcp-top1000` only when broader TCP port coverage is materially useful and the Task's remaining time/model/tool budgets permit it.
- The profile parameter is an enum, not a command line. Never supply Nmap flags, port lists, scripts, shell fragments, alternate executables or arbitrary command text.
- Do not repeat the same profile against the same target without new evidence or a materially changed user instruction.

## Procedure
1. Confirm the exact target reference against Task targets and active INCLUDE/EXCLUDE scope.
2. Invoke only `web.tcp_service_fingerprint` through Tool Gateway. Let the Executor resolve an authorized domain to exactly one IPv4 address and pin that address for execution.
3. Record the returned command profile, resolved address, exit status, bounded stdout/stderr and timestamps as Tool Evidence.
4. Correlate service/version observations with other authorized evidence. Treat banners and fingerprints as leads, not proof of vulnerability or exploitability.
5. Mark UDP services, other hosts, ranges, untested ports, authenticated behavior and application-layer vulnerabilities as NOT_TESTED unless separate registered capabilities and authorization cover them.

## Output
- Observed TCP ports and service/version signals with Evidence IDs.
- False-positive and fingerprinting limitations.
- Candidate findings only; never confirm a vulnerability in this Skill.
- Coverage updates only for the exact ports/profile actually examined.

## Safety limits
No UDP scanning, OS detection beyond the registered profile, NSE scripts, exploit payloads, brute force, credential attacks, evasion, rate stress, DoS, arbitrary shell commands or target expansion. The Executor's reviewed command, retries, timeout, resource caps and output limits are immutable.
