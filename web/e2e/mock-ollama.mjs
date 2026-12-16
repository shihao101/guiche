import { createServer } from "node:http";

const port = Number(process.env.GQ_E2E_OLLAMA_PORT ?? 11434);
const modelName = "guiche-e2e:latest";

function json(response, status, payload) {
  response.writeHead(status, { "content-type": "application/json" });
  response.end(JSON.stringify(payload));
}

function answer(system, user) {
  let parsedUser = {};
  try { parsedUser = JSON.parse(user); } catch { /* request may contain non-JSON prompt text */ }
  if (system.includes("You are the Guiche AI security assessment Planner.") ||
      (parsedUser.objective && parsedUser.target_inventory && parsedUser.available_capabilities)) {
    return {
      plan_title: "Authorized API schema assessment",
      objective: "Review the exact authorized API schema fixture.",
      reasoning_summary: "The plan uses only the exact included API endpoint and a read-only schema review capability.",
      tasks: [{
        temp_id: "api-schema-review",
        title: "Review supplied OpenAPI schema",
        description: "Parse the user-supplied OpenAPI JSON document and record observed operations and declared security requirements.",
        domain: "API",
        target_refs: ["API_ENDPOINT:https://api.example.com/openapi.json"],
        priority: "HIGH",
        suggested_agent_role: "API_SECURITY_SPECIALIST",
        required_capabilities: ["api.schema_review"],
        dependencies: [],
        completion_criteria: [
          "Record declared operations and security requirements from the supplied schema.",
          "Identify untested areas and limitations in the supplied schema."
        ]
      }],
      coverage_goals: ["API"],
      blocked_questions: [],
      completion_conditions: ["The supplied OpenAPI fixture has been parsed and every criterion has a recorded status."]
    };
  }

  if (system.includes("You are a Guiche specialist security Agent executing one bounded Task.") ||
      (parsedUser.task && parsedUser.existing_evidence && parsedUser.prior_tool_results)) {
    const payload = JSON.parse(user);
    const decisionRound = Number(payload.decision_round ?? payload.decisionRound ?? 0);
    if (!payload.task?.id || !Array.isArray(payload.existing_evidence) ||
        payload.existing_evidence.length === 0 || !Number.isFinite(decisionRound) || decisionRound < 0) {
      throw new Error("Agent context lacks the assigned Task, Evidence or valid decision round");
    }
    const priorToolResults = payload.prior_tool_results ?? [];
    const completedResult = priorToolResults.find(item => item.status === "COMPLETED" && item.evidence_id);
    const completed = Boolean(completedResult);
    const blockedResult = priorToolResults.find(item =>
      ["BLOCKED", "FAILED", "CANCELLED"].includes(String(item.status ?? "").toUpperCase()) ||
      item.error_code || item.blocked_reason
    ) ?? ((payload.blocked_reasons ?? []).length > 0
      ? { blocked_reason: payload.blocked_reasons[0] }
      : null);

    const taskDomain = String(payload.task.domain ?? "").toUpperCase();
    const taskRole = String(
      payload.agent_profile_name ||
      payload.agent_profile?.proposed_role ||
      payload.task.agent_role ||
      payload.agent_profile?.base_definition ||
      ""
    ).toUpperCase();
    const normalizedTaskRole = taskRole.replace(/[^A-Z0-9]/g, "");
    const isAPIEvidenceReviewer = normalizedTaskRole === "APIEVIDENCEREVIEWER";
    console.log(JSON.stringify({
      event: "agent_decision",
      task_id: payload.task.id,
      profile_name: payload.agent_profile_name ?? taskRole,
      decision_round: decisionRound,
      prior_tool_results: priorToolResults.map(item => ({
        status: item.status, capability_key: item.capability_key,
        evidence_id: item.evidence_id, error_code: item.error_code,
        blocked_reason: item.blocked_reason
      })),
      allowed_capabilities: payload.allowed_capabilities ?? []
    }));
    // Exercise collaboration based on the eligible capability set, not a
    // hard-coded parent profile name or capitalization of domain metadata.
    if (taskDomain === "API" && !isAPIEvidenceReviewer && decisionRound <= 1) {
      const eligible = (payload.available_agent_roles ?? []).some(role => role.name === "API_EVIDENCE_REVIEWER");
      if (!eligible) throw new Error("API_EVIDENCE_REVIEWER is not available to this authorized API Agent: role=" + payload.task.agent_role + "; allowed=" + JSON.stringify(payload.allowed_capabilities) + "; available=" + JSON.stringify(payload.available_agent_roles));
      return {
        reasoning_summary: "The parent Agent will independently review the schema and delegate a second bounded review to an API specialist.",
        capability_calls: [{
          capability_key: "api.schema_review",
          target_refs: payload.task.target_refs,
          evidence_ids: [payload.existing_evidence[0].evidence_id],
          parameters: {}
        }],
        delegation_requests: [{
          child_role: "API_EVIDENCE_REVIEWER",
          objective: "Independently review the supplied API schema Evidence and correlate its authentication coverage.",
          required_capabilities: ["api.schema_review"],
          target_refs: payload.task.target_refs,
          dependency_task_ids: [],
          context_references: [{ type: "EVIDENCE_SET", reference: "engagement-current-evidence" }],
          expected_output: { summary: "Independent API schema review with Evidence-linked observations.", evidence_refs: "Evidence IDs only." },
          proposed_budget: {
            max_duration_seconds: 180, max_iterations: 3, max_tool_calls: 2,
            max_model_calls: 4, max_retries: 1, max_concurrency: 1, max_output_bytes: 262144,
            max_cpu_millis: 10000, max_memory_bytes: 16777216, max_disk_bytes: 8388608
          },
          completion_criteria: [
            "Independently parse the supplied API schema and cite the resulting Tool Evidence.",
            "Identify authentication coverage limitations without claiming runtime behavior."
          ]
        }],
        blocked_reasons: []
      };
    }
    if (isAPIEvidenceReviewer) {
      if (completed || blockedResult) {
        const parent = (payload.related_agent_runs ?? []).find(item => item.agent_run_id);
        if (!parent) throw new Error("Delegated API reviewer cannot discover its related parent Agent");
        const blockedSummary = String(blockedResult?.blocked_reason ?? blockedResult?.error_code ?? "The previous Capability call was blocked.");
        const summary = completed
          ? "Independent API schema review completed."
          : "The independent API schema Tool call was blocked (" + blockedSummary + "); the reviewer examined supplied existing Evidence and returned the blocker for parent replanning.";
        return {
          reasoning_summary: completed
            ? "The independent schema review is complete; send its Evidence reference to the parent for correlation."
            : "The attempted schema review was blocked; report the blocker and let the parent Agent replan instead of repeating it.",
          capability_calls: [],
          messages_to_send: [{
            receiver_agent_run_id: parent.agent_run_id,
            message_type: "RESULT_READY",
            content_schema: "agent_message_v1",
            content: {
              summary,
              evidence_refs: completed ? [completedResult.evidence_id] : (payload.existing_evidence ?? []).map(item => item.evidence_id).filter(Boolean)
            },
            trust_classification: { claims: "UNVERIFIED", evidence_references: "REFERENCE_ONLY" },
            idempotency_key: "e2e-api-review-result-" + payload.task.id,
            expires_in_seconds: 3600
          }],
          blocked_reasons: []
        };
      }
      return {
        reasoning_summary: "The delegated API reviewer independently invokes the approved read-only schema review on supplied Evidence.",
        capability_calls: [{
          capability_key: "api.schema_review",
          target_refs: payload.task.target_refs,
          evidence_ids: [payload.existing_evidence[0].evidence_id],
          parameters: {}
        }],
        blocked_reasons: []
      };
    }
    if (blockedResult) {
      return {
        reasoning_summary: "The previous Capability call was blocked; do not repeat it without new evidence or authorization. Surface the blocker for parent replanning.",
        capability_calls: [],
        blocked_reasons: [blockedResult.blocked_reason ?? blockedResult.error_code ?? "The previous Capability call was blocked."]
      };
    }
    if (completed) {
      return {
        reasoning_summary: "The new Tool Evidence answers the assigned schema-review question; no additional approved Capability call is useful for this Task.",
        capability_calls: [],
        blocked_reasons: []
      };
    }
    return {
      reasoning_summary: "No completed Tool Evidence exists yet; call the approved static API schema review capability on the supplied Evidence.",
      capability_calls: [{
        capability_key: "api.schema_review",
        target_refs: payload.task.target_refs,
        evidence_ids: [payload.existing_evidence[0].evidence_id],
        parameters: {}
      }],
      blocked_reasons: []
    };
  }

  if (system.includes("You are the Guiche Evidence Analyst for one completed tool-evidence collection phase.") ||
      (parsedUser.task && parsedUser.available_evidence && parsedUser.tool_results)) {
    const payload = JSON.parse(user);
    const profileName = String(payload.agent_profile_name ?? "").toUpperCase().replace(/[^A-Z0-9]/g, "");
    const isDelegatedChild = Boolean(payload.task?.parent_task_id) || profileName === "APIEVIDENCEREVIEWER";
    if (!payload.task?.id || (!isDelegatedChild && (payload.coverage_test_cases ?? []).length < 2)) {
      throw new Error("Evidence Analyst context lacks Task or Coverage cases");
    }
    const toolResults = payload.tool_results ?? [];
    const completed = toolResults.find(item => item.status === "COMPLETED" && item.evidence_id);
    const availableEvidence = payload.available_evidence ?? [];
    const evidenceID = completed?.evidence_id ?? availableEvidence[0]?.evidence_id;
    console.log(JSON.stringify({
      event: "evidence_analysis",
      task_id: payload.task.id,
      profile_name: payload.agent_profile_name ?? "",
      tool_results: toolResults.map(item => ({
        status: item.status, capability_key: item.capability_key,
        evidence_id: item.evidence_id, error_code: item.error_code,
        blocked_reason: item.blocked_reason
      })),
      available_evidence_ids: availableEvidence.map(item => item.evidence_id).filter(Boolean)
    }));
    if (!evidenceID) throw new Error("Evidence Analyst context lacks any usable Evidence");
    return {
      status: "COMPLETED",
      summary: completed
        ? "The supplied OpenAPI fixture was parsed and a candidate observation was recorded for independent review."
        : "The Agent analyzed existing Evidence after its attempted Tool call was blocked; the result remains evidence-constrained.",
      facts: [{
        statement: "The OpenAPI document declares GET /profile but does not declare an operation-level or global security requirement.",
        evidence_ids: [evidenceID],
        confidence: "HIGH"
      }],
      hypotheses: [],
      candidate_findings: [{
        title: "API operation has no declared security requirement",
        domain: "API",
        category: "AUTHENTICATION",
        severity: "LOW",
        confidence: "MEDIUM",
        description: "The supplied API schema does not declare an authentication or authorization requirement for GET /profile.",
        impact: "The schema alone cannot establish whether the running endpoint enforces authentication.",
        remediation: "Verify runtime authentication controls under separate authorization and document the intended requirement in the API schema.",
        evidence_ids: [evidenceID]
      }],
      evidence_ids: [evidenceID],
      coverage_updates: isDelegatedChild ? [] : [
        {
          domain: "API",
          test_case_key: payload.coverage_test_cases[0].test_case_key,
          status: "CANDIDATE_FOUND",
          reason: "Schema Evidence supports a candidate requiring independent runtime review.",
          evidence_id: evidenceID
        },
        {
          domain: "API",
          test_case_key: payload.coverage_test_cases[1].test_case_key,
          status: "BLOCKED",
          reason: "No authenticated runtime API test credentials were included in this synthetic fixture.",
          evidence_id: ""
        }
      ],
      limitations: [
        "This CI test analyzed a synthetic OpenAPI file and did not contact an API endpoint.",
        ...(completed ? [] : ["The Agent's additional Tool call was blocked; no new Tool Evidence was produced in this phase."])
      ],
      recommendations: ["Perform runtime authentication testing only under a separately confirmed authorization."]
    };
  }

  if (system.includes("You are the Guiche V1.0 evidence-constrained security report analyst.")) {
    const payload = JSON.parse(user);
    const finding = payload.findings?.[0];
    const evidence = finding?.evidence?.[0] ?? payload.evidence_index?.[0];
    const coverage = payload.coverage?.find(item =>
      ["BLOCKED", "NOT_TESTED", "PLANNED", "NOT_ASSESSED"].includes(item.status)
    ) ?? payload.coverage?.[0];
    if (!finding || !evidence) throw new Error("Report narrative context lacks a Finding and source Evidence");
    return {
      executive_summary: {
        text: "快照记录了一个需要独立复核的 API 安全候选项；该证据支持继续核验，但不能据此推断运行时漏洞已确认。",
        finding_ids: [finding.id], evidence_ids: [evidence.id], coverage_ids: []
      },
      risk_analysis: [{
        text: "该候选项当前状态为 " + finding.status + "，应结合其关联证据和授权测试范围判断；不得将候选状态表述为已确认。",
        finding_ids: [finding.id], evidence_ids: [evidence.id], coverage_ids: []
      }],
      priority_actions: coverage ? [{
        text: "优先处理当前未完成的测试覆盖项，并在满足授权前置条件后补充验证证据。",
        finding_ids: [], evidence_ids: [], coverage_ids: [coverage.id]
      }] : []
    };
  }
  if (system.includes("You are the independent Guiche V1.0 Finding Judge.")) {
    const payload = JSON.parse(user);
    const candidates = payload.candidate_findings ?? [];
    if (candidates.length !== 1 || !candidates[0].evidence_ids?.length) {
      throw new Error("Finding Judge context lacks a single Evidence-backed candidate");
    }
    return {
      judgments: [{
        candidate_index: 0,
        decision: "NEEDS_REVIEW",
        reasoning: "The supplied OpenAPI schema does not prove whether the running endpoint enforces authentication. A separately authorized runtime check is required before confirmation.",
        severity: "LOW",
        confidence: "HIGH",
        evidence_ids: candidates[0].evidence_ids
      }]
    };
  }

  throw new Error("Unexpected Guiche model prompt: " + system.slice(0, 240));
}

const server = createServer(async (request, response) => {
  if (request.method === "GET" && request.url === "/api/tags") {
    return json(response, 200, {
      models: [{ name: modelName, model: modelName }]
    });
  }
  if (request.method !== "POST" || request.url !== "/api/chat") {
    return json(response, 404, { error: "not found" });
  }
  try {
    let raw = "";
    for await (const chunk of request) raw += chunk;
    const payload = JSON.parse(raw);
    if (!Array.isArray(payload.messages) || payload.messages.length < 1 || payload.stream) {
      return json(response, 400, { error: "unexpected Ollama request" });
    }
    const systemMessage = payload.messages.find(item => item.role === "system")?.content ?? "";
    const userMessage = [...payload.messages].reverse().find(item => item.role === "user")?.content ??
      payload.messages[payload.messages.length - 1].content;
    const system = systemMessage || payload.messages.map(item => item.content).join("\n");
    const user = userMessage;
    const content = JSON.stringify(answer(system, user));
    // Keep each model round observable so the real SSE reconnect test can
    // interrupt the browser while the Worker continues committing events.
    await new Promise(resolve => setTimeout(resolve, 1200));
    return json(response, 200, {
      model: payload.model ?? modelName,
      message: { role: "assistant", content },
      done: true,
      done_reason: "stop",
      prompt_eval_count: 120,
      eval_count: 180
    });
  } catch (error) {
    const message = error instanceof Error ? error.message : String(error);
    process.stderr.write(JSON.stringify({ event: "mock_error", message }) + "\n");
    return json(response, 500, { error: message });
  }
});

server.listen(port, "127.0.0.1", () => {
  process.stdout.write("Deterministic Guiche E2E Ollama listening on 127.0.0.1:" + port + "\n");
});
