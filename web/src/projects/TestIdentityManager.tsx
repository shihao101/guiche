import { useCallback, useEffect, useState } from "react";
import type { FormEvent } from "react";
import * as api from "./project-api";
import type { TestIdentityRecord } from "./project-api";

const identityTypes = [
  ["USERNAME_PASSWORD", "用户名 / 密码"],
  ["TOKEN", "访问令牌"],
  ["CERTIFICATE", "客户端证书 / 密钥"],
  ["TEST_ACCOUNT", "测试账号凭据"],
  ["OTHER", "其它凭据"],
] as const;

export function TestIdentityManager(props: { projectID: string; engagementID?: string }) {
  const [items, setItems] = useState<TestIdentityRecord[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [identityType, setIdentityType] = useState<TestIdentityRecord["identity_type"]>("USERNAME_PASSWORD");
  const [username, setUsername] = useState("");
  const [secret, setSecret] = useState("");
  const [roles, setRoles] = useState("");
  const [scheme, setScheme] = useState<"" | "BASIC" | "BEARER">("BASIC");
  const [origin, setOrigin] = useState("");
  const [notes, setNotes] = useState("");
  const [engagementScoped, setEngagementScoped] = useState(Boolean(props.engagementID));

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      setItems(await api.listTestIdentities(props.projectID, props.engagementID));
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "加载测试身份失败。");
    } finally {
      setLoading(false);
    }
  }, [props.projectID, props.engagementID]);

  useEffect(() => { void load(); }, [load]);

  useEffect(() => {
    setEngagementScoped(Boolean(props.engagementID));
  }, [props.engagementID]);

  const reset = () => {
    setName("");
    setIdentityType("USERNAME_PASSWORD");
    setUsername("");
    setSecret("");
    setRoles("");
    setScheme("BASIC");
    setOrigin("");
    setNotes("");
  };

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!name.trim() || !secret || (engagementScoped && !props.engagementID)) return;
    setSaving(true);
    setError(null);
    try {
      await api.createTestIdentity(props.projectID, {
        engagement_id: engagementScoped ? props.engagementID : undefined,
        name: name.trim(),
        identity_type: identityType,
        username: username.trim() || undefined,
        secret,
        roles: roles.split(/[，,\n]/).map((value) => value.trim()).filter(Boolean),
        http_auth_scheme: scheme || undefined,
        target_origin: scheme ? origin.trim() : undefined,
        notes: notes.trim(),
      });
      reset();
      setOpen(false);
      await load();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "保存测试身份失败。");
    } finally {
      setSaving(false);
      setSecret("");
    }
  };

  const disable = async (identityID: string) => {
    setError(null);
    try {
      await api.disableTestIdentity(props.projectID, identityID);
      await load();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "停用测试身份失败。");
    }
  };

  return (
    <section className="test-identity-panel" aria-label="测试身份管理">
      <div className="test-identity-heading">
        <div><strong>测试身份与凭据</strong><span>Test Identity Vault · 项目级加密存储</span></div>
        <button className="secondary-button" type="button" onClick={() => setOpen((value) => !value)}>
          {open ? "收起" : "＋ 添加测试身份"}
        </button>
      </div>
      <p className="test-identity-note">
        Agent 只接收身份 ID，不会读取或回显明文密码、令牌和证书内容。HTTP Basic / Bearer 凭据必须绑定 HTTPS Origin；
        工具运行时按当前项目、测试活动和目标 Origin 解析凭据，不会跨站跟随重定向。
      </p>
      {error && <div className="project-api-error" role="alert">{error}</div>}
      {open && (
        <form className="test-identity-form" onSubmit={(event) => void submit(event)}>
          <div className="asset-form-grid">
            <label><span>身份名称</span><input value={name} onChange={(event) => setName(event.target.value)} maxLength={160} required placeholder="例如：只读测试账号" /></label>
            <label><span>身份类型</span><select value={identityType} onChange={(event) => (() => {
                const nextType = event.target.value as TestIdentityRecord["identity_type"];
                setIdentityType(nextType);
                setScheme(nextType === "TOKEN" ? "BEARER" : nextType === "USERNAME_PASSWORD" ? "BASIC" : "");
              })()}>{identityTypes.map(([value, label]) => <option key={value} value={value}>{label}</option>)}</select></label>
            <label><span>用户名（Basic 必填）</span><input value={username} onChange={(event) => setUsername(event.target.value)} maxLength={240} autoComplete="off" required={scheme === "BASIC"} /></label>
            <label><span>密码 / Token / 凭据内容</span><input type="password" value={secret} onChange={(event) => setSecret(event.target.value)} autoComplete="new-password" required /></label>
            <label><span>HTTP 认证方式</span><select value={scheme} onChange={(event) => setScheme(event.target.value as "" | "BASIC" | "BEARER")}><option value="">仅保存，不用于通用 HTTP 认证</option><option value="BASIC">HTTP Basic</option><option value="BEARER">Bearer Token</option></select></label>
            <label><span>绑定 HTTPS Origin</span><input value={origin} onChange={(event) => setOrigin(event.target.value)} disabled={!scheme} placeholder="https://api.example.com" required={Boolean(scheme)} /></label>
            <label><span>角色 / 权限标签（逗号分隔）</span><input value={roles} onChange={(event) => setRoles(event.target.value)} placeholder="readonly, auditor" /></label>
            <label><span>备注</span><input value={notes} onChange={(event) => setNotes(event.target.value)} maxLength={4000} /></label>
          </div>
          <label className="test-identity-scope">
            <input type="checkbox" checked={engagementScoped} disabled={!props.engagementID} onChange={(event) => setEngagementScoped(event.target.checked)} />
            <span>仅绑定当前测试活动 {props.engagementID ? "" : "（请先选择测试活动）"}</span>
          </label>
          <div className="project-modal-actions">
            <button className="secondary-button" type="button" onClick={() => { reset(); setOpen(false); }}>取消</button>
            <button className="primary-button" type="submit" disabled={saving || !name.trim() || !secret || (engagementScoped && !props.engagementID) || Boolean(scheme && !origin.trim())}>{saving ? "正在加密保存…" : "加密保存身份"}</button>
          </div>
        </form>
      )}
      {loading ? (
        <div className="asset-inventory-empty">正在加载测试身份…</div>
      ) : items.length === 0 ? (
        <div className="asset-inventory-empty">当前项目尚无测试身份。添加后，AI 可在授权范围内选择身份 ID 进行允许的认证态观察。</div>
      ) : (
        <div className="test-identity-list">
          {items.map((item) => (
            <article className="test-identity-row" key={item.id}>
              <div className="test-identity-main">
                <strong>{item.name}</strong>
                <span>{item.identity_type} · {item.http_auth_scheme || "仅保存"} · {item.engagement_id ? "测试活动专用" : "项目通用"}</span>
                <code>{item.id}</code>
                {item.target_origin && <small>{item.target_origin}</small>}
                {item.roles.length > 0 && <small>角色：{item.roles.join(" · ")}</small>}
              </div>
              <div className="test-identity-meta">
                <span className={item.status === "ACTIVE" ? "test-identity-active" : ""}>{item.status === "ACTIVE" ? "已启用" : "已停用"}</span>
                <span>{item.secret_configured ? "凭据已加密保存" : "未配置凭据"}</span>
                {item.status === "ACTIVE" && <button className="secondary-button" type="button" onClick={() => void disable(item.id)}>停用</button>}
              </div>
            </article>
          ))}
        </div>
      )}
    </section>
  );
}
