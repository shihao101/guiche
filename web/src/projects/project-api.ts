import type { AuthApiError } from "../auth/auth-api";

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
