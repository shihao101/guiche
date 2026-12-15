export type ReportFormat = "MARKDOWN" | "HTML";

export type ReportType =
  | "PROJECT_REPORT"
  | "ENGAGEMENT_REPORT"
  | "TECHNICAL_REPORT"
  | "VULNERABILITY_SUMMARY"
  | "COVERAGE_REPORT";

export interface ReportRecord {
  id: string;
  project_id: string;
  engagement_id?: string;
  report_type: ReportType;
  title: string;
  description: string;
  language: string;
  status: string;
  current_version_id?: string;
  created_at: string;
  updated_at: string;
}

export interface GenerationJob {
  id: string;
  project_id: string;
  report_id: string;
  report_version_id: string;
  status: string;
  stage: string;
  progress: number;
  formats: ReportFormat[];
  attempt_count: number;
  last_error_code?: string;
  last_error_message?: string;
}

export interface ReportVersion {
  id: string;
  report_id: string;
  project_id: string;
  version_number: number;
  snapshot_id?: string;
  status: string;
  format_status: Record<string, string>;
  created_at: string;
  completed_at?: string;
  change_summary: string;
}

export interface ReportArtifact {
  id: string;
  project_id: string;
  report_id?: string;
  report_version_id?: string;
  generation_job_id?: string;
  snapshot_id?: string;
  format: ReportFormat;
  filename: string;
  mime_type: string;
  size_bytes: number;
  content_hash: string;
  status: string;
  created_at: string;
  generated_at?: string;
}

interface Envelope<T> { data: T }
interface ErrorEnvelope { error?: { message?: string; code?: string } }

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers);
  headers.set("Accept", "application/json");
  if (init.body !== undefined) headers.set("Content-Type", "application/json");
  if (init.method && init.method !== "GET") {
    const cookie = document.cookie.split(";").map((item) => item.trim())
      .find((item) => item.startsWith("gq_csrf="));
    if (!cookie) throw new Error("安全校验信息已失效，请刷新后重试。");
    let token = "";
    try { token = decodeURIComponent(cookie.slice("gq_csrf=".length)); } catch { token = ""; }
    if (!token) throw new Error("安全校验信息已失效，请刷新后重试。");
    headers.set("X-CSRF-Token", token);
  }
  const response = await fetch(path, { ...init, headers, credentials: "same-origin", cache: "no-store" });
  const payload = await response.json().catch(() => null) as (Envelope<T> & ErrorEnvelope) | null;
  if (!response.ok) throw new Error(payload?.error?.message ?? "报告请求失败。");
  if (!payload || !("data" in payload)) throw new Error("报告服务返回的数据格式无效。");
  return payload.data;
}

const projectPath = (projectID: string) => "/api/v1/projects/" + encodeURIComponent(projectID);

export async function listReports(projectID: string): Promise<ReportRecord[]> {
  const data = await request<{ items: ReportRecord[] }>(projectPath(projectID) + "/reports");
  return data.items;
}

export function createReport(projectID: string, input: {
  report_type: ReportType; title: string; description: string; language: string; engagement_id?: string;
}): Promise<ReportRecord> {
  return request<ReportRecord>(projectPath(projectID) + "/reports", {
    method: "POST", body: JSON.stringify(input),
  });
}

export function generateReport(projectID: string, reportID: string, formats: ReportFormat[]): Promise<GenerationJob> {
  return request<GenerationJob>(projectPath(projectID) + "/reports/" + encodeURIComponent(reportID) + "/generate", {
    method: "POST",
    body: JSON.stringify({
      formats,
      idempotency_key: crypto.randomUUID(),
      change_summary: "基于当前项目数据快照生成报告",
    }),
  });
}

export function getGenerationJob(projectID: string, jobID: string): Promise<GenerationJob> {
  return request<GenerationJob>(projectPath(projectID) + "/reports/jobs/" + encodeURIComponent(jobID));
}

export async function listVersions(projectID: string, reportID: string): Promise<ReportVersion[]> {
  const data = await request<{ items: ReportVersion[] }>(
    projectPath(projectID) + "/reports/" + encodeURIComponent(reportID) + "/versions",
  );
  return data.items;
}

export async function listArtifacts(projectID: string, versionID: string): Promise<ReportArtifact[]> {
  const data = await request<{ items: ReportArtifact[] }>(
    projectPath(projectID) + "/reports/versions/" + encodeURIComponent(versionID) + "/artifacts",
  );
  return data.items;
}

export async function downloadArtifact(projectID: string, artifact: ReportArtifact): Promise<void> {
  const response = await fetch(
    projectPath(projectID) + "/artifacts/" + encodeURIComponent(artifact.id) + "/download",
    { credentials: "same-origin", cache: "no-store" },
  );
  if (!response.ok) {
    const payload = await response.json().catch(() => null) as ErrorEnvelope | null;
    throw new Error(payload?.error?.message ?? "报告文件下载失败。");
  }
  const blob = await response.blob();
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = artifact.filename;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  URL.revokeObjectURL(url);
}
