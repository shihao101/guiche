import { useCallback, useEffect, useState } from "react";
import type { FormEvent } from "react";
import * as api from "./report-api";
import type { ReportArtifact, ReportRecord, ReportType, ReportVersion, GenerationJob } from "./report-api";
import "./report-manager.css";

const reportTypeLabels: Record<ReportType, string> = {
  PROJECT_REPORT: "项目报告",
  ENGAGEMENT_REPORT: "测试活动报告",
  TECHNICAL_REPORT: "技术报告",
  VULNERABILITY_SUMMARY: "漏洞汇总",
  COVERAGE_REPORT: "覆盖率报告",
};

function jobIsTerminal(status: string): boolean {
  return status === "COMPLETED" || status === "FAILED" || status === "CANCELLED";
}

export function ReportManager({ projectID, engagementID }: { projectID: string; engagementID?: string }) {
  const [reports, setReports] = useState<ReportRecord[]>([]);
  const [selectedReportID, setSelectedReportID] = useState("");
  const [versions, setVersions] = useState<ReportVersion[]>([]);
  const [artifacts, setArtifacts] = useState<ReportArtifact[]>([]);
  const [job, setJob] = useState<GenerationJob | null>(null);
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [reportType, setReportType] = useState<ReportType>("PROJECT_REPORT");
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [generating, setGenerating] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const selectedReport = reports.find((item) => item.id === selectedReportID) ?? null;

  const loadReports = useCallback(async () => {
    setLoading(true);
    try {
      const items = await api.listReports(projectID);
      setReports(items);
      setSelectedReportID((current) => items.some((item) => item.id === current) ? current : (items[0]?.id ?? ""));
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "加载报告失败。");
    } finally {
      setLoading(false);
    }
  }, [projectID]);

  useEffect(() => { void loadReports(); }, [loadReports]);

  useEffect(() => {
    if (!selectedReportID) {
      setVersions([]);
      setArtifacts([]);
      return;
    }
    let active = true;
    api.listVersions(projectID, selectedReportID).then(async (items) => {
      if (!active) return;
      setVersions(items);
      if (items[0]) {
        const files = await api.listArtifacts(projectID, items[0].id);
        if (active) setArtifacts(files);
      } else if (active) setArtifacts([]);
    }).catch((reason: unknown) => {
      if (active) setError(reason instanceof Error ? reason.message : "加载报告版本失败。");
    });
    return () => { active = false; };
  }, [projectID, selectedReportID]);

  useEffect(() => {
    if (!job || jobIsTerminal(job.status)) return;
    const timer = window.setTimeout(() => {
      api.getGenerationJob(projectID, job.id).then(setJob).catch((reason: unknown) => {
        setError(reason instanceof Error ? reason.message : "读取报告任务状态失败。");
      });
    }, 1500);
    return () => window.clearTimeout(timer);
  }, [job, projectID]);

  useEffect(() => {
    if (!job || job.status !== "COMPLETED") return;
    let active = true;
    api.listVersions(projectID, job.report_id).then(async (items) => {
      if (!active) return;
      setVersions(items);
      const files = await api.listArtifacts(projectID, job.report_version_id);
      if (active) setArtifacts(files);
      await loadReports();
    }).catch((reason: unknown) => {
      if (active) setError(reason instanceof Error ? reason.message : "报告文件已生成，但加载交付物失败。");
    });
    return () => { active = false; };
  }, [job, projectID, loadReports]);

  const create = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!title.trim()) return;
    if (reportType !== "PROJECT_REPORT" && !engagementID) {
      setError("当前没有选中的测试活动，无法创建活动级报告。");
      return;
    }
    setSaving(true);
    setError(null);
    try {
      const created = await api.createReport(projectID, {
        report_type: reportType,
        title: title.trim(),
        description: description.trim(),
        language: "zh-CN",
        ...(reportType === "PROJECT_REPORT" ? {} : { engagement_id: engagementID }),
      });
      setReports((items) => [created, ...items]);
      setSelectedReportID(created.id);
      setTitle("");
      setDescription("");
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "创建报告失败。");
    } finally {
      setSaving(false);
    }
  };

  const generate = async () => {
    if (!selectedReport) return;
    setGenerating(true);
    setError(null);
    setArtifacts([]);
    try {
      const created = await api.generateReport(projectID, selectedReport.id, ["MARKDOWN", "HTML"]);
      setJob(created);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "提交报告生成任务失败。");
    } finally {
      setGenerating(false);
    }
  };

  const download = async (artifact: ReportArtifact) => {
    try { await api.downloadArtifact(projectID, artifact); }
    catch (reason) { setError(reason instanceof Error ? reason.message : "下载报告失败。"); }
  };

  return (
    <section className="report-manager" aria-label="报告与交付物管理">
      <div className="report-manager-heading">
        <div><strong>报告与交付物</strong><span>不可变数据快照 · Markdown / HTML</span></div>
        <span>{loading ? "同步中…" : reports.length + " 份报告"}</span>
      </div>
      <form className="report-create-form" onSubmit={(event) => void create(event)}>
        <label htmlFor="report-title">新建报告</label>
        <input id="report-title" value={title} onChange={(event) => setTitle(event.target.value)} maxLength={200} placeholder="报告标题" required />
        <select aria-label="报告类型" value={reportType} onChange={(event) => setReportType(event.target.value as ReportType)}>
          {Object.entries(reportTypeLabels).map(([value, label]) => (
            <option key={value} value={value} disabled={value !== "PROJECT_REPORT" && !engagementID}>{label}</option>
          ))}
        </select>
        <input value={description} onChange={(event) => setDescription(event.target.value)} maxLength={4000} placeholder="报告说明（可选）" aria-label="报告说明" />
        <button type="submit" disabled={saving || !title.trim()}>{saving ? "创建中…" : "创建报告"}</button>
      </form>
      {error && <div className="report-manager-error" role="alert">{error}</div>}
      {reports.length === 0 && !loading ? (
        <div className="report-manager-empty">当前项目还没有报告。创建报告后，可基于项目真实数据生成固定快照。</div>
      ) : (
        <div className="report-manager-body">
          <div className="report-list">
            {reports.map((item) => (
              <button type="button" key={item.id} className={"report-list-item " + (item.id === selectedReportID ? "selected" : "")} onClick={() => setSelectedReportID(item.id)}>
                <strong>{item.title}</strong>
                <span>{reportTypeLabels[item.report_type]} · {item.status}</span>
              </button>
            ))}
          </div>
          {selectedReport && (
            <div className="report-detail">
              <div className="report-detail-head">
                <div><strong>{selectedReport.title}</strong><span>{reportTypeLabels[selectedReport.report_type]} · {versions.length} 个版本</span></div>
                <button type="button" onClick={() => void generate()} disabled={generating || (job !== null && !jobIsTerminal(job.status))}>
                  {generating ? "提交中…" : "生成 Markdown + HTML"}
                </button>
              </div>
              <p className="report-format-note">PDF 与 DOCX 当前未实现，不会以占位文件冒充已生成格式。</p>
              {job && job.report_id === selectedReport.id && (
                <div className="report-job-state">
                  <span>任务 {job.status} · {job.stage} · {job.progress}%</span>
                  <div className="report-progress"><i style={{ width: Math.max(0, Math.min(100, job.progress)) + "%" }} /></div>
                  {job.last_error_message && <small>{job.last_error_code}: {job.last_error_message}</small>}
                </div>
              )}
              {versions.length > 0 && <div className="report-version-label">最近版本：v{versions[0].version_number} · {versions[0].status}</div>}
              <div className="report-artifact-list">
                {artifacts.map((artifact) => (
                  <div className="report-artifact-row" key={artifact.id}>
                    <div><strong>{artifact.filename}</strong><span>{artifact.format} · {(artifact.size_bytes / 1024).toFixed(1)} KiB · SHA-256 {artifact.content_hash.slice(0, 16)}…</span></div>
                    <button type="button" onClick={() => void download(artifact)} disabled={artifact.status !== "COMPLETED"}>下载</button>
                  </div>
                ))}
                {artifacts.length === 0 && <span className="report-artifact-empty">尚无可下载文件。</span>}
              </div>
            </div>
          )}
        </div>
      )}
    </section>
  );
}
