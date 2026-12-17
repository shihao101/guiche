import { useCallback, useEffect, useState } from "react";
import type { FormEvent } from "react";
import * as api from "./project-api";
import type { AssessmentFinding, CoverageResult, Engagement, EvidenceRecord, Project, Workspace } from "./project-api";
import "./project-workspace.css";
import { AuthorizationPanel } from "./AuthorizationPanel";
import { ProjectActivityTimeline } from "./ProjectActivityTimeline";
import { AssetInventory } from "./AssetInventory";
import { ReportManager } from "./ReportManager";
import { RuntimeRunManager } from "./RuntimeRunManager";
import { TestIdentityManager } from "./TestIdentityManager";

const domains = [
  ["WEB", "Web"], ["API", "API"], ["CLOUD", "云"],
  ["MOBILE_APP", "移动 APP"], ["MINI_PROGRAM", "小程序"], ["LLM", "LLM 应用"],
] as const;

function findingStatusLabel(status: string): string {
  switch (status) {
    case "CANDIDATE": return "待独立裁决";
    case "UNDER_REVIEW": return "待人工/运行时复核";
    case "CONFIRMED": return "已确认";
    case "REJECTED": return "已驳回";
    case "DUPLICATE": return "重复项";
    case "ACCEPTED_RISK": return "已接受风险";
    default: return status;
  }
}

function coverageStatusLabel(status: string): string {
  switch (status) {
    case "NOT_ASSESSED": return "未评估";
    case "PLANNED": return "已计划";
    case "IN_PROGRESS": return "进行中";
    case "TESTED_NO_ISSUE": return "已测试 · 未发现问题";
    case "CANDIDATE_FOUND": return "发现候选项";
    case "CONFIRMED": return "已确认";
    case "NOT_APPLICABLE": return "不适用";
    case "BLOCKED": return "受阻";
    case "NOT_TESTED": return "未测试";
    case "EXCLUDED": return "已排除";
    default: return status;
  }
}

function findingJudgeReasoning(value: string): string {
  try {
    const parsed = JSON.parse(value) as { judge?: { reasoning?: unknown } };
    return typeof parsed.judge?.reasoning === "string" ? parsed.judge.reasoning : "";
  } catch {
    return "";
  }
}

export type ProjectWorkspaceView = "all" | "assets" | "engagements" | "activity" | "authorization" | "reports" | "assessment" | "runs";

export function ProjectWorkspace({ view = "all" }: { view?: ProjectWorkspaceView }) {
  const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
  const [workspaceID, setWorkspaceID] = useState("");
  const [projects, setProjects] = useState<Project[]>([]);
  const [selectedProjectID, setSelectedProjectID] = useState("");
  const [engagements, setEngagements] = useState<Engagement[]>([]);
  const [selectedEngagementID, setSelectedEngagementID] = useState("");
  const [evidenceItems, setEvidenceItems] = useState<EvidenceRecord[]>([]);
  const [evidenceLoading, setEvidenceLoading] = useState(false);
  const [findings, setFindings] = useState<AssessmentFinding[]>([]);
  const [coverage, setCoverage] = useState<CoverageResult | null>(null);
  const [resultsLoading, setResultsLoading] = useState(false);
  const [evidenceUploading, setEvidenceUploading] = useState(false);
  const [evidenceFile, setEvidenceFile] = useState<File | null>(null);
  const [evidenceSummary, setEvidenceSummary] = useState("");
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [projectFormOpen, setProjectFormOpen] = useState(false);
  const [engagementFormOpen, setEngagementFormOpen] = useState(false);
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [storagePath, setStoragePath] = useState("");
  const [engagementName, setEngagementName] = useState("");
  const [engagementDescription, setEngagementDescription] = useState("");
  const [authorizationID, setAuthorizationID] = useState("");
  const [selectedDomains, setSelectedDomains] = useState<string[]>(domains.map(([key]) => key));

  const selectedProject = projects.find((item) => item.id === selectedProjectID) ?? null;
  const currentWorkspace = workspaces.find((item) => item.id === workspaceID);
  const visible = (section: ProjectWorkspaceView) => view === "all" || view === section;

  const loadProjects = useCallback(async (id: string) => {
    setLoading(true);
    setError(null);
    try {
      const items = await api.listProjects(id);
      setProjects(items);
      setSelectedProjectID((current) => items.some((item) => item.id === current) ? current : (items[0]?.id ?? ""));
    } catch (reason) {
      setProjects([]);
      setSelectedProjectID("");
      setError(reason instanceof Error ? reason.message : "加载项目失败。");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    let active = true;
    api.listWorkspaces().then((items) => {
      if (!active) return;
      setWorkspaces(items);
      setWorkspaceID(items[0]?.id ?? "");
      if (items.length === 0) setLoading(false);
    }).catch((reason: unknown) => {
      if (active) {
        setError(reason instanceof Error ? reason.message : "加载工作空间失败。");
        setLoading(false);
      }
    });
    return () => { active = false; };
  }, []);

  useEffect(() => {
    if (workspaceID) void loadProjects(workspaceID);
  }, [workspaceID, loadProjects]);

  useEffect(() => {
    if (!selectedProjectID) {
      setEngagements([]);
      setSelectedEngagementID("");
      return;
    }
    let active = true;
    api.listEngagements(selectedProjectID).then((items) => {
      if (active) {
        setEngagements(items);
        setSelectedEngagementID((current) => items.some((item) => item.id === current) ? current : (items[0]?.id ?? ""));
      }
    }).catch((reason: unknown) => {
      if (active) setError(reason instanceof Error ? reason.message : "加载测试活动失败。");
    });
    return () => { active = false; };
  }, [selectedProjectID]);

  useEffect(() => {
    if (!selectedProjectID || !selectedEngagementID) {
      setEvidenceItems([]);
      return;
    }
    let active = true;
    setEvidenceLoading(true);
    api.listEvidence(selectedProjectID, selectedEngagementID).then((items) => {
      if (active) setEvidenceItems(items);
    }).catch((reason: unknown) => {
      if (active) setError(reason instanceof Error ? reason.message : "加载证据列表失败。");
    }).finally(() => {
      if (active) setEvidenceLoading(false);
    });
    return () => { active = false; };
  }, [selectedProjectID, selectedEngagementID]);

  useEffect(() => {
    if (!selectedProjectID || !selectedEngagementID) {
      setFindings([]);
      setCoverage(null);
      return;
    }
    let active = true;
    setResultsLoading(true);
    Promise.all([
      api.listFindings(selectedProjectID, selectedEngagementID),
      api.listCoverage(selectedProjectID, selectedEngagementID),
    ]).then(([findingItems, coverageResult]) => {
      if (!active) return;
      setFindings(findingItems);
      setCoverage(coverageResult);
    }).catch((reason: unknown) => {
      if (active) setError(reason instanceof Error ? reason.message : "加载漏洞与覆盖结果失败。");
    }).finally(() => {
      if (active) setResultsLoading(false);
    });
    return () => { active = false; };
  }, [selectedProjectID, selectedEngagementID]);

  const submitEvidence = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!selectedProjectID || !selectedEngagementID || !evidenceFile) return;
    setEvidenceUploading(true);
    setError(null);
    try {
      const created = await api.uploadEvidence(
        selectedProjectID, selectedEngagementID, evidenceFile, evidenceSummary.trim(),
      );
      setEvidenceItems((items) => [created, ...items]);
      setEvidenceFile(null);
      setEvidenceSummary("");
      const input = document.getElementById("evidence-file-input") as HTMLInputElement | null;
      if (input) input.value = "";
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "上传证据失败。");
    } finally {
      setEvidenceUploading(false);
    }
  };

  const submitProject = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!workspaceID || !name.trim()) return;
    setSaving(true);
    setError(null);
    try {
      const created = await api.createProject({
        workspace_id: workspaceID,
        name: name.trim(),
        description: description.trim(),
        storage_path: storagePath.trim(),
      });
      setProjects((items) => [created, ...items]);
      setSelectedProjectID(created.id);
      setProjectFormOpen(false);
      setName("");
      setDescription("");
      setStoragePath("");
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "创建项目失败。");
    } finally {
      setSaving(false);
    }
  };

  const submitEngagement = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!selectedProject || !engagementName.trim() || selectedDomains.length === 0) return;
    setSaving(true);
    setError(null);
    try {
      const created = await api.createEngagement(selectedProject.id, {
        name: engagementName.trim(),
        description: engagementDescription.trim(),
        authorization_id: authorizationID.trim(),
        domains: selectedDomains,
      });
      setEngagements((items) => [created, ...items]);
      setEngagementFormOpen(false);
      setEngagementName("");
      setEngagementDescription("");
      setAuthorizationID("");
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "创建测试活动失败。");
    } finally {
      setSaving(false);
    }
  };

  const toggleDomain = (domain: string) => {
    setSelectedDomains((items) => items.includes(domain)
      ? items.filter((item) => item !== domain)
      : [...items, domain]);
  };

  return (
    <section className="project-directory" aria-label="项目目录">
      <div className="project-directory-toolbar">
        <label className="project-workspace-select">
          <span>工作空间</span>
          <select value={workspaceID} onChange={(event) => setWorkspaceID(event.target.value)} disabled={workspaces.length === 0}>
            {workspaces.map((item) => <option value={item.id} key={item.id}>{item.name}</option>)}
          </select>
        </label>
        <button className="primary-button" type="button" onClick={() => setProjectFormOpen(true)} disabled={!workspaceID}>＋ 新建项目</button>
      </div>

      {error && <div className="project-api-error" role="alert">{error}</div>}

      <div className="project-root-card">
        <div className="project-root-symbol">▰</div>
        <div className="project-root-copy">
          <strong>{currentWorkspace?.name ?? "项目主目录"}</strong>
          <span>主目录 · {projects.length} 个项目 · 每个项目有独立且固定的存储根目录</span>
        </div>
        <span className="project-root-state">{loading ? "同步中" : "已同步"}</span>
      </div>

      {loading ? (
        <div className="project-list-state">正在从 PostgreSQL 加载项目记录…</div>
      ) : projects.length === 0 ? (
        <div className="project-list-state project-list-empty">
          <strong>此工作空间还没有项目</strong>
          <span>创建项目后，项目会作为独立子目录显示在主目录下。</span>
          <button className="secondary-button" type="button" onClick={() => setProjectFormOpen(true)}>创建第一个项目</button>
        </div>
      ) : (
        <div className="project-child-grid">
          {projects.map((item) => (
            <button
              className={"project-child-card " + (item.id === selectedProjectID ? "project-child-selected" : "")}
              type="button" key={item.id} onClick={() => setSelectedProjectID(item.id)}
            >
              <span className="project-child-icon">▰</span>
              <span className="project-child-main">
                <strong>{item.name}</strong>
                <small>{item.description || "暂无项目描述"}</small>
                <em>{item.status === "ACTIVE" ? "有效" : item.status}</em>
              </span>
            </button>
          ))}
        </div>
      )}

      {selectedProject && (
        <div className="selected-project-panel">
          <div className="selected-project-head">
            <div>
              <span className="selected-project-kicker">CURRENT PROJECT</span>
              <h3>{selectedProject.name}</h3>
              <p>{selectedProject.description || "暂无项目描述"}</p>
            </div>
            <button className="secondary-button" type="button" onClick={() => setEngagementFormOpen(true)}>＋ 新建测试活动</button>
          </div>
          <div className="project-id-row"><span>Project ID</span><code>{selectedProject.id}</code></div>
          {visible("authorization") && (
            <AuthorizationPanel
              projectID={selectedProject.id}
              engagements={engagements}
              onEngagementReady={(ready) => setEngagements((items) => items.map((item) => item.id === ready.id ? ready : item))}
            />
          )}
          {(visible("all") || visible("authorization")) && (
            <TestIdentityManager projectID={selectedProject.id} engagementID={selectedEngagementID || undefined} />
          )}
          {visible("assets") && <AssetInventory projectID={selectedProject.id} engagementID={selectedEngagementID || undefined} />}
          {visible("all") || visible("engagements") ? (
            <div className="engagement-heading"><strong>测试活动（Engagement）</strong><span>{engagements.length} 项</span></div>
          ) : null}
          {visible("activity") && <ProjectActivityTimeline projectID={selectedProject.id} />}
          {visible("reports") && <ReportManager projectID={selectedProject.id} engagementID={selectedEngagementID || undefined} />}
          {visible("runs") && <RuntimeRunManager projectID={selectedProject.id} engagementID={selectedEngagementID || undefined} />}
          {engagements.length > 0 && (
            <label className="evidence-engagement-select">
              <span>{view === "runs" ? "启动测试任务所用的测试活动" : "当前证据归属的测试活动"}</span>
              <select value={selectedEngagementID} onChange={(event) => setSelectedEngagementID(event.target.value)}>
                {engagements.map((item) => <option value={item.id} key={item.id}>{item.name} · {item.status}</option>)}
              </select>
            </label>
          )}
          {(visible("all") || visible("engagements")) && (engagements.length === 0 ? (
            <div className="engagement-empty">尚无测试活动。新建活动只保存 DRAFT 草稿，不会自动开始主动测试。</div>
          ) : (
            <div className="engagement-list">
              {engagements.map((item) => (
                <div className="engagement-row" key={item.id}>
                  <div className="engagement-row-main">
                    <strong>{item.name}</strong>
                    <span>{item.domains.map((domain) => domains.find((entry) => entry[0] === domain)?.[1] ?? domain).join(" · ")}</span>
                  </div>
                  <span className="engagement-draft">{item.status === "DRAFT" ? "草稿" : item.status}</span>
                </div>
              ))}
            </div>
          ))}
          {(visible("all") || visible("assessment")) && selectedEngagementID && (
            <section className="evidence-panel" aria-label="测试证据">
              <div className="evidence-panel-heading">
                <div><strong>测试证据（Evidence）</strong><span>{evidenceItems.length} 份 · 单文件最大 16 MiB</span></div>
                <span>{evidenceLoading ? "同步中…" : "已同步"}</span>
              </div>
              <form className="evidence-upload-form" onSubmit={(event) => void submitEvidence(event)}>
                <label htmlFor="evidence-file-input">上传测试输入 / 证据文件</label>
                <input
                  id="evidence-file-input"
                  type="file"
                  accept=".json,.yaml,.yml,.txt,.md,.apk,.ipa,.zip,.plist,.xml"
                  onChange={(event) => setEvidenceFile(event.target.files?.[0] ?? null)}
                />
                <input
                  value={evidenceSummary}
                  onChange={(event) => setEvidenceSummary(event.target.value)}
                  maxLength={4000}
                  placeholder="证据说明（可选）"
                  aria-label="证据说明"
                />
                <button className="secondary-button" type="submit" disabled={evidenceUploading || !evidenceFile}>
                  {evidenceUploading ? "正在上传…" : "上传到当前测试活动"}
                </button>
                <small>支持 OpenAPI JSON、云配置、APK/IPA、小程序包、LLM 应用配置和文本证据。上传仅保存文件，不会自动启动测试。</small>
              </form>
              {evidenceItems.length === 0 ? (
                <div className="evidence-empty">当前测试活动尚无证据文件。上传配置或测试样本后，AI Agent 才能对这些资料执行静态分析。</div>
              ) : (
                <div className="evidence-list">
                  {evidenceItems.map((item) => (
                    <div className="evidence-row" key={item.id}>
                      <div className="evidence-row-main">
                        <strong>{item.title}</strong>
                        <span>{item.content_type} · {(item.size_bytes / 1024).toFixed(1)} KiB · {item.source_type}</span>
                        <code>{item.content_hash}</code>
                      </div>
                      <div className="evidence-row-meta">
                        <span className={item.integrity_state === "VALID" ? "evidence-valid" : "evidence-invalid"}>{item.integrity_state}</span>
                        <a href={api.evidenceContentURL(selectedProjectID, item.id)}>下载</a>
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </section>
          )}
          {(visible("all") || visible("assessment")) && selectedEngagementID && (
            <section className="assessment-results-panel" aria-label="漏洞判断与测试覆盖">
              <div className="assessment-results-heading">
                <div><strong>AI 评估结果</strong><span>Finding Judge · Evidence · Coverage Matrix</span></div>
                <span>{resultsLoading ? "正在同步…" : "已同步"}</span>
              </div>
              {coverage && (
                <div className="coverage-summary-grid">
                  <div><strong>{coverage.summary.total}</strong><span>覆盖项</span></div>
                  <div><strong>{coverage.summary.assessed}</strong><span>已评估</span></div>
                  <div><strong>{coverage.summary.candidates}</strong><span>候选漏洞</span></div>
                  <div><strong>{coverage.summary.confirmed}</strong><span>已确认</span></div>
                  <div><strong>{coverage.summary.blocked}</strong><span>受阻</span></div>
                  <div><strong>{coverage.summary.completion_rate.toFixed(1)}%</strong><span>覆盖完成率</span></div>
                </div>
              )}
              <div className="assessment-results-subhead">
                <strong>漏洞判断（{findings.length}）</strong>
                <span>仅独立 Judge 的有效结果可进入已确认状态</span>
              </div>
              {findings.length === 0 ? (
                <div className="assessment-results-empty">当前测试活动尚无候选或已确认 Finding。Agent 完成证据分析后，结果会显示在这里。</div>
              ) : (
                <div className="finding-list">
                  {findings.map((item) => (
                    <article className="finding-card" key={item.id}>
                      <div className="finding-card-top">
                        <div className="finding-card-title"><strong>{item.title}</strong><span>{item.domain} · {item.category}</span></div>
                        <div className="finding-card-badges">
                          <span className={"finding-severity severity-" + item.severity.toLowerCase()}>{item.severity}</span>
                          <span className={"finding-status status-" + item.status.toLowerCase()}>{findingStatusLabel(item.status)}</span>
                        </div>
                      </div>
                      <p>{item.description}</p>
                      {findingJudgeReasoning(item.reasoning) && (
                        <div className="finding-judge-note"><strong>独立裁决理由</strong><span>{findingJudgeReasoning(item.reasoning)}</span></div>
                      )}
                      <div className="finding-card-meta">
                        <span>置信度：{item.confidence}</span>
                        <span>Evidence：{item.evidence.length} 份</span>
                        {item.judge_prompt_version && <span>Judge：{item.judge_prompt_version}</span>}
                        {item.reviewed_at && <span>裁决时间：{new Date(item.reviewed_at).toLocaleString()}</span>}
                      </div>
                      {item.impact && <div className="finding-impact"><strong>影响</strong><span>{item.impact}</span></div>}
                      {item.remediation && <div className="finding-impact"><strong>建议</strong><span>{item.remediation}</span></div>}
                      {item.evidence.length > 0 && (
                        <div className="finding-evidence-links">
                          {item.evidence.map((evidence) => (
                            <span key={evidence.id}>{evidence.title} · {evidence.integrity_state}</span>
                          ))}
                        </div>
                      )}
                    </article>
                  ))}
                </div>
              )}
              <div className="assessment-results-subhead">
                <strong>测试覆盖矩阵（{coverage?.items.length ?? 0}）</strong>
                <span>按领域、测试维度和状态追踪</span>
              </div>
              {!coverage || coverage.items.length === 0 ? (
                <div className="assessment-results-empty">尚未生成覆盖矩阵。完成授权并启动人工指令后，AI 将按任务范围更新覆盖状态。</div>
              ) : (
                <div className="coverage-list">
                  {coverage.items.map((item) => (
                    <div className="coverage-row" key={item.id}>
                      <div className="coverage-row-main">
                        <strong>{item.test_case_key}</strong>
                        <span>{item.domain} · {item.category} · {item.test_dimension}</span>
                        <small>{item.description}</small>
                        {item.blocker_reason && <small className="coverage-blocker">阻断原因：{item.blocker_reason}</small>}
                      </div>
                      <span className={"coverage-status coverage-" + item.status.toLowerCase()}>{coverageStatusLabel(item.status)}</span>
                    </div>
                  ))}
                </div>
              )}
            </section>
          )}
        </div>
      )}

      {projectFormOpen && (
        <div className="project-modal-backdrop" role="presentation">
          <form className="project-modal" role="dialog" aria-modal="true" aria-labelledby="create-project-title" onSubmit={(event) => void submitProject(event)}>
            <div className="project-modal-head">
              <div><span>WORKSPACE</span><h3 id="create-project-title">创建项目</h3></div>
              <button type="button" onClick={() => setProjectFormOpen(false)} aria-label="关闭">×</button>
            </div>
            <label htmlFor="project-name">项目名称</label>
            <input id="project-name" value={name} onChange={(event) => setName(event.target.value)} maxLength={160} required autoFocus />
            <label htmlFor="project-description">项目描述</label>
            <textarea id="project-description" value={description} onChange={(event) => setDescription(event.target.value)} maxLength={4000} rows={3} />
            <label htmlFor="project-storage-path">项目存储目录（可选）</label>
            <input id="project-storage-path" value={storagePath} onChange={(event) => setStoragePath(event.target.value)} maxLength={4096} placeholder="留空使用系统默认目录" />
            <p className="project-modal-help">自定义目录必须位于服务端配置的允许根目录内，且父目录已经存在。项目创建后存储路径不可更改。</p>
            <div className="project-modal-actions">
              <button className="secondary-button" type="button" onClick={() => setProjectFormOpen(false)}>取消</button>
              <button className="primary-button" type="submit" disabled={saving || !name.trim()}>{saving ? "正在创建…" : "创建项目"}</button>
            </div>
          </form>
        </div>
      )}

      {engagementFormOpen && selectedProject && (
        <div className="project-modal-backdrop" role="presentation">
          <form className="project-modal" role="dialog" aria-modal="true" aria-labelledby="create-engagement-title" onSubmit={(event) => void submitEngagement(event)}>
            <div className="project-modal-head">
              <div><span>PROJECT · {selectedProject.name}</span><h3 id="create-engagement-title">新建测试活动</h3></div>
              <button type="button" onClick={() => setEngagementFormOpen(false)} aria-label="关闭">×</button>
            </div>
            <label htmlFor="engagement-name">活动名称</label>
            <input id="engagement-name" value={engagementName} onChange={(event) => setEngagementName(event.target.value)} maxLength={160} required autoFocus />
            <label htmlFor="engagement-description">活动描述</label>
            <textarea id="engagement-description" value={engagementDescription} onChange={(event) => setEngagementDescription(event.target.value)} maxLength={4000} rows={2} />
            <label htmlFor="engagement-authorization">授权记录 ID（可选）</label>
            <input id="engagement-authorization" value={authorizationID} onChange={(event) => setAuthorizationID(event.target.value)} placeholder="选择已审核且有效的授权记录 ID" />
            <div className="project-domain-heading">评估领域（默认全部纳入，可按授权范围调整）</div>
            <div className="project-domain-grid">
              {domains.map(([key, label]) => (
                <label key={key} className="project-domain-option">
                  <input type="checkbox" checked={selectedDomains.includes(key)} onChange={() => toggleDomain(key)} />
                  <span>{label}</span>
                </label>
              ))}
            </div>
            <p className="project-modal-help">领域选择仅限定评估范围，不代表固定扫描流程。AI 将根据目标特征、证据和不确定性自主选择能力、工具与执行顺序。创建后状态为 DRAFT，不会自动开始测试；执行仍须完成授权、范围和 Policy 检查并由人工明确启动。</p>
            <div className="project-modal-actions">
              <button className="secondary-button" type="button" onClick={() => setEngagementFormOpen(false)}>取消</button>
              <button className="primary-button" type="submit" disabled={saving || !engagementName.trim() || selectedDomains.length === 0}>{saving ? "正在保存…" : "保存草稿"}</button>
            </div>
          </form>
        </div>
      )}
    </section>
  );
}
