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
  status: "QUEUED" | "INITIALIZING" | "PLANNING" | "RUNNING" | "WAITING_APPROVAL" | "WAITING_USER" | "PAUSED" | "SUCCEEDED" | "FAILED" | "CANCELLED" | "BUDGET_EXHAUSTED";
  objective: string;
  current_plan_revision_id?: string;
  created_at: string;
  updated_at: string;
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
