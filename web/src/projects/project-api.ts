export interface Workspace {
  id: string;
  name: string;
  description: string;
  status: string;
  created_at: string;
}

export interface Project {
  id: string;
  workspace_id: string;
  name: string;
  description: string;
  storage_key: string;
  status: string;
  created_at: string;
  updated_at: string;
}

export interface Engagement {
  id: string;
  project_id: string;
  name: string;
  description: string;
  authorization_id?: string;
  domains: string[];
  status: string;
  created_at: string;
  updated_at: string;
}

interface Envelope<T> {
  data: T;
}

interface ErrorEnvelope {
  error?: { code?: string; message?: string };
}

export class ProjectApiError extends Error {
  constructor(message: string, readonly status: number, readonly code: string) {
    super(message);
    this.name = "ProjectApiError";
  }
}

function csrfToken(): string | null {
  const cookie = document.cookie.split(";").map((item) => item.trim())
    .find((item) => item.startsWith("gq_csrf="));
  if (!cookie) return null;
  try {
    return decodeURIComponent(cookie.slice("gq_csrf=".length));
  } catch {
    return null;
  }
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  headers.set("Accept", "application/json");
  if (init.body !== undefined) headers.set("Content-Type", "application/json");
  if (init.method && init.method !== "GET") {
    const token = csrfToken();
    if (!token) throw new ProjectApiError("安全校验信息已失效，请刷新后重试。", 403, "CSRF_VALIDATION_FAILED");
    headers.set("X-CSRF-Token", token);
  }

  let response: Response;
  try {
    response = await fetch(path, {
      ...init, headers, credentials: "same-origin", cache: "no-store",
    });
  } catch {
    throw new ProjectApiError("无法连接鬼車服务，请检查服务状态。", 0, "NETWORK_ERROR");
  }

  if (response.status === 204) return undefined as T;
  const payload = await response.json().catch(() => null) as (Envelope<T> & ErrorEnvelope) | null;
  if (!response.ok) {
    throw new ProjectApiError(
      payload?.error?.message ?? "请求未能完成，请稍后重试。",
      response.status,
      payload?.error?.code ?? "HTTP_ERROR",
    );
  }
  if (!payload || !("data" in payload)) {
    throw new ProjectApiError("服务返回的数据格式无效。", response.status, "INVALID_RESPONSE");
  }
  return payload.data;
}

export async function listWorkspaces(): Promise<Workspace[]> {
  const data = await request<{ items: Workspace[] }>("/api/v1/workspaces");
  return data.items;
}

export async function listProjects(workspaceID: string): Promise<Project[]> {
  const path = "/api/v1/projects?workspace_id=" + encodeURIComponent(workspaceID);
  const data = await request<{ items: Project[] }>(path);
  return data.items;
}

export function createProject(input: {
  workspace_id: string;
  name: string;
  description: string;
  storage_path: string;
}): Promise<Project> {
  return request<Project>("/api/v1/projects", {
    method: "POST", body: JSON.stringify(input),
  });
}

export async function listEngagements(projectID: string): Promise<Engagement[]> {
  const data = await request<{ items: Engagement[] }>(
    "/api/v1/projects/" + encodeURIComponent(projectID) + "/engagements",
  );
  return data.items;
}

export function createEngagement(projectID: string, input: {
  name: string;
  description: string;
  authorization_id: string;
  domains: string[];
}): Promise<Engagement> {
  return request<Engagement>(
    "/api/v1/projects/" + encodeURIComponent(projectID) + "/engagements",
    { method: "POST", body: JSON.stringify(input) },
  );
}

export interface AuthorizationScope {
  id: string;
  target_type: string;
  target_value: string;
  normalized_value: string;
  action: "INCLUDE" | "EXCLUDE";
  constraints: Record<string, unknown>;
}

export interface ProjectAuthorization {
  id: string;
  project_id: string;
  name: string;
  authority_name: string;
  authorization_reference: string;
  authorization_source: "USER_ATTESTATION" | "DOCUMENT_REFERENCE";
  authorization_note: string;
  status: "DRAFT" | "ACTIVE" | "EXPIRED" | "REVOKED";
  valid_from: string;
  valid_until?: string;
  confirmed_at?: string;
  scopes: AuthorizationScope[];
  created_at: string;
}

export interface AuthorizationScopeInput {
  target_type: string;
  target_value: string;
  action: "INCLUDE" | "EXCLUDE";
  constraints: Record<string, unknown>;
}

export function listAuthorizations(projectID: string): Promise<ProjectAuthorization[]> {
  return request<{ items: ProjectAuthorization[] }>(
    "/api/v1/projects/" + encodeURIComponent(projectID) + "/authorizations",
  ).then((data) => data.items);
}

export function createAuthorization(projectID: string, input: {
  name: string;
  authority_name: string;
  authorization_reference: string;
  authorization_source: "USER_ATTESTATION" | "DOCUMENT_REFERENCE";
  authorization_note: string;
  valid_from: string;
  valid_until?: string;
  confirmed: boolean;
  scopes: AuthorizationScopeInput[];
}): Promise<ProjectAuthorization> {
  return request<ProjectAuthorization>(
    "/api/v1/projects/" + encodeURIComponent(projectID) + "/authorizations",
    { method: "POST", body: JSON.stringify(input) },
  );
}

export function activateAuthorization(projectID: string, authorizationID: string): Promise<ProjectAuthorization> {
  return request<ProjectAuthorization>(
    "/api/v1/projects/" + encodeURIComponent(projectID) + "/authorizations/" +
      encodeURIComponent(authorizationID) + "/activate",
    { method: "POST", body: "{}" },
  );
}

export function setEngagementReady(projectID: string, engagementID: string, authorizationID: string): Promise<Engagement> {
  return request<Engagement>(
    "/api/v1/projects/" + encodeURIComponent(projectID) + "/engagements/" +
      encodeURIComponent(engagementID) + "/ready",
    { method: "POST", body: JSON.stringify({ authorization_id: authorizationID }) },
  );
}

export interface RuntimeRun {
  id: string;
  project_id: string;
  engagement_id: string;
  owner_user_id: string;
  source_type: "USER_COMMAND" | "MANUAL_CONSOLE";
  status: "CREATED" | "QUEUED" | "INITIALIZING" | "PLANNING" | "RUNNING" | "WAITING_APPROVAL" | "WAITING_USER" | "PAUSED" | "CANCELLING" | "SUCCEEDED" | "FAILED" | "CANCELLED" | "BUDGET_EXHAUSTED";
  objective: string;
  current_plan_revision_id?: string;
  budget_policy?: Record<string, number>;
  usage_summary?: Record<string, number>;
  created_at: string;
  updated_at: string;
  started_at?: string;
  completed_at?: string;
  last_error_code?: string;
  last_error_summary?: string;
}

export function startRuntimeRun(projectID: string, engagementID: string, objective: string): Promise<RuntimeRun> {
  const idempotencyKey = globalThis.crypto.randomUUID();
  return request<RuntimeRun>(
    "/api/v1/projects/" + encodeURIComponent(projectID) + "/engagements/" +
      encodeURIComponent(engagementID) + "/runs",
    {
      method: "POST",
      headers: { "Idempotency-Key": idempotencyKey },
      body: JSON.stringify({ objective }),
    },
  );
}

export function getRuntimeRun(projectID: string, runID: string): Promise<RuntimeRun> {
  return request<RuntimeRun>(
    "/api/v1/projects/" + encodeURIComponent(projectID) + "/runs/" + encodeURIComponent(runID),
  );
}

export function cancelRuntimeRun(projectID: string, runID: string, reason: string): Promise<RuntimeRun> {
  return request<RuntimeRun>(
    "/api/v1/projects/" + encodeURIComponent(projectID) + "/runs/" + encodeURIComponent(runID) + "/cancel",
    { method: "POST", body: JSON.stringify({ reason }) },
  );
}

export interface RuntimePlanRevisionSnapshot {
  id: string; revision_number: number; plan_title: string; objective: string;
  reasoning_summary: string; change_reason: string; validation_status: string; created_at: string;
}
export interface RuntimeTaskSnapshot {
  id: string; plan_revision_id: string; title: string; description: string; domain: string;
  status: string; priority: number; agent_role: string; target_refs: string[];
  required_capabilities: string[]; completion_criteria: string[]; attempt_count: number; next_attempt_at: string;
  created_at: string; agent_execution_count: number;
}
export interface RuntimeAgentStepSnapshot {
  step_number: number; step_type: string; status: string; tool_run_id?: string;
  model_invocation_id?: string; error_code?: string; started_at?: string; completed_at?: string;
}
export interface RuntimeCheckpointSnapshot {
  id: string; checkpoint_number: number; checkpoint_type: string; state_hash: string;
  current_turn: number; current_step: number; created_at: string;
}
export interface RuntimeAgentSnapshot {
  id: string; task_id: string; task_title: string; profile_name: string; status: string;
  parent_agent_run_id?: string; resumes_agent_run_id?: string; output_summary: Record<string, unknown>;
  error_code?: string; error_summary?: string; started_at?: string; completed_at?: string;
  created_at: string; steps: RuntimeAgentStepSnapshot[]; checkpoints: RuntimeCheckpointSnapshot[]; latest_checkpoint?: RuntimeCheckpointSnapshot;
}
export interface RuntimeDelegationSnapshot {
  id: string; parent_agent_run_id: string; child_agent_run_id?: string; parent_task_id: string;
  child_task_id?: string; child_role: string; depth: number; status: string; objective: string;
  result_summary: Record<string, unknown>; created_at: string; completed_at?: string;
}
export interface RuntimeAgentMessageSnapshot {
  id: string; sender_agent_run_id: string; sender_profile_name: string;
  receiver_agent_run_id: string; receiver_profile_name: string; delegation_id?: string;
  message_type: string; correlation_id: string; content_schema: string;
  content: Record<string, unknown>; trust_classification: Record<string, unknown>;
  status: string; attempts: number; created_at: string; acknowledged_at?: string;
  last_error_code?: string; last_error_summary?: string;
}
export interface RuntimeToolRunSnapshot {
  id: string; task_id: string; agent_run_id?: string; tool_name: string; tool_version: string;
  capability_key: string; target_refs: string[]; input_summary: Record<string, unknown>;
  execution_environment: Record<string, unknown>; status: string; exit_code?: number;
  output_ref?: string; output_hash?: string; duration_ms?: number;
  started_at?: string; completed_at?: string; created_at: string;
}
export interface RuntimeEvidenceSnapshot {
  id: string; task_id?: string; source_type: string; source_ref: string; title: string;
  summary: string; content_hash: string; content_type: string; size_bytes: number;
  integrity_state: string; redaction_state: string; collected_at: string;
}
export interface RuntimeFindingSnapshot {
  id: string; title: string; domain: string; severity: string; confidence: string;
  status: string; reasoning: string; evidence_ids: string[]; created_at: string;
}
export interface RuntimeCoverageSnapshot {
  id: string; task_id?: string; evidence_id?: string; domain: string; category: string;
  test_dimension: string; description: string; status: string; blocker_reason?: string; updated_at: string;
}
export interface RuntimeExecutionSnapshot {
  run_id: string; plan_revisions: RuntimePlanRevisionSnapshot[]; tasks: RuntimeTaskSnapshot[];
  agents: RuntimeAgentSnapshot[]; delegations: RuntimeDelegationSnapshot[];
  messages: RuntimeAgentMessageSnapshot[]; tool_runs: RuntimeToolRunSnapshot[];
  evidence: RuntimeEvidenceSnapshot[]; findings: RuntimeFindingSnapshot[];
  coverage: RuntimeCoverageSnapshot[];
}
export function getRuntimeExecutionSnapshot(projectID: string, runID: string): Promise<RuntimeExecutionSnapshot> {
  return request<RuntimeExecutionSnapshot>(
    "/api/v1/projects/" + encodeURIComponent(projectID) + "/runs/" +
      encodeURIComponent(runID) + "/execution",
  );
}

export async function listRuntimeRuns(projectID: string): Promise<RuntimeRun[]> {
  const data = await request<{ items: RuntimeRun[] }>(
    "/api/v1/projects/" + encodeURIComponent(projectID) + "/runs",
  );
  return data.items;
}


export interface EvidenceRecord {
  id: string;
  project_id: string;
  engagement_id?: string;
  task_id?: string;
  source_type: string;
  source_ref: string;
  title: string;
  summary: string;
  content_hash: string;
  content_type: string;
  size_bytes: number;
  redaction_state: string;
  integrity_state: string;
  collected_at: string;
  created_at: string;
}

export interface FindingEvidenceReference {
  id: string;
  title: string;
  source_type: string;
  content_type: string;
  content_hash: string;
  size_bytes: number;
  integrity_state: string;
  redaction_state: string;
}

export interface AssessmentFinding {
  id: string;
  engagement_id: string;
  title: string;
  description: string;
  domain: string;
  category: string;
  cwe_id?: string;
  severity: string;
  confidence: string;
  status: string;
  affected_assets: string[];
  reasoning: string;
  impact: string;
  remediation: string;
  judge_model_id?: string;
  judge_prompt_version?: string;
  reviewed_at?: string;
  evidence: FindingEvidenceReference[];
  created_at: string;
  updated_at: string;
}

export interface CoverageItem {
  id: string;
  engagement_id: string;
  asset_id?: string;
  domain: string;
  category: string;
  test_dimension: string;
  test_case_key: string;
  description: string;
  priority: number;
  status: string;
  applicability_reason?: string;
  blocker_reason?: string;
  latest_task_id?: string;
  latest_evidence_id?: string;
  last_assessed_at?: string;
  updated_at: string;
}

export interface CoverageSummary {
  total: number;
  assessed: number;
  confirmed: number;
  candidates: number;
  no_issue: number;
  blocked: number;
  not_tested: number;
  not_applicable: number;
  not_assessed: number;
  by_status: Record<string, number>;
  completion_rate: number;
}

export interface CoverageResult {
  items: CoverageItem[];
  summary: CoverageSummary;
}

export async function listFindings(projectID: string, engagementID: string): Promise<AssessmentFinding[]> {
  const path = "/api/v1/projects/" + encodeURIComponent(projectID) +
    "/engagements/" + encodeURIComponent(engagementID) + "/findings";
  const data = await request<{ items: AssessmentFinding[] }>(path);
  return data.items;
}

export async function listCoverage(projectID: string, engagementID: string): Promise<CoverageResult> {
  const path = "/api/v1/projects/" + encodeURIComponent(projectID) +
    "/engagements/" + encodeURIComponent(engagementID) + "/coverage";
  return request<CoverageResult>(path);
}

export interface AssetRecord {
  id: string;
  project_id: string;
  engagement_id?: string;
  asset_type: string;
  domain: string;
  name: string;
  identifier: string;
  normalized_identifier: string;
  source_type: string;
  authorization_status: string;
  criticality: string;
  risk_priority: number;
  status: string;
  metadata: Record<string, unknown>;
  discovered_at?: string;
  created_at: string;
  updated_at: string;
}

export interface CreateAssetInput {
  engagement_id?: string;
  asset_type: string;
  domain: string;
  name: string;
  identifier: string;
  criticality: string;
  risk_priority: number;
  metadata?: Record<string, unknown>;
}

export async function listAssets(projectID: string): Promise<AssetRecord[]> {
  const path = "/api/v1/projects/" + encodeURIComponent(projectID) + "/assets";
  const data = await request<{ items: AssetRecord[] }>(path);
  return data.items;
}

export function createAsset(projectID: string, input: CreateAssetInput): Promise<AssetRecord> {
  return request<AssetRecord>("/api/v1/projects/" + encodeURIComponent(projectID) + "/assets", {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export async function listEvidence(projectID: string, engagementID: string): Promise<EvidenceRecord[]> {
  const path = "/api/v1/projects/" + encodeURIComponent(projectID) +
    "/engagements/" + encodeURIComponent(engagementID) + "/evidence";
  const data = await request<{ items: EvidenceRecord[] }>(path);
  return data.items;
}

export async function uploadEvidence(
  projectID: string,
  engagementID: string,
  file: File,
  summary: string,
): Promise<EvidenceRecord> {
  const token = csrfToken();
  if (!token) {
    throw new ProjectApiError("安全校验信息已失效，请刷新后重试。", 403, "CSRF_VALIDATION_FAILED");
  }
  const form = new FormData();
  form.append("file", file, file.name);
  form.append("summary", summary);
  let response: Response;
  try {
    response = await fetch(
      "/api/v1/projects/" + encodeURIComponent(projectID) +
        "/engagements/" + encodeURIComponent(engagementID) + "/evidence",
      {
        method: "POST",
        body: form,
        headers: { Accept: "application/json", "X-CSRF-Token": token },
        credentials: "same-origin",
        cache: "no-store",
      },
    );
  } catch {
    throw new ProjectApiError("无法连接鬼車服务，请检查服务状态。", 0, "NETWORK_ERROR");
  }
  const payload = await response.json().catch(() => null) as (Envelope<EvidenceRecord> & ErrorEnvelope) | null;
  if (!response.ok) {
    throw new ProjectApiError(
      payload?.error?.message ?? "上传证据失败，请稍后重试。",
      response.status,
      payload?.error?.code ?? "HTTP_ERROR",
    );
  }
  if (!payload || !("data" in payload)) {
    throw new ProjectApiError("服务返回的证据数据格式无效。", response.status, "INVALID_RESPONSE");
  }
  return payload.data;
}

export function evidenceContentURL(projectID: string, evidenceID: string): string {
  return "/api/v1/projects/" + encodeURIComponent(projectID) +
    "/evidence/" + encodeURIComponent(evidenceID) + "/content";
}


export interface ConsoleConversation {
  id: string;
  workspace_id: string;
  project_id: string;
  engagement_id: string;
  title: string;
  status: string;
  model_preference: Record<string, unknown>;
  created_at: string;
  updated_at: string;
  last_message_at?: string;
}

export interface ConsoleMessage {
  id: string;
  conversation_id: string;
  role: string;
  content: string;
  content_type: string;
  metadata: Record<string, unknown>;
  created_at: string;
}

export interface ConsoleTurn {
  id: string;
  conversation_id: string;
  project_id: string;
  engagement_id: string;
  status: string;
  instruction_summary: string;
  plan_summary: Record<string, unknown>;
  runtime_run_id?: string;
  runtime_status?: string;
  created_at: string;
  started_at?: string;
  completed_at?: string;
}

export interface ConsoleAgentDispatch {
  id: string;
  command_turn_id: string;
  agent_execution_id: string;
  agent_type: string;
  agent_name: string;
  assigned_objective: string;
  status: string;
  started_at?: string;
  completed_at?: string;
  parent_agent_execution_id?: string;
  resumes_agent_execution_id?: string;
  delegation_id?: string;
  depth: number;
}

export interface ConsoleTurnEvent {
  id: string;
  conversation_id: string;
  command_turn_id: string;
  event_type: string;
  sequence: number;
  payload: Record<string, unknown>;
  occurred_at: string;
  persisted_at: string;
}

export async function listConsoleConversations(projectID: string): Promise<ConsoleConversation[]> {
  const query = projectID ? "?project_id=" + encodeURIComponent(projectID) : "";
  const data = await request<{ items: ConsoleConversation[] }>("/api/v1/agent-console/conversations" + query);
  return data.items;
}

export function createConsoleConversation(input: {
  project_id: string;
  engagement_id: string;
  title: string;
}): Promise<ConsoleConversation> {
  return request<ConsoleConversation>("/api/v1/agent-console/conversations", {
    method: "POST",
    body: JSON.stringify(input),
  });
}

export function updateConsoleConversation(conversationID: string, title: string): Promise<ConsoleConversation> {
  return request<ConsoleConversation>("/api/v1/agent-console/conversations/" + encodeURIComponent(conversationID), {
    method: "PATCH",
    body: JSON.stringify({ title }),
  });
}

export function deleteConsoleConversation(conversationID: string): Promise<void> {
  return request<void>("/api/v1/agent-console/conversations/" + encodeURIComponent(conversationID), {
    method: "DELETE",
  });
}

export async function listConsoleMessages(conversationID: string): Promise<ConsoleMessage[]> {
  const data = await request<{ items: ConsoleMessage[] }>(
    "/api/v1/agent-console/conversations/" + encodeURIComponent(conversationID) + "/messages",
  );
  return data.items;
}

export function sendConsoleMessage(conversationID: string, content: string, idempotencyKey = globalThis.crypto.randomUUID()): Promise<{
  message: ConsoleMessage;
  turn: ConsoleTurn;
  runtime_run_id: string;
  runtime_status: string;
}> {
  return request("/api/v1/agent-console/conversations/" + encodeURIComponent(conversationID) + "/messages", {
    method: "POST",
    headers: { "Idempotency-Key": idempotencyKey },
    body: JSON.stringify({ content }),
  });
}

export async function listConsoleTurns(conversationID: string): Promise<ConsoleTurn[]> {
  const data = await request<{ items: ConsoleTurn[] }>(
    "/api/v1/agent-console/conversations/" + encodeURIComponent(conversationID) + "/turns",
  );
  return data.items;
}

export async function listConsoleAgents(conversationID: string, turnID: string): Promise<ConsoleAgentDispatch[]> {
  const data = await request<{ items: ConsoleAgentDispatch[] }>(
    "/api/v1/agent-console/conversations/" + encodeURIComponent(conversationID) +
      "/turns/" + encodeURIComponent(turnID) + "/agents",
  );
  return data.items;
}

export function consoleEventsURL(conversationID: string, afterSequence = 0): string {
  return "/api/v1/agent-console/conversations/" + encodeURIComponent(conversationID) +
    "/events?after=" + encodeURIComponent(String(afterSequence));
}


export interface ProjectActivityEvent {
  id: string;
  project_id: string;
  engagement_id?: string;
  task_id?: string;
  agent_run_id?: string;
  tool_run_id?: string;
  sequence: number;
  event_type: string;
  severity: string;
  summary: string;
  detail: Record<string, unknown>;
  occurred_at: string;
}

export async function listProjectActivityEvents(
  projectID: string,
  afterSequence = 0,
): Promise<{ items: ProjectActivityEvent[]; next_sequence: number }> {
  return request<{ items: ProjectActivityEvent[]; next_sequence: number }>(
    "/api/v1/projects/" + encodeURIComponent(projectID) +
      "/events?after=" + encodeURIComponent(String(afterSequence)) + "&limit=100",
  );
}

export function projectActivityStreamURL(projectID: string, afterSequence = 0): string {
  return "/api/v1/projects/" + encodeURIComponent(projectID) +
    "/events/stream?after=" + encodeURIComponent(String(afterSequence));
}


export async function cancelRuntimeDelegation(
  projectID: string, runID: string, delegationID: string, reason: string,
): Promise<void> {
  await request<{ delegation_id: string; status: string }>(
    "/api/v1/projects/" + encodeURIComponent(projectID) + "/runs/" +
      encodeURIComponent(runID) + "/delegations/" + encodeURIComponent(delegationID) + "/cancel",
    { method: "POST", body: JSON.stringify({ reason }) },
  );
}

export interface TestIdentityRecord {
  id: string;
  project_id: string;
  engagement_id?: string;
  name: string;
  identity_type: "USERNAME_PASSWORD" | "TOKEN" | "CERTIFICATE" | "TEST_ACCOUNT" | "OTHER";
  username?: string;
  roles: string[];
  http_auth_scheme?: "BASIC" | "BEARER";
  target_origin?: string;
  notes?: string;
  secret_configured: boolean;
  status: "ACTIVE" | "DISABLED";
  created_at: string;
  updated_at: string;
}

export interface CreateTestIdentityInput {
  engagement_id?: string;
  name: string;
  identity_type: TestIdentityRecord["identity_type"];
  username?: string;
  secret: string;
  roles: string[];
  http_auth_scheme?: "BASIC" | "BEARER";
  target_origin?: string;
  notes?: string;
}

export async function listTestIdentities(projectID: string, engagementID?: string): Promise<TestIdentityRecord[]> {
  const query = engagementID ? "?engagement_id=" + encodeURIComponent(engagementID) : "";
  const data = await request<{ items: TestIdentityRecord[] }>(
    "/api/v1/projects/" + encodeURIComponent(projectID) + "/test-identities" + query,
  );
  return data.items;
}

export function createTestIdentity(projectID: string, input: CreateTestIdentityInput): Promise<TestIdentityRecord> {
  return request<TestIdentityRecord>(
    "/api/v1/projects/" + encodeURIComponent(projectID) + "/test-identities",
    { method: "POST", body: JSON.stringify(input) },
  );
}

export function disableTestIdentity(projectID: string, identityID: string): Promise<void> {
  return request<void>(
    "/api/v1/projects/" + encodeURIComponent(projectID) + "/test-identities/" +
      encodeURIComponent(identityID) + "/disable",
    { method: "POST", body: "{}" },
  );
}
