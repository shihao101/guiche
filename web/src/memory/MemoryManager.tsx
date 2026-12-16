import { useCallback, useEffect, useState } from "react";

interface ProjectOption {
  id: string;
  name: string;
  workspace_name: string;
}
interface MemoryRecord {
  id: string;
  scope_type: string;
  scope_id?: string;
  project_id: string;
  runtime_run_id?: string;
  task_id?: string;
  runtime_turn_id?: string;
  memory_type: string;
  title: string;
  content: string;
  source_type: string;
  source_reference: string;
  confidence: number;
  trust_level: string;
  status: string;
  version: number;
  created_at: string;
  updated_at: string;
  valid_until?: string | null;
}
interface MemoryVersion {
  id: string;
  version: number;
  content: string;
  source_type: string;
  source_reference: string;
  confidence: number;
  trust_level: string;
  change_reason: string;
  changed_by_type: string;
  created_at: string;
  valid_until?: string | null;
}
interface MemoryCandidate {
  id: string;
  reason: string;
  review_status: string;
  created_at: string;
  memory: MemoryRecord;
}
interface MemoryRelationship {
  id:string;
  project_id:string;
  source_memory_id:string;
  source_title:string;
  target_memory_id:string;
  target_title:string;
  relationship_type:string;
  reason:string;
  status:string;
  created_by:string;
  created_at:string;
  updated_by?:string;
  change_reason?:string;
  updated_at:string;
}
interface MemoryResponse {
  data?: { items?: MemoryRecord[]; pending_candidates?: MemoryCandidate[] };
  error?: { message?: string };
}

const scopeLabels: Record<string,string> = {
  TURN: "Turn", RUN: "Run", TASK: "Task", PROJECT: "Project", GLOBAL: "Global"
};
const statusLabels: Record<string,string> = {
  CANDIDATE: "待审核", ACTIVE: "已启用", SUPERSEDED: "已被替代",
  EXPIRED: "已过期", INVALIDATED: "已失效", ARCHIVED: "已归档"
};
const trustLabels: Record<string,string> = {
  T1: "T1 · 最高可信", T2: "T2 · 高可信", T3: "T3 · 普通可信",
  T4: "T4 · 低可信", T5: "T5 · 未验证"
};

function csrfToken(): string {
  const match = document.cookie.split("; ").find(value => value.startsWith("gq_csrf="));
  return match ? decodeURIComponent(match.slice("gq_csrf=".length)) : "";
}
async function apiRequest(path: string, init: RequestInit = {}): Promise<Response> {
  const headers = new Headers(init.headers);
  headers.set("Accept", "application/json");
  if (init.body !== undefined) {
    headers.set("Content-Type", "application/json");
    headers.set("X-CSRF-Token", csrfToken());
  }
  return fetch(path, { ...init, headers, credentials: "same-origin", cache: "no-store" });
}
function timeLabel(value: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "—" : new Intl.DateTimeFormat("zh-CN", {
    year: "numeric", month: "2-digit", day: "2-digit",
    hour: "2-digit", minute: "2-digit"
  }).format(date);
}
function confidenceLabel(value: number): string {
  return Number.isFinite(value) ? (value * 100).toFixed(0) + "%" : "—";
}

function memoryRelationshipCSRFToken():string {
  const match=document.cookie.split("; ").find(value=>value.startsWith("gq_csrf="));
  return match?decodeURIComponent(match.slice("gq_csrf=".length)):"";
}
async function memoryRelationshipRequest(path:string,init:RequestInit={}):Promise<Response> {
  const headers=new Headers(init.headers);
  headers.set("Accept","application/json");
  if(init.body!==undefined){
    headers.set("Content-Type","application/json");
    headers.set("X-CSRF-Token",memoryRelationshipCSRFToken());
  }
  return fetch(path,{...init,headers,credentials:"same-origin",cache:"no-store"});
}

export function MemoryManager() {
  const [projects, setProjects] = useState<ProjectOption[]>([]);
  const [projectID, setProjectID] = useState("");
  const [records, setRecords] = useState<MemoryRecord[]>([]);
  const [candidates, setCandidates] = useState<MemoryCandidate[]>([]);
  const [reviewReason, setReviewReason] = useState("");
  const [busyCandidateID, setBusyCandidateID] = useState<string | null>(null);
  const [busyMemoryID, setBusyMemoryID] = useState<string | null>(null);
  const [versions, setVersions] = useState<Record<string, MemoryVersion[]>>({});
  const [relationshipSourceID,setRelationshipSourceID]=useState("");
  const [relationshipTargetID,setRelationshipTargetID]=useState("");
  const [relationshipType,setRelationshipType]=useState("RELATED_TO");
  const [relationshipReason,setRelationshipReason]=useState("");
  const [relationshipRemovalReason,setRelationshipRemovalReason]=useState("");
  const [relationships,setRelationships]=useState<MemoryRelationship[]>([]);
  const [relationshipsLoading,setRelationshipsLoading]=useState(false);
  const [relationshipSaving,setRelationshipSaving]=useState(false);
  const [statusReasons, setStatusReasons] = useState<Record<string, string>>({});
  const [expirationValues, setExpirationValues] = useState<Record<string, string>>({});
  const [expirationReasons, setExpirationReasons] = useState<Record<string, string>>({});
  const [loadingProjects, setLoadingProjects] = useState(true);
  const [loadingMemory, setLoadingMemory] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const loadMemory = useCallback(async (id: string) => {
    if (!id) {
      setRecords([]);
      setCandidates([]);
      return;
    }
    setLoadingMemory(true);
    setError(null);
    try {
      const response = await apiRequest("/api/v1/projects/" + encodeURIComponent(id) + "/memory");
      const payload = await response.json() as MemoryResponse;
      if (!response.ok) throw new Error(payload.error?.message ?? "读取项目 Memory 失败");
      setRecords(payload.data?.items ?? []);
      setCandidates(payload.data?.pending_candidates ?? []);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "读取项目 Memory 失败");
      setRecords([]);
      setCandidates([]);
    } finally {
      setLoadingMemory(false);
    }
  }, []);

  const loadProjects = useCallback(async () => {
    setLoadingProjects(true);
    setError(null);
    try {
      const workspaceResponse = await apiRequest("/api/v1/workspaces");
      const workspacePayload = await workspaceResponse.json() as {
        data?: { items?: { id: string; name: string }[] };
        error?: { message?: string };
      };
      if (!workspaceResponse.ok) throw new Error(workspacePayload.error?.message ?? "读取 Workspace 失败");
      const grouped = await Promise.all((workspacePayload.data?.items ?? []).map(async workspace => {
        const response = await apiRequest("/api/v1/projects?workspace_id=" + encodeURIComponent(workspace.id));
        const payload = await response.json() as {
          data?: { items?: { id: string; name: string }[] };
          error?: { message?: string };
        };
        if (!response.ok) throw new Error(payload.error?.message ?? "读取项目列表失败");
        return (payload.data?.items ?? []).map(project => ({
          id: project.id, name: project.name, workspace_name: workspace.name
        }));
      }));
      const next = grouped.flat();
      setProjects(next);
      setProjectID(current => next.some(item => item.id === current) ? current : (next[0]?.id ?? ""));
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "读取项目列表失败");
      setProjects([]);
      setProjectID("");
    } finally {
      setLoadingProjects(false);
    }
  }, []);

  useEffect(() => { void loadProjects(); }, [loadProjects]);
  useEffect(() => { void loadMemory(projectID); }, [loadMemory, projectID]);

  const reviewCandidate = async (candidate: MemoryCandidate, decision: "APPROVED" | "REJECTED") => {
    if (busyCandidateID) return;
    setBusyCandidateID(candidate.id);
    setError(null);
    setNotice(null);
    try {
      const response = await apiRequest(
        "/api/v1/projects/" + encodeURIComponent(projectID) + "/memory/candidates/" +
          encodeURIComponent(candidate.id) + "/review",
        { method: "POST", body: JSON.stringify({ decision, reason: reviewReason }) }
      );
      const payload = await response.json().catch(() => null) as { error?: { message?: string } } | null;
      if (!response.ok) throw new Error(payload?.error?.message ?? "审核 Memory Candidate 失败");
      setNotice(decision === "APPROVED"
        ? "候选记忆已批准并进入该项目的 ACTIVE Memory。"
        : "候选记忆已拒绝并标记为失效。");
      setReviewReason("");
      await loadMemory(projectID);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "审核 Memory Candidate 失败");
    } finally {
      setBusyCandidateID(null);
    }
  };

  const loadVersions = async (item: MemoryRecord) => {
    if (versions[item.id]) {
      setVersions(current => {
        const next = { ...current };
        delete next[item.id];
        return next;
      });
      return;
    }
    try {
      const response = await apiRequest(
        "/api/v1/projects/" + encodeURIComponent(projectID) + "/memory/" +
          encodeURIComponent(item.id) + "/versions"
      );
      const payload = await response.json() as { data?: { items?: MemoryVersion[] }; error?: { message?: string } };
      if (!response.ok) throw new Error(payload.error?.message ?? "读取 Memory 版本历史失败");
      setVersions(current => ({ ...current, [item.id]: payload.data?.items ?? [] }));
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "读取 Memory 版本历史失败");
    }
  };

  const changeMemoryStatus = async (item: MemoryRecord, status: "ARCHIVED" | "INVALIDATED") => {
    if (busyMemoryID) return;
    const reason = (statusReasons[item.id] ?? "").trim();
    if (!reason) {
      setError("请填写记忆状态变更原因。");
      return;
    }
    setBusyMemoryID(item.id);
    setError(null);
    setNotice(null);
    try {
      const response = await apiRequest(
        "/api/v1/projects/" + encodeURIComponent(projectID) + "/memory/" + encodeURIComponent(item.id),
        { method: "PATCH", body: JSON.stringify({ status, reason }) }
      );
      const payload = await response.json().catch(() => null) as { error?: { message?: string } } | null;
      if (!response.ok) throw new Error(payload?.error?.message ?? "更新 Memory 状态失败");
      setNotice(status === "ARCHIVED" ? "记忆已归档，历史版本仍可查看。" : "记忆已标记失效，历史版本仍可查看。");
      await loadMemory(projectID);
      if (versions[item.id]) {
        const historyResponse = await apiRequest(
          "/api/v1/projects/" + encodeURIComponent(projectID) + "/memory/" +
            encodeURIComponent(item.id) + "/versions"
        );
        const historyPayload = await historyResponse.json() as { data?: { items?: MemoryVersion[] } };
        if (historyResponse.ok) {
          setVersions(current => ({ ...current, [item.id]: historyPayload.data?.items ?? [] }));
        }
      }
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "更新 Memory 状态失败");
    } finally {
      setBusyMemoryID(null);
    }
  };

  const updateMemoryExpiration = async (item: MemoryRecord) => {
    if (busyMemoryID) return;
    const reason = (expirationReasons[item.id] ?? "").trim();
    if (!reason) { setError("调整记忆有效期必须填写原因。"); return; }
    const localValue = expirationValues[item.id] ?? "";
    const parsedDate = localValue ? new Date(localValue) : null;
    if (parsedDate && Number.isNaN(parsedDate.getTime())) { setError("有效期时间格式无效。"); return; }
    const validUntil = parsedDate ? parsedDate.toISOString() : null;
    setBusyMemoryID(item.id); setError(null); setNotice(null);
    try {
      const response = await apiRequest(
        "/api/v1/projects/" + encodeURIComponent(projectID) + "/memory/" +
          encodeURIComponent(item.id) + "/expiration",
        { method: "PATCH", body: JSON.stringify({ valid_until: validUntil, reason }) }
      );
      const payload = await response.json().catch(() => null) as { error?: { message?: string } } | null;
      if (!response.ok) throw new Error(payload?.error?.message ?? "调整记忆有效期失败");
      setNotice(validUntil ? "记忆有效期已更新；到期后将自动退出 Agent 检索结果。" : "记忆有效期已清除。");
      setExpirationReasons(current => ({ ...current, [item.id]: "" }));
      await loadMemory(projectID);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "调整记忆有效期失败");
    } finally { setBusyMemoryID(null); }
  };

  const loadRelationships = async (sourceMemoryID:string) => {
    const sourceID=sourceMemoryID.trim();
    if(!projectID||!sourceID){setRelationships([]);return;}
    setRelationshipsLoading(true);
    try{
      const response=await memoryRelationshipRequest("/api/v1/projects/"+encodeURIComponent(projectID)+"/memory/"+encodeURIComponent(sourceID)+"/relationships");
      const payload=await response.json() as {data?:{items?:MemoryRelationship[]};error?:{message?:string}};
      if(!response.ok)throw new Error(payload.error?.message??"读取记忆关联失败");
      setRelationships(payload.data?.items??[]);
    }catch(reason){setError(reason instanceof Error?reason.message:"读取记忆关联失败");setRelationships([]);}
    finally{setRelationshipsLoading(false);}
  };

  const createRelationship = async () => {
    if(relationshipSaving)return;
    if(!projectID||!relationshipSourceID||!relationshipTargetID||!relationshipReason.trim()){
      setError("请选择两条不同的项目记忆，并填写关联原因。");
      return;
    }
    setRelationshipSaving(true);setError(null);setNotice(null);
    try{
      const response=await memoryRelationshipRequest(
        "/api/v1/projects/"+encodeURIComponent(projectID)+"/memory/"+encodeURIComponent(relationshipSourceID)+"/relationships",
        {method:"POST",body:JSON.stringify({
          target_memory_id:relationshipTargetID,
          relationship_type:relationshipType,
          reason:relationshipReason.trim()
        })}
      );
      const payload=await response.json().catch(()=>null) as {error?:{message?:string}}|null;
      if(!response.ok)throw new Error(payload?.error?.message??"创建记忆关联失败");
      setRelationshipReason("");
      setNotice("项目记忆关联已建立。关联只表示人工维护的知识关系，不会被视为安全证据。");
      await loadRelationships(relationshipSourceID);
    }catch(reason){setError(reason instanceof Error?reason.message:"创建记忆关联失败");}
    finally{setRelationshipSaving(false);}
  };

  const removeRelationship = async (item:MemoryRelationship) => {
    if(relationshipSaving)return;
    if(!relationshipRemovalReason.trim()){
      setError("移除记忆关联前必须填写原因。");
      return;
    }
    setRelationshipSaving(true);setError(null);setNotice(null);
    try{
      const response=await memoryRelationshipRequest(
        "/api/v1/projects/"+encodeURIComponent(projectID)+"/memory/relationships/"+encodeURIComponent(item.id)+"/status",
        {method:"PATCH",body:JSON.stringify({status:"REMOVED",reason:relationshipRemovalReason.trim()})}
      );
      const payload=await response.json().catch(()=>null) as {error?:{message?:string}}|null;
      if(!response.ok)throw new Error(payload?.error?.message??"移除记忆关联失败");
      setRelationshipRemovalReason("");
      setNotice("记忆关联已移除，历史记录仍保留。");
      await loadRelationships(relationshipSourceID);
    }catch(reason){setError(reason instanceof Error?reason.message:"移除记忆关联失败");}
    finally{setRelationshipSaving(false);}
  };

  const visibleRecords = records.filter(item => item.status !== "CANDIDATE");
  const activeCount = records.filter(item => item.status === "ACTIVE").length;

  return (
    <section className="content-section memory-manager">
      <div className="section-heading">
        <div>
          <div className="section-kicker">MEMORY LIFECYCLE · PROJECT SCOPE</div>
          <h2>分层记忆管理</h2>
          <p>查看项目内 Turn、Run、Task 与 Project Memory，审核 AI 生成的候选记忆，并保留来源、可信级别和版本信息。</p>
        </div>
        <button className="secondary-button" type="button" onClick={() => void loadMemory(projectID)}
          disabled={loadingMemory || !projectID}>{loadingMemory ? "刷新中…" : "刷新记忆"}</button>
      </div>

      {error && <div className="login-error" role="alert">{error}</div>}
      {notice && <div className="model-admin-message model-admin-notice" role="status">{notice}</div>}

      <article className="capability-card memory-project-picker">
        <label className="capability-search-label" htmlFor="memory-project-id">当前项目</label>
        <div className="model-form-footer">
          <select id="memory-project-id" aria-label="当前项目" className="capability-search-input"
            value={projectID} onChange={event => setProjectID(event.target.value)}
            disabled={loadingProjects || projects.length === 0}>
            {projects.length === 0
              ? <option value="">没有可访问的项目</option>
              : projects.map(item => <option key={item.id} value={item.id}>{item.workspace_name} / {item.name}</option>)}
          </select>
          <button className="secondary-button" type="button" onClick={() => void loadProjects()} disabled={loadingProjects}>
            {loadingProjects ? "读取中…" : "刷新项目"}
          </button>
        </div>
      </article>

      <div className="worker-fleet-summary">
        <div><span>Memory 记录</span><strong>{records.length}</strong></div>
        <div><span>已启用</span><strong>{activeCount}</strong></div>
        <div><span>待人工审核</span><strong>{candidates.length}</strong></div>
      </div>

      <div className="model-admin-section-heading"><h3>Memory Candidate 审核队列</h3><span>{candidates.length} 条待审核</span></div>
      <p className="workspace-shortcut-copy">模型生成的候选记忆默认不参与正式检索。批准只会使其成为历史上下文，不会将其升级为当前安全事实或 Evidence。</p>
      {loadingMemory && candidates.length === 0
        ? <div className="timeline-panel"><div className="empty-state"><strong>正在读取候选记忆</strong></div></div>
        : candidates.length === 0
          ? <div className="timeline-panel"><div className="empty-state"><strong>当前项目没有待审核记忆</strong><p>Agent 产生的 Memory Candidate 会在这里等待人工审核。</p></div></div>
          : <div className="capability-card-list memory-candidate-list">
            {candidates.map(candidate => (
              <article className="capability-card" key={candidate.id}>
                <div className="capability-card-heading">
                  <div><strong>{candidate.memory.title}</strong><code>{scopeLabels[candidate.memory.scope_type] ?? candidate.memory.scope_type} · {candidate.memory.memory_type}</code></div>
                  <span className="worker-state worker-state-restarting">待审核</span>
                </div>
                <p>{candidate.memory.content}</p>
                <div className="capability-meta">
                  <span>来源 <strong>{candidate.memory.source_type}</strong></span>
                  <span>可信级别 <strong>{trustLabels[candidate.memory.trust_level] ?? candidate.memory.trust_level}</strong></span>
                  <span>置信度 <strong>{confidenceLabel(candidate.memory.confidence)}</strong></span>
                  <span>版本 <strong>v{candidate.memory.version}</strong></span>
                </div>
                <div className="capability-tool-binding"><span>候选理由</span><small>{candidate.reason}</small></div>
                {candidate.memory.source_reference && <div className="capability-tool-binding"><span>来源引用</span><small>{candidate.memory.source_reference}</small></div>}
                <label className="capability-search-label" htmlFor={"memory-review-reason-" + candidate.id}>审核备注（可选）</label>
                <textarea id={"memory-review-reason-" + candidate.id} className="skill-document-editor" rows={2}
                  value={reviewReason} onChange={event => setReviewReason(event.target.value)} placeholder="记录批准或拒绝的理由。" />
                <div className="model-form-footer">
                  <span>提交于 {timeLabel(candidate.created_at)}</span>
                  <div className="workspace-shortcut-actions">
                    <button className="secondary-button" type="button"
                      onClick={() => void reviewCandidate(candidate, "REJECTED")}
                      disabled={busyCandidateID !== null}>{busyCandidateID === candidate.id ? "提交中…" : "拒绝候选"}</button>
                    <button className="primary-button" type="button"
                      onClick={() => void reviewCandidate(candidate, "APPROVED")}
                      disabled={busyCandidateID !== null}>{busyCandidateID === candidate.id ? "提交中…" : "批准并启用"}</button>
                  </div>
                </div>
              </article>
            ))}
          </div>}

      <div className="model-admin-section-heading"><h3>项目 Memory 记录</h3><span>{visibleRecords.length} 条非候选记录</span></div>
      {loadingMemory && visibleRecords.length === 0
        ? <div className="timeline-panel"><div className="empty-state"><strong>正在读取 Memory 记录</strong></div></div>
        : visibleRecords.length === 0
          ? <div className="timeline-panel"><div className="empty-state"><strong>尚无已审核 Memory 记录</strong><p>候选记忆通过人工审核后会在这里显示。</p></div></div>
          : <div className="capability-card-list memory-record-list">
            {visibleRecords.map(item => (
              <article className="capability-card" key={item.id}>
                <div className="capability-card-heading">
                  <div><strong>{item.title}</strong><code>{scopeLabels[item.scope_type] ?? item.scope_type} · {item.memory_type}</code></div>
                  <span className={"worker-state " + (item.status === "ACTIVE" ? "worker-state-healthy" : "worker-state-restarting")}>
                    {statusLabels[item.status] ?? item.status}
                  </span>
                </div>
                <p>{item.content}</p>
                <div className="capability-meta">
                  <span>来源 <strong>{item.source_type}</strong></span>
                  <span>可信级别 <strong>{trustLabels[item.trust_level] ?? item.trust_level}</strong></span>
                  <span>置信度 <strong>{confidenceLabel(item.confidence)}</strong></span>
                  <span>版本 <strong>v{item.version}</strong></span>
                </div>
                <div className="capability-meta">
                  <span>有效期至 <strong>{item.valid_until ? timeLabel(item.valid_until) : "长期有效"}</strong></span>
                </div>
                <div className="model-form-footer">
                  <span>更新于 {timeLabel(item.updated_at)}{item.source_reference ? " · 来源引用 " + item.source_reference : ""}</span>
                  <button className="secondary-button" type="button" onClick={() => void loadVersions(item)}>
                    {versions[item.id] ? "收起版本历史" : "查看版本历史"}
                  </button>
                </div>
                {item.status === "ACTIVE" && <>
                  <label className="capability-search-label" htmlFor={"memory-expiration-" + item.id}>有效期（留空表示长期有效）</label>
                  <input id={"memory-expiration-" + item.id} className="capability-search-input" type="datetime-local"
                    value={expirationValues[item.id] ?? (item.valid_until ? new Date(item.valid_until).toISOString().slice(0,16) : "")}
                    onChange={event => setExpirationValues(current => ({ ...current, [item.id]: event.target.value }))} />
                  <label className="capability-search-label" htmlFor={"memory-expiration-reason-" + item.id}>有效期调整原因</label>
                  <textarea id={"memory-expiration-reason-" + item.id} className="skill-document-editor" rows={2}
                    value={expirationReasons[item.id] ?? ""}
                    onChange={event => setExpirationReasons(current => ({ ...current, [item.id]: event.target.value }))}
                    placeholder="说明设置或清除有效期的原因。" />
                  <div className="model-form-footer">
                    <span>有效期变更会追加不可变版本并写入审计记录。</span>
                    <button className="secondary-button" type="button" onClick={() => void updateMemoryExpiration(item)}
                      disabled={busyMemoryID !== null || !(expirationReasons[item.id] ?? "").trim()}>
                      {busyMemoryID === item.id ? "提交中…" : "保存有效期"}
                    </button>
                  </div>
                  <label className="capability-search-label" htmlFor={"memory-status-reason-" + item.id}>记忆状态变更原因</label>
                  <textarea id={"memory-status-reason-" + item.id} className="skill-document-editor" rows={2}
                    value={statusReasons[item.id] ?? ""}
                    onChange={event => setStatusReasons(current => ({ ...current, [item.id]: event.target.value }))}
                    placeholder="归档或标记失效必须说明原因。" />
                  <div className="model-form-footer">
                    <span>状态变更会追加一个不可变版本并写入审计记录。</span>
                    <div className="workspace-shortcut-actions">
                      <button className="secondary-button" type="button"
                        onClick={() => void changeMemoryStatus(item, "INVALIDATED")}
                        disabled={busyMemoryID !== null || !(statusReasons[item.id] ?? "").trim()}>
                        {busyMemoryID === item.id ? "提交中…" : "标记失效"}
                      </button>
                      <button className="secondary-button" type="button"
                        onClick={() => void changeMemoryStatus(item, "ARCHIVED")}
                        disabled={busyMemoryID !== null || !(statusReasons[item.id] ?? "").trim()}>
                        {busyMemoryID === item.id ? "提交中…" : "归档"}
                      </button>
                    </div>
                  </div>
                </>}
                {versions[item.id] && <div className="skill-version-list">
                  {versions[item.id].map(version => (
                    <div className="skill-version-row" key={version.id}>
                      <div><strong>v{version.version}</strong><small>{version.changed_by_type} · {version.source_type} · {version.trust_level}</small></div>
                      <small>{version.change_reason} · {timeLabel(version.created_at)}</small>
                    </div>
                  ))}
                </div>}
              </article>
            ))}
          </div>}
        <article className="capability-card memory-relationship-manager">
      <div className="capability-card-heading">
        <div><strong>项目记忆关系</strong><code>PROJECT-SCOPED KNOWLEDGE GRAPH</code></div>
        <span className="worker-state worker-state-restarting">人工维护 · 非安全证据</span>
      </div>
      <p>为同一项目的 ACTIVE 记忆建立关系。SUPERSEDES、CONTRADICTS 等关系只表达知识关联，不会自动修改记忆内容，也不会成为 Finding 或 Evidence。</p>
      <label className="capability-search-label" htmlFor="memory-relationship-source">源记忆</label>
      <select id="memory-relationship-source" className="capability-search-input" value={relationshipSourceID}
        onChange={event=>{setRelationshipSourceID(event.target.value);setRelationshipTargetID("");void loadRelationships(event.target.value);}}>
        <option value="">选择源记忆</option>
        {records.filter(item=>item.status==="ACTIVE").map(item=><option key={item.id} value={item.id}>{item.title}</option>)}
      </select>
      <label className="capability-search-label" htmlFor="memory-relationship-target">目标记忆</label>
      <select id="memory-relationship-target" className="capability-search-input" value={relationshipTargetID} onChange={event=>setRelationshipTargetID(event.target.value)}>
        <option value="">选择目标记忆</option>
        {records.filter(item=>item.status==="ACTIVE"&&item.id!==relationshipSourceID).map(item=><option key={item.id} value={item.id}>{item.title}</option>)}
      </select>
      <label className="capability-search-label" htmlFor="memory-relationship-type">关系类型</label>
      <select id="memory-relationship-type" className="capability-search-input" value={relationshipType} onChange={event=>setRelationshipType(event.target.value)}>
        <option value="RELATED_TO">相关</option>
        <option value="SUPERSEDES">替代旧记忆</option>
        <option value="CONTRADICTS">存在冲突</option>
        <option value="DERIVED_FROM">来源/派生</option>
        <option value="DUPLICATES">重复记录</option>
      </select>
      <label className="capability-search-label" htmlFor="memory-relationship-reason">建立关联原因</label>
      <textarea id="memory-relationship-reason" className="skill-document-editor" rows={2} value={relationshipReason}
        onChange={event=>setRelationshipReason(event.target.value)} placeholder="说明两条记忆之间的关系及依据。"/>
      <div className="model-form-footer">
        <span>只允许当前项目内的 ACTIVE 记忆建立关系。</span>
        <button className="primary-button" type="button" onClick={()=>void createRelationship()}
          disabled={relationshipSaving||!relationshipSourceID||!relationshipTargetID||!relationshipReason.trim()}>
          {relationshipSaving?"保存中…":"建立关联"}
        </button>
      </div>
      <div className="model-admin-section-heading"><h3>已建立的关联</h3><span>{relationships.length} 条</span></div>
      {relationshipsLoading?<p className="workspace-shortcut-copy">正在读取关联…</p>:relationships.length===0?<p className="workspace-shortcut-copy">选择源记忆后查看关联；没有关联时可在上方创建。</p>:
        <div className="skill-version-list">{relationships.map(item=><div className="skill-version-row" key={item.id}>
          <div><strong>{item.relationship_type} · {item.status==="ACTIVE"?"有效":"已移除"}</strong>
            <small>{item.source_title} → {item.target_title}</small>
            <small>{item.reason}{item.change_reason?" · "+item.change_reason:""}</small>
          </div>
          {item.status==="ACTIVE"&&<button className="secondary-button" type="button" onClick={()=>void removeRelationship(item)} disabled={relationshipSaving}>移除关联</button>}
        </div>)}</div>}
      {relationships.some(item=>item.status==="ACTIVE")&&<div>
        <label className="capability-search-label" htmlFor="memory-relationship-removal-reason">移除原因</label>
        <textarea id="memory-relationship-removal-reason" className="skill-document-editor" rows={2}
          value={relationshipRemovalReason} onChange={event=>setRelationshipRemovalReason(event.target.value)}
          placeholder="移除关联需要保留原因。"/>
      </div>}
    </article>
</section>
  );
}
