import { useCallback, useEffect, useState } from "react";
import type { FormEvent } from "react";
import * as api from "./project-api";
import type { Engagement, ProjectAuthorization, AuthorizationScopeInput } from "./project-api";
import "./authorization-panel.css";

const targetTypes = [
  "DOMAIN", "SUBDOMAIN", "IP", "CIDR", "URL", "API_ENDPOINT",
  "MOBILE_APP", "MINI_PROGRAM", "CLOUD_RESOURCE", "ENVIRONMENT",
];

interface ScopeDraft {
  target_type: string;
  target_value: string;
  action: "INCLUDE" | "EXCLUDE";
}

interface AuthorizationPanelProps {
  projectID: string;
  engagements: Engagement[];
  onEngagementReady: (engagement: Engagement) => void;
}

function toUTCDate(value: string): string {
  return new Date(value + "T00:00:00.000Z").toISOString();
}

export function AuthorizationPanel({ projectID, engagements, onEngagementReady }: AuthorizationPanelProps) {
  const [items, setItems] = useState<ProjectAuthorization[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [workingID, setWorkingID] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [formOpen, setFormOpen] = useState(false);
  const [name, setName] = useState("");
  const [authorityName, setAuthorityName] = useState("");
  const [reference, setReference] = useState("");
  const [source, setSource] = useState<"USER_ATTESTATION" | "DOCUMENT_REFERENCE">("USER_ATTESTATION");
  const [note, setNote] = useState("");
  const [validFrom, setValidFrom] = useState(new Date().toISOString().slice(0, 10));
  const [validUntil, setValidUntil] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const [scopes, setScopes] = useState<ScopeDraft[]>([
    { target_type: "DOMAIN", target_value: "", action: "INCLUDE" },
  ]);
  const [selectedAuthorization, setSelectedAuthorization] = useState("");

  const refresh = useCallback(async () => {
    setLoading(true);
    try {
      const result = await api.listAuthorizations(projectID);
      setItems(result);
      setSelectedAuthorization((current) =>
        result.some((item) => item.id === current && item.status === "ACTIVE")
          ? current
          : result.find((item) => item.status === "ACTIVE")?.id ?? "",
      );
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "加载授权记录失败。");
    } finally {
      setLoading(false);
    }
  }, [projectID]);

  useEffect(() => { void refresh(); }, [refresh]);

  const updateScope = (index: number, patch: Partial<ScopeDraft>) => {
    setScopes((current) => current.map((scope, position) =>
      position === index ? { ...scope, ...patch } : scope,
    ));
  };

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (saving || !confirmed || scopes.length === 0) return;
    setSaving(true);
    setError(null);
    setNotice(null);
    const validScopes: AuthorizationScopeInput[] = scopes.map((scope) => ({
      target_type: scope.target_type,
      target_value: scope.target_value.trim(),
      action: scope.action,
      constraints: {},
    }));
    try {
      const created = await api.createAuthorization(projectID, {
        name: name.trim(),
        authority_name: authorityName.trim(),
        authorization_reference: reference.trim(),
        authorization_source: source,
        authorization_note: note.trim(),
        valid_from: toUTCDate(validFrom),
        ...(validUntil ? { valid_until: toUTCDate(validUntil) } : {}),
        confirmed,
        scopes: validScopes,
      });
      setItems((current) => [created, ...current]);
      setFormOpen(false);
      setName("");
      setAuthorityName("");
      setReference("");
      setNote("");
      setConfirmed(false);
      setScopes([{ target_type: "DOMAIN", target_value: "", action: "INCLUDE" }]);
      setNotice("授权草稿已保存。它尚未激活，不能用于启动测试活动。");
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "创建授权草稿失败。");
    } finally {
      setSaving(false);
    }
  };

  const activate = async (authorizationID: string) => {
    setWorkingID(authorizationID);
    setError(null);
    setNotice(null);
    try {
      const activated = await api.activateAuthorization(projectID, authorizationID);
      setItems((current) => current.map((item) => item.id === activated.id ? activated : item));
      setSelectedAuthorization(activated.id);
      setNotice("授权已激活。激活记录包含当前用户的明确确认与审计时间。");
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "激活授权失败。");
    } finally {
      setWorkingID("");
    }
  };

  const markReady = async (engagementID: string) => {
    if (!selectedAuthorization) return;
    setWorkingID(engagementID);
    setError(null);
    setNotice(null);
    try {
      const ready = await api.setEngagementReady(projectID, engagementID, selectedAuthorization);
      onEngagementReady(ready);
      setNotice("测试活动已绑定有效授权并进入 READY。仍需人工明确启动 AI 运行。");
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "测试活动无法进入 READY。");
    } finally {
      setWorkingID("");
    }
  };

  const activeItems = items.filter((item) => item.status === "ACTIVE");

  return (
    <section className="authorization-panel">
      <div className="authorization-panel-header">
        <div>
          <span>AUTHORIZATION · SCOPE CONTROL</span>
          <h4>授权与测试范围</h4>
          <p>先建立授权草稿，再由用户明确激活。没有有效 INCLUDE Scope 的活动不能进入 READY。</p>
        </div>
        <button className="secondary-button" type="button" onClick={() => setFormOpen((value) => !value)}>
          {formOpen ? "关闭" : "＋ 新建授权"}
        </button>
      </div>

      {error && <div className="authorization-message authorization-error" role="alert">{error}</div>}
      {notice && <div className="authorization-message authorization-notice" role="status">{notice}</div>}

      {formOpen && (
        <form className="authorization-form" onSubmit={(event) => void submit(event)}>
          <div className="authorization-form-title">
            <strong>创建授权草稿</strong>
            <span>草稿默认不可执行</span>
          </div>
          <div className="authorization-form-grid">
            <label>授权名称
              <input value={name} onChange={(event) => setName(event.target.value)} maxLength={160} required placeholder="例如：年度 Web 应用安全评估授权" />
            </label>
            <label>授权主体 / 资产所有方
              <input value={authorityName} onChange={(event) => setAuthorityName(event.target.value)} maxLength={240} required placeholder="公司、组织或资产所有者" />
            </label>
            <label>授权来源
              <select value={source} onChange={(event) => setSource(event.target.value as typeof source)}>
                <option value="USER_ATTESTATION">用户授权声明</option>
                <option value="DOCUMENT_REFERENCE">书面授权文件引用</option>
              </select>
            </label>
            <label>授权文件编号 / 引用（书面授权必填）
              <input value={reference} onChange={(event) => setReference(event.target.value)} maxLength={1024} placeholder="文件编号、合同号或内部审批引用" />
            </label>
            <label>有效开始日期
              <input type="date" value={validFrom} onChange={(event) => setValidFrom(event.target.value)} required />
            </label>
            <label>有效结束日期（可选）
              <input type="date" value={validUntil} min={validFrom} onChange={(event) => setValidUntil(event.target.value)} />
            </label>
            <label className="authorization-form-full">授权说明 / 限制
              <textarea value={note} onChange={(event) => setNote(event.target.value)} maxLength={4000} rows={2} placeholder="记录批准的测试目的、时段或其他约束。" />
            </label>
          </div>

          <div className="authorization-scope-heading">
            <div><strong>授权范围 Scope</strong><span>INCLUDE 为允许目标，EXCLUDE 优先排除。</span></div>
            <button type="button" className="authorization-add-scope" onClick={() => setScopes((current) => [...current, { target_type: "DOMAIN", target_value: "", action: "INCLUDE" }])}>＋ 添加范围</button>
          </div>
          <div className="authorization-scope-list">
            {scopes.map((scope, index) => (
              <div className="authorization-scope-row" key={index}>
                <select aria-label="目标类型" value={scope.target_type} onChange={(event) => updateScope(index, { target_type: event.target.value })}>
                  {targetTypes.map((type) => <option key={type} value={type}>{type}</option>)}
                </select>
                <input aria-label="目标值" value={scope.target_value} onChange={(event) => updateScope(index, { target_value: event.target.value })} maxLength={2048} required placeholder={scope.target_type === "DOMAIN" ? "example.com" : "目标值或规范标识"} />
                <select aria-label="范围动作" value={scope.action} onChange={(event) => updateScope(index, { action: event.target.value as ScopeDraft["action"] })}>
                  <option value="INCLUDE">INCLUDE</option>
                  <option value="EXCLUDE">EXCLUDE</option>
                </select>
                <button type="button" className="authorization-remove-scope" onClick={() => setScopes((current) => current.filter((_, position) => position !== index))} disabled={scopes.length === 1} aria-label="删除范围">×</button>
              </div>
            ))}
          </div>

          <label className="authorization-confirm">
            <input type="checkbox" checked={confirmed} onChange={(event) => setConfirmed(event.target.checked)} />
            <span>我确认本人有权代表上述授权主体批准这些测试目标及范围；我提交的信息真实，并理解超出 INCLUDE 范围的测试不得执行。</span>
          </label>
          <div className="authorization-form-actions">
            <button type="button" className="secondary-button" onClick={() => setFormOpen(false)}>取消</button>
            <button type="submit" className="primary-button" disabled={saving || !confirmed || !name.trim() || !authorityName.trim() || scopes.length === 0 || !scopes.some((scope) => scope.action === "INCLUDE" && scope.target_value.trim())}>
              {saving ? "正在保存…" : "保存授权草稿"}
            </button>
          </div>
        </form>
      )}

      <div className="authorization-list-heading">
        <strong>授权记录</strong><span>{loading ? "正在同步…" : items.length + " 条"}</span>
      </div>
      {!loading && items.length === 0 ? (
        <div className="authorization-empty">尚无授权记录。创建并激活授权后，才能将测试活动设为 READY。</div>
      ) : items.map((item) => (
        <article className="authorization-card" key={item.id}>
          <div className="authorization-card-top">
            <div><strong>{item.name}</strong><span>{item.authority_name}</span></div>
            <span className={"authorization-status authorization-status-" + item.status.toLowerCase()}>{item.status}</span>
          </div>
          <div className="authorization-date-row">
            <span>有效期</span>
            <code>{new Date(item.valid_from).toLocaleDateString()} — {item.valid_until ? new Date(item.valid_until).toLocaleDateString() : "未设结束日期"}</code>
          </div>
          <div className="authorization-scopes">
            {item.scopes.map((scope) => (
              <span className={scope.action === "INCLUDE" ? "authorization-scope-include" : "authorization-scope-exclude"} key={scope.id}>
                {scope.action} · {scope.target_type} · {scope.normalized_value}
              </span>
            ))}
          </div>
          {item.status === "DRAFT" && (
            <button type="button" className="authorization-activate" onClick={() => void activate(item.id)} disabled={workingID !== ""}>
              {workingID === item.id ? "正在激活…" : "我再次确认并激活授权"}
            </button>
          )}
          {item.status === "ACTIVE" && (
            <button type="button" className={"authorization-select " + (selectedAuthorization === item.id ? "authorization-selected" : "")} onClick={() => setSelectedAuthorization(item.id)}>
              {selectedAuthorization === item.id ? "已选择用于 READY" : "选择此授权"}
            </button>
          )}
        </article>
      ))}

      <div className="authorization-list-heading">
        <strong>测试活动 READY 检查</strong>
        <span>{activeItems.length} 条有效授权</span>
      </div>
      {engagements.map((engagement) => (
        <div className="authorization-engagement-row" key={engagement.id}>
          <div><strong>{engagement.name}</strong><span>{engagement.status === "READY" ? "已就绪" : "尚未就绪"}</span></div>
          {engagement.status === "DRAFT" ? (
            <button type="button" className="authorization-ready-button" onClick={() => void markReady(engagement.id)} disabled={!selectedAuthorization || workingID !== ""}>
              {workingID === engagement.id ? "正在校验…" : "绑定授权并设为 READY"}
            </button>
          ) : (
            <span className="authorization-ready-state">{engagement.status}</span>
          )}
        </div>
      ))}
    </section>
  );
}
