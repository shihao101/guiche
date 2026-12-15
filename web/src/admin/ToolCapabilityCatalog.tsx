import { useCallback, useEffect, useMemo, useState } from "react";

interface Capability {
  capability_key:string;
  name:string;
  description:string;
  version:string;
  effect_class:string;
  risk_class:string;
  enabled:boolean;
  tool_key?:string;
  tool_name?:string;
  tool_category?:string;
  tool_version?:string;
  handler_available:boolean;
}

export function ToolCapabilityCatalog() {
  const [items,setItems]=useState<Capability[]>([]);
  const [filter,setFilter]=useState("");
  const [loading,setLoading]=useState(true);
  const [error,setError]=useState<string|null>(null);
  const load=useCallback(async()=>{
    setLoading(true);setError(null);
    try {
      const response=await fetch("/api/v1/admin/capabilities",{credentials:"same-origin",cache:"no-store",headers:{Accept:"application/json"}});
      const payload=await response.json().catch(()=>null) as {data?:{items?:Capability[]};error?:{message?:string}}|null;
      if(!response.ok) throw new Error(payload?.error?.message??"无法读取 Capability Registry。");
      setItems(payload?.data?.items??[]);
    } catch(reason) {
      setError(reason instanceof Error?reason.message:"读取工具与能力目录失败。");
    } finally {setLoading(false);}
  },[]);
  useEffect(()=>{void load();},[load]);
  const visible=useMemo(()=>{
    const query=filter.trim().toLowerCase();
    if(!query)return items;
    return items.filter(item=>[item.capability_key,item.name,item.description,item.tool_key??"",item.tool_name??"",item.effect_class,item.risk_class].join(" ").toLowerCase().includes(query));
  },[items,filter]);
  const enabled=items.filter(item=>item.enabled).length;
  const executable=items.filter(item=>item.enabled&&item.handler_available).length;
  return (
    <section className="content-section capability-catalog">
      <div className="section-heading">
        <div><div className="section-kicker">TOOL & CAPABILITY REGISTRY</div><h2>工具与能力目录</h2><p>展示 PostgreSQL 中注册的 Capability、Tool Version、风险等级与当前 API 实例可用的执行 Handler。</p></div>
        <button className="secondary-button" type="button" onClick={()=>void load()} disabled={loading}>{loading?"读取中…":"刷新目录"}</button>
      </div>
      <div className="worker-fleet-summary">
        <div><span>能力总数</span><strong>{items.length}</strong></div>
        <div><span>已启用</span><strong>{enabled}</strong></div>
        <div><span>当前实例可执行</span><strong>{executable}</strong></div>
      </div>
      <label className="capability-search-label" htmlFor="capability-catalog-search">搜索 Capability / Tool</label>
      <input id="capability-catalog-search" className="capability-search" value={filter} onChange={event=>setFilter(event.target.value)} placeholder="按名称、能力键、工具、风险或效果类别搜索…" />
      {error&&<div className="login-error" role="alert">{error}</div>}
      {loading&&items.length===0?<div className="timeline-panel"><div className="empty-state"><strong>正在读取 Capability Registry</strong><p>正在从 PostgreSQL 加载 Capability 与 Tool Version 映射。</p></div></div>:
      visible.length===0?<div className="timeline-panel"><div className="empty-state"><strong>{items.length===0?"尚无已注册能力":"没有匹配的能力"}</strong><p>{items.length===0?"内置 Capability 将由数据库 Migration 注册；此处不会展示模拟工具。":"调整搜索词后查看其他 Capability。"}</p></div></div>:
      <div className="capability-card-list">
        {visible.map(item=>(
          <article className="capability-card" key={item.capability_key}>
            <div className="capability-card-heading">
              <div><strong>{item.name}</strong><code>{item.capability_key}</code></div>
              <span className={"worker-state "+(item.enabled?"worker-state-healthy":"worker-state-failed")}>{item.enabled?"已启用":"已禁用"}</span>
            </div>
            <p>{item.description||"暂无描述"}</p>
            <div className="capability-meta">
              <span>版本 <strong>{item.version}</strong></span>
              <span>效果 <strong>{item.effect_class}</strong></span>
              <span>风险 <strong>{item.risk_class}</strong></span>
            </div>
            <div className="capability-tool-binding">
              <span>Tool 实现</span>
              <strong>{item.tool_name||"未绑定可用 Tool Version"}</strong>
              <small>{item.tool_key?item.tool_key+" · "+(item.tool_version??"版本未知"):"当前无活动映射"}</small>
              <span className={"handler-state "+(item.handler_available?"handler-state-ready":"handler-state-unavailable")}>{item.handler_available?"当前 API Handler 已注册":"当前 API 实例无执行 Handler"}</span>
            </div>
          </article>
        ))}
      </div>}
    </section>
  );
}
