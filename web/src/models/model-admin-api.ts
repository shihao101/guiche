export interface ModelProvider {
  id: string;
  name: string;
  protocol: "OPENAI_COMPATIBLE" | "ANTHROPIC" | "GEMINI" | "OLLAMA";
  base_url: string;
  auth_mode: string;
  status: string;
  credential_present: boolean;
  configuration_version: number;
  last_tested_at?: string;
  last_test_status?: string;
}

export interface DiscoveredModel {
  id: string;
  display_name: string;
  capabilities: Record<string, boolean>;
  context_window: number;
  max_output_tokens: number;
}

export interface ProviderTestResult {
  provider_id: string;
  status: string;
  tested_at: string;
  latency: number;
  model_count: number;
  models: DiscoveredModel[];
  error_category?: string;
}

export interface RegisteredModel {
  id: string;
  provider_id: string;
  name: string;
  display_name: string;
  capabilities: Record<string, boolean>;
  context_window: number;
  max_output_tokens: number;
  routing_priority: number;
  enabled: boolean;
  capability_source: string;
}

export class ModelAdminError extends Error {
  constructor(message: string, readonly status: number, readonly code: string) {
    super(message);
    this.name = "ModelAdminError";
  }
}

function csrfToken(): string | null {
  const entry = document.cookie.split(";").map((item) => item.trim()).find((item) => item.startsWith("gq_csrf="));
  if (!entry) return null;
  try { return decodeURIComponent(entry.slice("gq_csrf=".length)); } catch { return null; }
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  headers.set("Accept", "application/json");
  if (init.body !== undefined) headers.set("Content-Type", "application/json");
  if (init.method && init.method !== "GET") {
    const token = csrfToken();
    if (!token) throw new ModelAdminError("安全校验已失效，请刷新页面后重试。", 403, "CSRF_VALIDATION_FAILED");
    headers.set("X-CSRF-Token", token);
  }
  let response: Response;
  try {
    response = await fetch(path, { ...init, headers, credentials: "same-origin", cache: "no-store" });
  } catch {
    throw new ModelAdminError("无法连接鬼車服务。", 0, "NETWORK_ERROR");
  }
  if (response.status === 204) return undefined as T;
  const payload = await response.json().catch(() => null) as {
    data?: T;
    error?: { code?: string; message?: string };
  } | null;
  if (!response.ok) {
    throw new ModelAdminError(payload?.error?.message ?? "模型管理请求失败。", response.status, payload?.error?.code ?? "HTTP_ERROR");
  }
  if (!payload || !("data" in payload)) throw new ModelAdminError("服务响应格式无效。", response.status, "INVALID_RESPONSE");
  return payload.data as T;
}

export async function listProviders(): Promise<ModelProvider[]> {
  const data = await request<{ items: ModelProvider[] }>("/api/v1/admin/model-providers");
  return data.items;
}

export function createProvider(input: {
  name: string;
  protocol: ModelProvider["protocol"];
  base_url: string;
  api_key: string;
}): Promise<ModelProvider> {
  return request<ModelProvider>("/api/v1/admin/model-providers", { method: "POST", body: JSON.stringify(input) });
}

export function testProvider(providerID: string): Promise<ProviderTestResult> {
  return request<ProviderTestResult>("/api/v1/admin/model-providers/" + encodeURIComponent(providerID) + "/test", { method: "POST", body: "{}" });
}

export async function listModels(providerID?: string): Promise<RegisteredModel[]> {
  const suffix = providerID ? "?provider_id=" + encodeURIComponent(providerID) : "";
  const data = await request<{ items: RegisteredModel[] }>("/api/v1/admin/models" + suffix);
  return data.items;
}

export function createModel(input: {
  provider_id: string;
  name: string;
  display_name: string;
  capabilities: Record<string, boolean>;
  context_window: number;
  max_output_tokens: number;
  routing_priority: number;
  enabled: boolean;
  capability_source: string;
}): Promise<RegisteredModel> {
  return request<RegisteredModel>("/api/v1/admin/models", { method: "POST", body: JSON.stringify(input) });
}
