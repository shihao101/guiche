import { useCallback, useEffect, useState } from "react";
import type { FormEvent } from "react";
import * as api from "./project-api";
import type { AssetRecord } from "./project-api";

const domains = [
  ["WEB", "Web"], ["API", "API"], ["CLOUD", "云"],
  ["MOBILE_APP", "移动 APP"], ["MINI_PROGRAM", "小程序"],
  ["LLM", "LLM 应用"], ["GENERAL", "通用"],
] as const;

const assetTypes = [
  ["DOMAIN", "域名"], ["SUBDOMAIN", "子域名"], ["IP", "IP 地址"],
  ["URL", "URL"], ["API_ENDPOINT", "API 接口"],
  ["CLOUD_RESOURCE", "云资源"], ["MOBILE_APP", "移动 APP"],
  ["MINI_PROGRAM", "小程序"], ["LLM_APP", "LLM 应用"],
  ["SOURCE_CODE", "源代码"], ["ENVIRONMENT", "运行环境"],
  ["HOST", "主机"], ["SERVICE", "服务"], ["REPOSITORY", "代码仓库"],
  ["IDENTITY", "身份主体"],
] as const;

const criticalities = [
  ["CRITICAL", "严重"], ["HIGH", "高"], ["MEDIUM", "中"], ["LOW", "低"], ["UNKNOWN", "未知"],
] as const;

export function AssetInventory(props: { projectID: string; engagementID?: string }) {
  const [items, setItems] = useState<AssetRecord[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [open, setOpen] = useState(false);
  const [assetType, setAssetType] = useState("DOMAIN");
  const [domain, setDomain] = useState("WEB");
  const [name, setName] = useState("");
  const [identifier, setIdentifier] = useState("");
  const [criticality, setCriticality] = useState("UNKNOWN");
  const [priority, setPriority] = useState(50);

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      setItems(await api.listAssets(props.projectID));
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "加载资产清单失败。");
    } finally {
      setLoading(false);
    }
  }, [props.projectID]);

  useEffect(() => { void load(); }, [load]);

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!name.trim() || !identifier.trim()) return;
    setSaving(true);
    setError(null);
    try {
      await api.createAsset(props.projectID, {
        engagement_id: props.engagementID || undefined,
        asset_type: assetType,
        domain,
        name: name.trim(),
        identifier: identifier.trim(),
        criticality,
        risk_priority: priority,
      });
      setName("");
      setIdentifier("");
      setOpen(false);
      await load();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "创建资产失败。");
    } finally {
      setSaving(false);
    }
  };

  return (
    <section className="asset-inventory-panel" aria-label="统一资产清单">
      <div className="asset-inventory-heading">
        <div><strong>统一资产清单</strong><span>Asset Inventory · 跨领域统一资产模型</span></div>
        <button className="secondary-button" type="button" onClick={() => setOpen((value) => !value)}>
          {open ? "收起" : "＋ 添加资产"}
        </button>
      </div>
      <div className="asset-inventory-summary">
        <strong>{items.length}</strong><span>已登记资产</span>
        <span>已授权：{items.filter((item) => item.authorization_status === "IN_SCOPE").length}</span>
        <span>待确认：{items.filter((item) => item.authorization_status === "UNKNOWN" || item.authorization_status === "PENDING_APPROVAL").length}</span>
      </div>
      {error && <div className="asset-inventory-error" role="alert">{error}</div>}
      {open && (
        <form className="asset-create-form" onSubmit={(event) => void submit(event)}>
          <div className="asset-form-grid">
            <label><span>资产名称</span><input value={name} onChange={(event) => setName(event.target.value)} maxLength={240} required placeholder="例如：生产 Web 主站" /></label>
            <label><span>资产标识</span><input value={identifier} onChange={(event) => setIdentifier(event.target.value)} maxLength={2048} required placeholder="域名、IP、URL 或资源标识" /></label>
            <label><span>测试领域</span><select value={domain} onChange={(event) => setDomain(event.target.value)}>{domains.map(([value,label]) => <option key={value} value={value}>{label}</option>)}</select></label>
            <label><span>资产类型</span><select value={assetType} onChange={(event) => setAssetType(event.target.value)}>{assetTypes.map(([value,label]) => <option key={value} value={value}>{label}</option>)}</select></label>
            <label><span>业务重要性</span><select value={criticality} onChange={(event) => setCriticality(event.target.value)}>{criticalities.map(([value,label]) => <option key={value} value={value}>{label}</option>)}</select></label>
            <label><span>风险优先级（0–100）</span><input type="number" min={0} max={100} value={priority} onChange={(event) => setPriority(Number(event.target.value))} /></label>
          </div>
          <p>资产登记不会自动授权，也不会自动启动测试。主动测试必须由独立授权范围和 Policy Engine 再次验证。</p>
          <div className="asset-form-actions">
            <button className="secondary-button" type="button" onClick={() => setOpen(false)}>取消</button>
            <button className="primary-button" type="submit" disabled={saving || !name.trim() || !identifier.trim()}>{saving ? "正在保存…" : "登记资产"}</button>
          </div>
        </form>
      )}
      {loading ? (
        <div className="asset-inventory-empty">正在加载项目资产…</div>
      ) : items.length === 0 ? (
        <div className="asset-inventory-empty">当前项目尚无资产。可以先登记授权目标或导入资产证据；资产发现与授权状态始终分离。</div>
      ) : (
        <div className="asset-inventory-list">
          {items.map((item) => (
            <article className="asset-inventory-row" key={item.id}>
              <div className="asset-inventory-main">
                <strong>{item.name}</strong>
                <span>{item.domain} · {item.asset_type} · {item.source_type}</span>
                <code>{item.identifier}</code>
              </div>
              <div className="asset-inventory-meta">
                <span className={"asset-auth-state " + (item.authorization_status === "IN_SCOPE" ? "asset-auth-in-scope" : "")}>
                  {item.authorization_status === "IN_SCOPE" ? "已授权" : item.authorization_status === "OUT_OF_SCOPE" ? "范围外" : "未授权"}
                </span>
                <span>{item.criticality} · P{item.risk_priority}</span>
              </div>
            </article>
          ))}
        </div>
      )}
    </section>
  );
}
