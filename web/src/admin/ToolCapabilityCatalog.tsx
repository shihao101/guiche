import { useCallback, useEffect, useMemo, useState } from "react";

interface Capability {
  capability_key:string;name:string;description:string;version:string;effect_class:string;risk_class:string;
  enabled:boolean;tool_key?:string;tool_name?:string;tool_category?:string;tool_version?:string;handler_available:boolean;input_schema:unknown;output_schema:unknown;execution_mode:string;agent_guidance:string;
}
interface Tool {
  id:string;tool_key:string;name:string;description:string;category:string;enabled:boolean;version_id?:string;
  version?:string;image_reference?:string;image_digest?:string;version_status?:string;effect_class?:string;risk_class?:string;
}
interface ToolVersion {
  id:string;version:string;status:string;image_reference:string;image_digest:string;effect_class:string;risk_class:string;
  max_duration_seconds:number;max_output_bytes:number;created_at:string;
}
interface Deployment {
  id:string;tool_id:string;tool_key:string;tool_name:string;tool_version_id:string;version:string;status:string;
  image_digest:string;last_healthcheck_at?:string;last_error:string;updated_at:string;
}
interface DeploymentEvent {
  id:string;event_type:string;status:string;details:unknown;actor_user_id?:string;created_at:string;
}
function csrfToken():string {
  const match=document.cookie.split("; ").find(value=>value.startsWith("gq_csrf="));
  return match?decodeURIComponent(match.slice("gq_csrf=".length)):"";
}
async function adminRequest(path:string,init:RequestInit={}):Promise<Response>{
  const headers=new Headers(init.headers);headers.set("Accept","application/json");
  if(init.body!==undefined){headers.set("Content-Type","application/json");headers.set("X-CSRF-Token",csrfToken());}
  return fetch(path,{...init,headers,credentials:"same-origin",cache:"no-store"});
}
function executionModeHint(item:Capability):string {
  switch(item.capability_key){
    case "web.safe_endpoint_probe":
      return "AI 可按当前假设选择 GET、HEAD 或 OPTIONS；可选 Origin 与 OPTIONS CORS 预检。仅访问 Task 授权范围内的精确 WEB_ENDPOINT / URL，不带凭据、不跟随跳转、不执行预检之外的状态变更请求。";
    case "api.safe_endpoint_probe":
      return "AI 可选择 GET、HEAD 或 OPTIONS；仅访问 Task 授权范围内的精确 API_ENDPOINT，不带凭据、不提交请求体、不跟随跳转。";
    case "cloud.public_resource_probe":
      return "AI 可选择 HEAD 或受限 GET；仅观察一个精确 CLOUD_RESOURCE_ENDPOINT，不带云凭据、不列举资源、不跟随跳转、不修改云资源。";
    default:
      return "在授权 Scope、Policy 与任务预算约束内执行受控主动只读操作；由 AI 根据证据决定是否调用及下一步。";
  }
}
export function ToolCapabilityCatalog() {
  const [items,setItems]=useState<Capability[]>([]);
  const [tools,setTools]=useState<Tool[]>([]);
  const [deployments,setDeployments]=useState<Deployment[]>([]);
  const [deploymentEvents,setDeploymentEvents]=useState<Record<string,DeploymentEvent[]>>({});
  const [deploymentBusy,setDeploymentBusy]=useState<Record<string,boolean>>({});
  const [filter,setFilter]=useState("");
  const [loading,setLoading]=useState(true);
  const [error,setError]=useState<string|null>(null);
  const [notice,setNotice]=useState<string|null>(null);
  const [versionHistory,setVersionHistory]=useState<Record<string,ToolVersion[]>>({});
  const [historyLoading,setHistoryLoading]=useState<Record<string,boolean>>({});
  const load=useCallback(async()=>{
    setLoading(true);setError(null);
    try {
      const [capResponse,toolResponse,deploymentResponse]=await Promise.all([adminRequest("/api/v1/admin/capabilities"),adminRequest("/api/v1/admin/tools"),adminRequest("/api/v1/admin/tool-deployments")]);
      const capPayload=await capResponse.json() as {data?:{items?:Capability[]};error?:{message?:string}};
      const toolPayload=await toolResponse.json() as {data?:{items?:Tool[]};error?:{message?:string}};
      const deploymentPayload=await deploymentResponse.json() as {data?:{items?:Deployment[]};error?:{message?:string}};
      if(!capResponse.ok)throw new Error(capPayload.error?.message??"无法读取 Capability Registry。");
      if(!toolResponse.ok)throw new Error(toolPayload.error?.message??"无法读取 Tool Registry。");
      if(!deploymentResponse.ok)throw new Error(deploymentPayload.error?.message??"无法读取 Tool 部署状态。");
      setItems(capPayload.data?.items??[]);setTools(toolPayload.data?.items??[]);setDeployments(deploymentPayload.data?.items??[]);
    } catch(reason) {setError(reason instanceof Error?reason.message:"读取工具与能力目录失败。");}
    finally {setLoading(false);}
  },[]);
  useEffect(()=>{void load();},[load]);
  const visible=useMemo(()=>{
    const query=filter.trim().toLowerCase();if(!query)return items;
    return items.filter(item=>[item.capability_key,item.name,item.description,item.tool_key??"",item.tool_name??"",item.effect_class,item.risk_class,item.execution_mode,item.agent_guidance].join(" ").toLowerCase().includes(query));
  },[items,filter]);
  const visibleTools=useMemo(()=>{
    const query=filter.trim().toLowerCase();if(!query)return tools;
    return tools.filter(item=>[item.tool_key,item.name,item.description,item.category,item.version??"",item.image_reference??""].join(" ").toLowerCase().includes(query));
  },[tools,filter]);
  const enabled=items.filter(item=>item.enabled).length;
  const executable=items.filter(item=>item.enabled&&item.handler_available).length;
  const deploymentFor=(tool:Tool)=>deployments.find(item=>item.tool_version_id===tool.version_id);
  const installTool=async(tool:Tool)=>{
    if(!tool.version_id||deploymentBusy[tool.version_id])return;
    const currentDeployment=deploymentFor(tool);
    const previousVersionInstalled=deployments.some(item=>item.tool_id===tool.id&&item.status==="INSTALLED"&&item.tool_version_id!==tool.version_id);
    const endpoint=currentDeployment?.status==="INSTALLED"?"health":previousVersionInstalled?"upgrade":"install";
    setError(null);setNotice(null);setDeploymentBusy(current=>({...current,[tool.version_id!]:true}));
    try{
      const response=await adminRequest("/api/v1/admin/tools/"+encodeURIComponent(tool.id)+"/versions/"+encodeURIComponent(tool.version_id)+"/"+endpoint,{method:"POST",body:JSON.stringify({})});
      const payload=await response.json().catch(()=>null) as {data?:Deployment;error?:{message?:string}}|null;
      if(!response.ok)throw new Error(payload?.error?.message??"Tool 部署或健康检查失败；请查看部署状态");
      setNotice("Executor 已完成镜像校验和健康检查，部署状态已持久化。");
      await load();
    }catch(reason){const message=reason instanceof Error?reason.message:"Tool 部署失败";await load();setError(message);}
    finally{setDeploymentBusy(current=>({...current,[tool.version_id!]:false}));}
  };
  const uninstallTool=async(tool:Tool,versionID=tool.version_id)=>{
    if(!versionID||deploymentBusy[versionID])return;
    setError(null);setNotice(null);setDeploymentBusy(current=>({...current,[versionID]:true}));
    try{
      const response=await adminRequest("/api/v1/admin/tools/"+encodeURIComponent(tool.id)+"/versions/"+encodeURIComponent(versionID)+"/uninstall",{method:"POST",body:JSON.stringify({})});
      const payload=await response.json().catch(()=>null) as {error?:{message?:string}}|null;
      if(!response.ok)throw new Error(payload?.error?.message??"Tool 卸载失败");
      setNotice("Tool 镜像已从 Executor 卸载。");
      await load();
    }catch(reason){const message=reason instanceof Error?reason.message:"Tool 卸载失败";await load();setError(message);}
    finally{setDeploymentBusy(current=>({...current,[versionID]:false}));}
  };
  const loadDeploymentEvents=async(deployment:Deployment)=>{
    if(deploymentEvents[deployment.id]){setDeploymentEvents(current=>{const next={...current};delete next[deployment.id];return next;});return;}
    try{
      const response=await adminRequest("/api/v1/admin/tool-deployments/"+encodeURIComponent(deployment.id)+"/events");
      const payload=await response.json() as {data?:{items?:DeploymentEvent[]};error?:{message?:string}};
      if(!response.ok)throw new Error(payload.error?.message??"读取部署操作历史失败");
      setDeploymentEvents(current=>({...current,[deployment.id]:payload.data?.items??[]}));
    }catch(reason){setError(reason instanceof Error?reason.message:"读取部署操作历史失败");}
  };
  const setToolEnabled=async(tool:Tool)=>{
    setError(null);setNotice(null);
    try{
      const response=await adminRequest("/api/v1/admin/tools/"+encodeURIComponent(tool.id),{method:"PATCH",body:JSON.stringify({enabled:!tool.enabled})});
      const payload=await response.json().catch(()=>null) as {error?:{message?:string}}|null;
      if(!response.ok)throw new Error(payload?.error?.message??"更新 Tool 状态失败");
      setNotice(tool.enabled?"Tool 已禁用，后续执行将无法解析到该 Tool。":"Tool 已启用；仍须通过 Capability、Scope、预算与 Policy 校验。");
      await load();
    }catch(reason){setError(reason instanceof Error?reason.message:"更新 Tool 状态失败");}
  };
  const loadVersionHistory=async(tool:Tool)=>{
    if(versionHistory[tool.id]){setVersionHistory(current=>{const next={...current};delete next[tool.id];return next;});return;}
    setHistoryLoading(current=>({...current,[tool.id]:true}));
    try{
      const response=await adminRequest("/api/v1/admin/tools/"+encodeURIComponent(tool.id)+"/versions");
      const payload=await response.json() as {data?:{items?:ToolVersion[]};error?:{message?:string}};
      if(!response.ok)throw new Error(payload.error?.message??"读取 Tool 版本历史失败");
      setVersionHistory(current=>({...current,[tool.id]:payload.data?.items??[]}));
    }catch(reason){setError(reason instanceof Error?reason.message:"读取 Tool 版本历史失败");}
    finally{setHistoryLoading(current=>({...current,[tool.id]:false}));}
  };
  const setVersionStatus=async(tool:Tool,versionID:string,status:string)=>{
    if(!versionID)return;
    setError(null);setNotice(null);
    try{
      const response=await adminRequest("/api/v1/admin/tool-versions/"+encodeURIComponent(versionID),{method:"PATCH",body:JSON.stringify({status})});
      const payload=await response.json().catch(()=>null) as {error?:{message?:string}}|null;
      if(!response.ok)throw new Error(payload?.error?.message??"更新 Tool Version 状态失败");
      setNotice("Tool Version 状态已更新。启用新版本会在事务中退役同一 Tool 的旧活动版本。");
      setVersionHistory(current=>{const next={...current};delete next[tool.id];return next;});
      await load();
    }catch(reason){setError(reason instanceof Error?reason.message:"更新 Tool Version 状态失败");}
  };
  return (
    <section className="content-section capability-catalog">
      <div className="section-heading">
        <div><div className="section-kicker">TOOL & CAPABILITY REGISTRY</div><h2>工具与能力管理</h2><p>管理持久化 Tool 开关与版本状态，并检查 Capability 映射和当前 API 实例 Handler。镜像安装/拉取仍由 Executor 部署流程负责，本页不会伪装成已安装。</p></div>
        <button className="secondary-button" type="button" onClick={()=>void load()} disabled={loading}>{loading?"读取中…":"刷新目录"}</button>
      </div>
      <div className="worker-fleet-summary"><div><span>能力总数</span><strong>{items.length}</strong></div><div><span>已启用能力</span><strong>{enabled}</strong></div><div><span>当前实例可执行</span><strong>{executable}</strong></div><div><span>Tool 总数</span><strong>{tools.length}</strong></div></div>
      <label className="capability-search-label" htmlFor="capability-catalog-search">搜索 Capability / Tool</label>
      <input id="capability-catalog-search" className="capability-search" value={filter} onChange={event=>setFilter(event.target.value)} placeholder="按名称、能力键、工具、风险或效果类别搜索…" />
      {error&&<div className="login-error" role="alert">{error}</div>}{notice&&<div className="model-admin-message model-admin-notice" role="status">{notice}</div>}
      <div className="model-admin-section-heading"><h3>Tool Registry</h3><span>{visibleTools.length} 项</span></div>
      {loading&&tools.length===0?<div className="timeline-panel"><div className="empty-state"><strong>正在读取 Tool Registry</strong></div></div>:visibleTools.length===0?<div className="timeline-panel"><div className="empty-state"><strong>没有匹配的 Tool</strong></div></div>:
      <div className="capability-card-list">{visibleTools.map(tool=><article className="capability-card" key={tool.id}>
        <div className="capability-card-heading"><div><strong>{tool.name}</strong><code>{tool.tool_key}</code></div><span className={"worker-state "+(tool.enabled?"worker-state-healthy":"worker-state-failed")}>{tool.enabled?"已启用":"已禁用"}</span></div>
        <p>{tool.description||"暂无描述"}</p><div className="capability-meta"><span>类别 <strong>{tool.category}</strong></span><span>版本 <strong>{tool.version??"未登记"}</strong></span><span>版本状态 <strong>{tool.version_status??"无版本"}</strong></span><span>风险 <strong>{tool.risk_class??"—"}</strong></span></div>
        <div className="capability-tool-binding"><span>Executor 部署状态</span><strong>{deploymentFor(tool)?.status??"NOT_INSTALLED"}</strong>{tool.tool_key==="builtin.kali.nmap_tcp_fingerprint"&&<small>共享 Kali Executor 运行时；禁止单独卸载，避免影响其他 Tool。</small>}{deploymentFor(tool)?.last_healthcheck_at&&<small>最近健康检查：{new Date(deploymentFor(tool)!.last_healthcheck_at!).toLocaleString()}</small>}{deploymentFor(tool)?.last_error&&<small role="alert">{deploymentFor(tool)!.last_error}</small>}</div>
        <div className="capability-tool-binding"><span>OCI Image</span><small>{tool.image_reference??"未配置镜像引用"}</small><small>{tool.image_digest??"未登记 Digest"}</small></div>
        <div className="model-form-footer"><button className="secondary-button" type="button" onClick={()=>void setToolEnabled(tool)}>{tool.enabled?"禁用 Tool":"启用 Tool"}</button>
          {tool.tool_key!=="builtin.kali.nmap_tcp_fingerprint"&&tool.version_id&&["INSTALLED","FAILED"].includes(deploymentFor(tool)?.status??"")&&<button className="secondary-button" type="button" onClick={()=>void uninstallTool(tool)} disabled={deploymentBusy[tool.version_id]}>{deploymentBusy[tool.version_id]?"卸载中…":"卸载 Tool"}</button>}
          {tool.tool_key==="builtin.kali.nmap_tcp_fingerprint"&&tool.version_id&&tool.version_status==="ACTIVE"&&(()=>{
            const deploymentStatus=deploymentFor(tool)?.status??"NOT_INSTALLED";
            const serverBusy=["INSTALLING","UNINSTALLING","HEALTHCHECKING"].includes(deploymentStatus);
            const busyLabel=deploymentStatus==="INSTALLING"?"Executor 安装中…":deploymentStatus==="UNINSTALLING"?"Executor 卸载中…":deploymentStatus==="HEALTHCHECKING"?"Executor 健康检查中…":"部署与健康检查中…";
            return <button className="primary-button" type="button" onClick={()=>void installTool(tool)} disabled={deploymentBusy[tool.version_id!]||serverBusy}>{deploymentBusy[tool.version_id!]?"部署与健康检查中…":serverBusy?busyLabel:deploymentStatus==="INSTALLED"?"重新执行健康检查":deployments.some(item=>item.tool_id===tool.id&&item.status==="INSTALLED"&&item.tool_version_id!==tool.version_id)?"升级并健康检查":"安装并健康检查"}</button>;
          })()}
          {tool.version_id&&<div className="workspace-shortcut-actions">
            {tool.version_status!=="ACTIVE"&&<button className="secondary-button" type="button" onClick={()=>void setVersionStatus(tool,tool.version_id!,"ACTIVE")}>激活版本</button>}
            {tool.version_status==="ACTIVE"&&<button className="secondary-button" type="button" onClick={()=>void setVersionStatus(tool,tool.version_id!,"DISABLED")}>停用版本</button>}
            {tool.version_status!=="RETIRED"&&<button className="secondary-button" type="button" onClick={()=>void setVersionStatus(tool,tool.version_id!,"RETIRED")}>退役版本</button>}
          </div>}
        </div>
        <div className="model-form-footer"><button className="secondary-button" type="button" onClick={()=>void loadVersionHistory(tool)} disabled={historyLoading[tool.id]}>{historyLoading[tool.id]?"读取版本中…":versionHistory[tool.id]?"收起版本历史":"查看版本历史"}</button></div>
        {deployments.filter(item=>item.tool_id===tool.id&&item.tool_version_id!==tool.version_id).map(item=><div className="capability-tool-binding" key={item.id}><span>历史版本 v{item.version} 部署状态</span><strong>{item.status}</strong>{item.last_error&&<small role="alert">{item.last_error}</small>}{tool.tool_key!=="builtin.kali.nmap_tcp_fingerprint"&&["INSTALLED","FAILED"].includes(item.status)&&<button className="secondary-button" type="button" onClick={()=>void uninstallTool(tool,item.tool_version_id)} disabled={deploymentBusy[item.tool_version_id]}>{deploymentBusy[item.tool_version_id]?"卸载中…":"卸载此版本"}</button>}</div>)}
        {deploymentFor(tool)&&<div className="model-form-footer"><button className="secondary-button" type="button" onClick={()=>void loadDeploymentEvents(deploymentFor(tool)!)}>{deploymentEvents[deploymentFor(tool)!.id]?"收起部署操作历史":"查看部署操作历史"}</button></div>}
        {deploymentFor(tool)&&deploymentEvents[deploymentFor(tool)!.id]&&<div className="tool-version-history" aria-label={tool.name+" 部署操作历史"}>{deploymentEvents[deploymentFor(tool)!.id].map(event=><div className="tool-version-row" key={event.id}><div><strong>{event.event_type}</strong><span className="worker-state worker-state-restarting">{event.status}</span><small>{new Date(event.created_at).toLocaleString()}</small></div></div>)}</div>}
        {versionHistory[tool.id]&&<div className="tool-version-history" aria-label={tool.name+" 版本历史"}>
          {versionHistory[tool.id].length===0?<p>该 Tool 暂无登记版本。</p>:versionHistory[tool.id].map(version=><div className="tool-version-row" key={version.id}>
            <div><strong>v{version.version}</strong><span className="worker-state worker-state-restarting">{version.status}</span><small>{version.image_digest||version.image_reference||"未登记 OCI Digest"}</small></div>
            <div className="workspace-shortcut-actions">
              {version.status!=="ACTIVE"&&<button className="secondary-button" type="button" onClick={()=>void setVersionStatus(tool,version.id,"ACTIVE")}>激活此版本</button>}
              {version.status==="ACTIVE"&&<button className="secondary-button" type="button" onClick={()=>void setVersionStatus(tool,version.id,"DISABLED")}>停用此版本</button>}
              {version.status!=="RETIRED"&&<button className="secondary-button" type="button" onClick={()=>void setVersionStatus(tool,version.id,"RETIRED")}>退役此版本</button>}
            </div>
          </div>)}
        </div>}
      </article>)}</div>}
      <div className="model-admin-section-heading"><h3>Capability 映射</h3><span>{visible.length} 项</span></div>
      {visible.length===0?<div className="timeline-panel"><div className="empty-state"><strong>没有匹配的 Capability</strong></div></div>:
      <div className="capability-card-list">{visible.map(item=><article className="capability-card" key={item.capability_key}>
        <div className="capability-card-heading"><div><strong>{item.name}</strong><code>{item.capability_key}</code></div><span className={"worker-state "+(item.enabled?"worker-state-healthy":"worker-state-failed")}>{item.enabled?"已启用":"已禁用"}</span></div>
        <p>{item.description||"暂无描述"}</p><div className="capability-meta"><span>版本 <strong>{item.version}</strong></span><span>效果 <strong>{item.effect_class}</strong></span><span>风险 <strong>{item.risk_class}</strong></span></div>
        <div className="capability-tool-binding"><span>Tool 实现</span><strong>{item.tool_name||"未绑定可用 Tool Version"}</strong><small>{item.tool_key?item.tool_key+" · "+(item.tool_version??"版本未知"):"当前无活动映射"}</small><span className={"handler-state "+(item.handler_available?"handler-state-ready":"handler-state-unavailable")}>{item.handler_available?"当前 API Handler 已注册":"当前 API 实例无执行 Handler"}</span></div>
        <div className="capability-tool-binding"><span>实际执行模式</span><strong>{item.execution_mode==="STATIC_EVIDENCE_REVIEW"?"静态 Evidence 审查":item.execution_mode==="PASSIVE_LIVE_READ_ONLY"?"实时目标被动只读":item.execution_mode==="CONTROLLED_ACTIVE_READ_ONLY"?"授权范围受控主动只读":item.execution_mode==="LIVE_READ_ONLY"?"授权目标只读实测":item.execution_mode==="ACTIVE_VALIDATION"?"授权范围主动验证":"尚未声明"}</strong>{item.execution_mode==="STATIC_EVIDENCE_REVIEW"&&<small>只分析已上传或已关联的 Evidence，不访问实时目标。不能将其计为动态实战测试。</small>}{item.execution_mode==="PASSIVE_LIVE_READ_ONLY"&&<small>只对授权目标发送单次 HTTPS GET，不爬取、不登录、不修改状态。</small>}{item.execution_mode==="CONTROLLED_ACTIVE_READ_ONLY"&&<small>{executionModeHint(item)}</small>}</div>
        <details className="capability-agent-guidance"><summary>查看 AI Agent 使用指导</summary><p>{item.agent_guidance||"当前能力尚未提供 Agent 使用指导。"}</p></details>
        <details className="capability-agent-contract"><summary>查看输入 / 输出 JSON Schema</summary><strong>输入契约</strong><pre>{JSON.stringify(item.input_schema??{},null,2)}</pre><strong>输出契约</strong><pre>{JSON.stringify(item.output_schema??{},null,2)}</pre></details>
      </article>)}</div>}
    </section>
  );
}
