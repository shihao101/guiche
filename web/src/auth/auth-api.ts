export interface AuthUser {
  id: string;
  username: string;
  status: string;
}

export interface CaptchaChallenge {
  captcha_id: string;
  image_url: string;
  expires_at: string;
}

interface DataEnvelope<T> {
  data: T;
}

interface ErrorEnvelope {
  error?: {
    code?: string;
    message?: string;
  };
}

export class AuthApiError extends Error {
  readonly status: number;
  readonly code: string;

  constructor(message: string, status: number, code = "UNKNOWN_ERROR") {
    super(message);
    this.name = "AuthApiError";
    this.status = status;
    this.code = code;
  }
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  headers.set("Accept", "application/json");
  if (init.body !== undefined) {
    headers.set("Content-Type", "application/json");
  }

  let response: Response;
  try {
    response = await fetch(path, {
      ...init,
      headers,
      credentials: "same-origin",
      cache: "no-store",
    });
  } catch {
    throw new AuthApiError("无法连接鬼車服务，请检查服务状态和网络连接。", 0, "NETWORK_ERROR");
  }

  if (response.status === 204) {
    return undefined as T;
  }

  const payload = await response.json().catch(() => null) as (DataEnvelope<T> & ErrorEnvelope) | null;
  if (!response.ok) {
    throw new AuthApiError(
      payload?.error?.message ?? "请求未能完成，请稍后重试。",
      response.status,
      payload?.error?.code ?? "HTTP_ERROR",
    );
  }
  if (!payload || !("data" in payload)) {
    throw new AuthApiError("服务返回了无法识别的数据格式。", response.status, "INVALID_RESPONSE");
  }
  return payload.data;
}

export async function getCurrentSession(): Promise<AuthUser | null> {
  try {
    const data = await request<{ user: AuthUser }>("/api/v1/auth/session");
    return data.user;
  } catch (error) {
    if (error instanceof AuthApiError && error.status === 401) {
      return null;
    }
    throw error;
  }
}

export function getCaptcha(): Promise<CaptchaChallenge> {
  return request<CaptchaChallenge>("/api/v1/auth/captcha");
}

export async function login(input: {
  username: string;
  password: string;
  captcha_id: string;
  captcha_answer: string;
}): Promise<AuthUser> {
  const data = await request<{ user: AuthUser }>("/api/v1/auth/login", {
    method: "POST",
    body: JSON.stringify(input),
  });
  return data.user;
}

function readCookie(name: string): string | null {
  const prefix = `${name}=`;
  const entry = document.cookie.split(";").map((item) => item.trim()).find((item) => item.startsWith(prefix));
  if (!entry) return null;
  try {
    return decodeURIComponent(entry.slice(prefix.length));
  } catch {
    return null;
  }
}

export async function logout(): Promise<void> {
  const csrfToken = readCookie("gq_csrf");
  if (!csrfToken) {
    throw new AuthApiError("安全校验信息已失效，请刷新后重试。", 403, "CSRF_VALIDATION_FAILED");
  }
  await request<void>("/api/v1/auth/logout", {
    method: "POST",
    headers: { "X-CSRF-Token": csrfToken },
  });
}
