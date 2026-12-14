import { useCallback, useEffect, useState } from "react";
import type { FormEvent } from "react";
import * as api from "./model-admin-api";
import type { DiscoveredModel, ModelProvider, ProviderTestResult, RegisteredModel } from "./model-admin-api";
import "./model-admin.css";

const protocolLabels: Record<ModelProvider["protocol"], string> = {
  OPENAI_COMPATIBLE: "OpenAI 兼容接口",
  ANTHROPIC: "Anthropic 原生接口",
  GEMINI: "Google Gemini 原生接口",
  OLLAMA: "Ollama 本地接口",
};

const defaultURLs: Record<ModelProvider["protocol"], string> = {
  OPENAI_COMPATIBLE: "https://api.openai.com/v1",
  ANTHROPIC: "https://api.anthropic.com",
  GEMINI: "https://generativelanguage.googleapis.com",
  OLLAMA: "http://127.0.0.1:11434",
};

export function ModelProviderSettings() {
  const [providers, setProviders] = useState<ModelProvider[]>([]);
  const [models, setModels] = useState<RegisteredModel[]>([]);
  const [protocol, setProtocol] = useState<ModelProvider["protocol"]>("OPENAI_COMPATIBLE");
  const [name, setName] = useState("");
  const [baseURL, setBaseURL] = useState(defaultURLs.OPENAI_COMPATIBLE);
  const [apiKey, setAPIKey] = useState("");
  const [discovered, setDiscovered] = useState<Record<string, DiscoveredModel[]>>({});
  const [testingID, setTestingID] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const refresh = useCallback(async () => {
    const [providerItems, modelItems] = await Promise.all([api.listProviders(), api.listModels()]);
    setProviders(providerItems);
    setModels(modelItems);
  }, []);

  useEffect(() => {
    let active = true;
    Promise.all([api.listProviders(), api.listModels()]).then(([providerItems, modelItems]) => {
      if (!active) return;
      setProviders(providerItems);
      setModels(modelItems);
    }).catch((reason: unknown) => {
      if (active) setError(reason instanceof Error ? reason.message : "无法加载模型配置。");
    });
    return () => { active = false; };
  }, []);

  const submitProvider = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!name.trim() || !baseURL.trim() || saving) return;
    setSaving(true);
    setError(null);
    setNotice(null);
    try {
      const created = await api.createProvider({
        name: name.trim(), protocol, base_url: baseURL.trim(), api_key: apiKey,
      });
      setProviders((items) => [...items, created]);
      setName("");
      setAPIKey("");
      setNotice("Provider 已保存。API Key 仅以密文保存，页面不会再次读取明文。");
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "保存 Provider 失败。");
    } finally {
      setSaving(false);
    }
  };

  const test = async (providerID: string) => {
    setTestingID(providerID);
    setError(null);
    setNotice(null);
    try {
      const result: ProviderTestResult = await api.testProvider(providerID);
      setDiscovered((current) => ({ ...current, [providerID]: result.models }));
      setNotice("连接测试成功 · " + result.model_count + " 个模型 · " + (result.latency / 1_000_000).toFixed(0) + " ms");
      await refresh();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "Provider 连接测试失败。");
      try { await refresh(); } catch { /* preserve the original provider test error */ }
    } finally {
      setTestingID("");
    }
  };

  const register = async (provider: ModelProvider, model: DiscoveredModel) => {
    setError(null);
    try {
      await api.createModel({
        provider_id: provider.id,
        name: model.id,
        display_name: model.display_name || model.id,
        capabilities: model.capabilities,
        context_window: model.context_window || 0,
        max_output_tokens: model.max_output_tokens || 0,
        routing_priority: 50,
        enabled: true,
        capability_source: "PROVIDER_METADATA",
      });
      await refresh();
      setNotice("模型已注册，能力来源标记为 Provider Metadata。");
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "注册模型失败。");
    }
  };

  const registered = (providerID: string, modelID: string) =>
    models.some((item) => item.provider_id === providerID && item.name === modelID);

  return (
    <section className="model-admin-page">
      <div className="model-admin-intro">
        <span className="model-admin-eyebrow">MODEL GATEWAY · PROVIDER REGISTRY</span>
        <h2>模型 Provider 管理</h2>
        <p>统一配置模型服务、验证连接并登记模型能力。API Key 通过 AES-256-GCM 加密保存，列表接口不会返回密钥。</p>
      </div>

      {error && <div className="model-admin-message model-admin-error" role="alert">{error}</div>}
      {notice && <div className="model-admin-message model-admin-notice" role="status">{notice}</div>}

      <form className="model-provider-form" onSubmit={(event) => void submitProvider(event)}>
        <div className="model-provider-form-heading">
          <div><span>NEW PROVIDER</span><h3>添加模型服务</h3></div>
          <span className="model-admin-permission">需要平台模型管理权限</span>
        </div>
        <div className="model-form-grid">
          <label>Provider 名称
            <input value={name} onChange={(event) => setName(event.target.value)} maxLength={120} placeholder="例如：OpenAI Primary" required />
          </label>
          <label>接口协议
            <select value={protocol} onChange={(event) => { const next = event.target.value as ModelProvider["protocol"]; setProtocol(next); setBaseURL(defaultURLs[next]); setAPIKey(""); }}>
              {Object.entries(protocolLabels).map(([key, label]) => <option key={key} value={key}>{label}</option>)}
            </select>
          </label>
          <label className="model-form-wide">Base URL
            <input value={baseURL} onChange={(event) => setBaseURL(event.target.value)} maxLength={2048} placeholder="https://..." required />
            <small>外部 Provider 必须使用 HTTPS。HTTP 仅允许 Ollama 回环地址；不允许通过 URL 嵌入密钥或查询参数。</small>
          </label>
          <label className="model-form-wide">API Key {protocol === "OLLAMA" && <span className="model-optional">(Ollama 可留空)</span>}
            <input type="password" autoComplete="new-password" value={apiKey} onChange={(event) => setAPIKey(event.target.value)} maxLength={4096} placeholder="输入 Provider API Key，不会明文回显" />
          </label>
        </div>
        <div className="model-form-footer">
          <span>密钥由宿主机独立 AES-256-GCM 主密钥加密。</span>
          <button className="primary-button" type="submit" disabled={saving || !name.trim() || !baseURL.trim() || (protocol !== "OLLAMA" && !apiKey.trim())}>
            {saving ? "正在保存…" : "保存 Provider"}
          </button>
        </div>
      </form>

      <div className="model-admin-section-heading"><h3>已配置 Provider</h3><span>{providers.length} 个</span></div>
      {providers.length === 0 ? (
        <div className="model-admin-empty">尚未配置模型服务。先添加 Provider，再执行真实连接测试。</div>
      ) : providers.map((provider) => (
        <article className="model-provider-card" key={provider.id}>
          <div className="model-provider-top">
            <div className="model-provider-identity">
              <strong>{provider.name}</strong>
              <span>{protocolLabels[provider.protocol]}</span>
              <code>{provider.base_url}</code>
            </div>
            <div className="model-provider-status">
              <span className={provider.status === "ACTIVE" ? "model-status-active" : "model-status-offline"}>{provider.status}</span>
              <small>{provider.credential_present ? "凭据已加密配置" : "无 API Key"}</small>
            </div>
          </div>
          <div className="model-provider-actions">
            <button className="secondary-button" type="button" onClick={() => void test(provider.id)} disabled={testingID !== ""}>
              {testingID === provider.id ? "正在连接…" : "测试连接 / 发现模型"}
            </button>
            <span>最近测试：{provider.last_tested_at ? new Date(provider.last_tested_at).toLocaleString() : "尚未测试"}</span>
          </div>
          {discovered[provider.id]?.length ? (
            <div className="discovered-models">
              <strong>发现的模型</strong>
              {discovered[provider.id].map((model) => (
                <div className="discovered-model-row" key={model.id}>
                  <div><span>{model.display_name || model.id}</span><code>{model.id}</code></div>
                  <div className="discovered-capabilities">
                    {Object.entries(model.capabilities).filter(([, enabled]) => enabled).map(([capability]) => <small key={capability}>{capability}</small>)}
                  </div>
                  {registered(provider.id, model.id) ? <span className="model-registered">已注册</span> : (
                    <button type="button" className="model-register-button" onClick={() => void register(provider, model)}>注册模型</button>
                  )}
                </div>
              ))}
            </div>
          ) : null}
        </article>
      ))}

      <div className="model-admin-section-heading"><h3>模型注册表</h3><span>{models.length} 个模型</span></div>
      {models.length === 0 ? (
        <div className="model-admin-empty">尚无已注册模型。通过 Provider 连接测试发现模型后，可以逐个登记。</div>
      ) : (
        <div className="model-registry-list">
          {models.map((model) => (
            <div className="model-registry-row" key={model.id}>
              <div><strong>{model.display_name}</strong><small>{providers.find((provider) => provider.id === model.provider_id)?.name ?? model.provider_id}</small></div>
              <div className="model-registry-meta">
                <span>{model.capability_source}</span>
                <span>{model.enabled ? "已启用" : "已禁用"}</span>
                <span>优先级 {model.routing_priority}</span>
              </div>
            </div>
          ))}
        </div>
      )}
    </section>
  );
}
