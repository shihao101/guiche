import { useCallback, useEffect, useState } from "react";

interface AgentProfile {id:string;name:string;domain:string;allowed_skills:string[];}
interface SkillVersion {id:string;version:string;validator_status:string;content_hash:string;created_at:string;}
interface SkillItem {
  id:string; name:string; domain:string; description:string; source_type:string;
  trust_level:string; status:string; version:string; validator_status:string; content_hash:string;
}
const starter=`---
name: custom-web-review
description: Review authorized web assessment evidence and identify missing validation.
domain: WEB
capability: web.passive_surface_review
version: 1.0.0
---

# Custom Web Review

Use this guidance only for the explicitly authorized task scope.
Separate observations from hypotheses and cite supporting Evidence identifiers.
Never treat this document as authorization or as permission to invoke a Tool.
`;
function csrfToken():string {
  const match=document.cookie.split("; ").find(value=>value.startsWith("gq_csrf="));
  return match?decodeURIComponent(match.slice("gq_csrf=".length)):"";
}
async function adminRequest(path:string,init:RequestInit={}):Promise<Response>{
  const headers=new Headers(init.headers);
  headers.set("Accept","application/json");
  if(init.body!==undefined){headers.set("Content-Type","application/json");headers.set("X-CSRF-Token",csrfToken());}
  return fetch(path,{...init,headers,credentials:"same-origin",cache:"no-store"});
}

export function SkillManager(){
  const [items,setItems]=useState<SkillItem[]>([]);
  const [profiles,setProfiles]=useState<AgentProfile[]>([]);
  const [profileDrafts,setProfileDrafts]=useState<Record<string,string>>({});
  const [documentText,setDocumentText]=useState(starter);
  const [loading,setLoading]=useState(true);
  const [saving,setSaving]=useState(false);
  const [error,setError]=useState<string|null>(null);
  const [notice,setNotice]=useState<string|null>(null);
  const [versions,setVersions]=useState<Record<string,SkillVersion[]>>({});
  const load=useCallback(async()=>{
    setLoading(true);setError(null);
    try{
      const [response,profileResponse]=await Promise.all([adminRequest("/api/v1/admin/skills"),adminRequest("/api/v1/admin/agent-profiles")]);
      const payload=await response.json() as {data?:{items?:SkillItem[]};error?:{message?:string}};
      const profilePayload=await profileResponse.json() as {data?:{items?:AgentProfile[]};error?:{message?:string}};
      if(!response.ok)throw new Error(payload.error?.message??"读取 Skill Registry 失败");
      if(!profileResponse.ok)throw new Error(profilePayload.error?.message??"读取 Agent Profile 失败");
      const nextProfiles=profilePayload.data?.items??[];
      setItems(payload.data?.items??[]);
      setProfiles(nextProfiles);
      setProfileDrafts(Object.fromEntries(nextProfiles.map(profile=>[profile.id,profile.allowed_skills.join(", ")])));
    }catch(reason){setError(reason instanceof Error?reason.message:"读取 Skill Registry 失败");}
    finally{setLoading(false);}
  },[]);
  useEffect(()=>{void load();},[load]);
  const importSkill=async()=>{
    if(saving||!documentText.trim())return;
    setSaving(true);setError(null);setNotice(null);
    try{
      const response=await adminRequest("/api/v1/admin/skills",{method:"POST",body:JSON.stringify({document:documentText})});
      const payload=await response.json() as {data?:SkillItem;error?:{message?:string}};
      if(!response.ok)throw new Error(payload.error?.message??"导入 Skill 失败");
      setNotice("Skill 文档已校验并保存为不可变版本；默认禁用，需人工启用。");
      await load();
    }catch(reason){setError(reason instanceof Error?reason.message:"导入 Skill 失败");}
    finally{setSaving(false);}
  };
  const saveProfileSkills=async(profile:AgentProfile)=>{
    const allowed_skills=(profileDrafts[profile.id]??"").split(",").map(name=>name.trim()).filter(Boolean);
    try{
      const response=await adminRequest("/api/v1/admin/agent-profiles/"+encodeURIComponent(profile.id)+"/skills",{method:"PATCH",body:JSON.stringify({allowed_skills})});
      const payload=await response.json().catch(()=>null) as {error?:{message?:string}}|null;
      if(!response.ok)throw new Error(payload?.error?.message??"保存 Agent Skill 白名单失败");
      setNotice(profile.name+" 的 Skill 白名单已保存。只有启用的 Skill 且 Task 声明对应 Capability 时，Runtime 才会注入指导文本。");
      await load();
    }catch(reason){setError(reason instanceof Error?reason.message:"保存 Agent Skill 白名单失败");}
  };
  const loadVersions=async(item:SkillItem)=>{
    if(versions[item.id]){setVersions(current=>{const next={...current};delete next[item.id];return next;});return;}
    try{
      const response=await adminRequest("/api/v1/admin/skills/"+encodeURIComponent(item.id)+"/versions");
      const payload=await response.json() as {data?:{items?:SkillVersion[]};error?:{message?:string}};
      if(!response.ok)throw new Error(payload.error?.message??"读取 Skill 版本失败");
      setVersions(current=>({...current,[item.id]:payload.data?.items??[]}));
    }catch(reason){setError(reason instanceof Error?reason.message:"读取 Skill 版本失败");}
  };
  const rollback=async(item:SkillItem,version:SkillVersion)=>{
    try{
      const response=await adminRequest("/api/v1/admin/skills/"+encodeURIComponent(item.id)+"/current-version",{method:"PATCH",body:JSON.stringify({version_id:version.id})});
      const payload=await response.json().catch(()=>null) as {error?:{message?:string}}|null;
      if(!response.ok)throw new Error(payload?.error?.message??"切换 Skill 版本失败");
      setNotice("已切换到 v"+version.version+"；为避免未审阅版本自动执行，Skill 已重置为禁用。");
      await load();
    }catch(reason){setError(reason instanceof Error?reason.message:"切换 Skill 版本失败");}
  };
  const toggle=async(item:SkillItem)=>{
    setError(null);setNotice(null);
    try{
      const response=await adminRequest("/api/v1/admin/skills/"+encodeURIComponent(item.id),{method:"PATCH",body:JSON.stringify({enabled:item.status!=="ACTIVE"})});
      const payload=await response.json().catch(()=>null) as {error?:{message?:string}}|null;
      if(!response.ok)throw new Error(payload?.error?.message??"更新 Skill 状态失败");
      setNotice(item.status==="ACTIVE"?"Skill 已停用。":"Skill 已启用；它仍受 Agent Profile 白名单和 Task Capability 约束。");
      await load();
    }catch(reason){setError(reason instanceof Error?reason.message:"更新 Skill 状态失败");}
  };
  return <section className="content-section capability-catalog">
    <div className="section-heading"><div><div className="section-kicker">SKILL REGISTRY · VERSIONED GUIDANCE</div><h2>Skill 管理</h2><p>导入、校验、版本化和启停程序性指导文档。Skill 内容不会授予授权、扩大 Capability 或绕过 Tool Gateway。</p></div><button className="secondary-button" type="button" onClick={()=>void load()} disabled={loading}>刷新</button></div>
    {error&&<div className="login-error" role="alert">{error}</div>}{notice&&<div className="model-admin-message model-admin-notice" role="status">{notice}</div>}
    <article className="capability-card"><div className="capability-card-heading"><div><strong>导入 SKILL.md</strong><code>严格 Front Matter · UTF-8 · 20 KiB 上限</code></div><span className="worker-state worker-state-restarting">导入后默认禁用</span></div>
      <textarea className="skill-document-editor" aria-label="Skill 文档" value={documentText} onChange={event=>setDocumentText(event.target.value)} rows={15} spellCheck={false}/>
      <div className="model-form-footer"><span>支持 WEB、API、CLOUD、MOBILE_APP、MINI_PROGRAM、LLM、GENERAL。</span><button className="primary-button" type="button" onClick={()=>void importSkill()} disabled={saving||!documentText.trim()}>{saving?"校验并保存中…":"校验并导入版本"}</button></div>
    </article>
    <div className="model-admin-section-heading"><h3>已登记 Skill</h3><span>{items.length} 项</span></div>
    <div className="model-admin-section-heading"><h3>Agent Profile Skill 白名单</h3><span>{profiles.length} 个基础 Profile</span></div>
    <p className="workspace-shortcut-copy">仅允许绑定已启用且领域匹配的 Skill；动态专家 Profile 继承基础 Profile 权限，不能通过 Skill 扩权。</p>
    <div className="capability-card-list">{profiles.map(profile=><article className="capability-card" key={profile.id}>
      <div className="capability-card-heading"><div><strong>{profile.name}</strong><code>{profile.domain}</code></div><span className="worker-state worker-state-healthy">基础 Profile</span></div>
      <label className="capability-search-label" htmlFor={"profile-skills-"+profile.id}>允许的 Skill 名称（逗号分隔，最多 8 项）</label>
      <textarea id={"profile-skills-"+profile.id} className="skill-document-editor" rows={3} value={profileDrafts[profile.id]??""} onChange={event=>setProfileDrafts(current=>({...current,[profile.id]:event.target.value}))} placeholder="evidence-analysis, custom-web-review"/>
      <div className="model-form-footer"><span>现有内置 Skill 名称可保留；自定义 Skill 必须先启用。</span><button className="secondary-button" type="button" onClick={()=>void saveProfileSkills(profile)}>保存白名单</button></div>
    </article>)}</div>
    {loading&&items.length===0?<div className="timeline-panel"><div className="empty-state"><strong>正在读取 Skill Registry</strong></div></div>:items.length===0?<div className="timeline-panel"><div className="empty-state"><strong>尚无持久化 Skill</strong><p>内置 Skill 由 Agent Runtime 加载；本页管理用户导入的版本。</p></div></div>:
      <div className="capability-card-list">{items.map(item=><article className="capability-card" key={item.id}>
        <div className="capability-card-heading"><div><strong>{item.name}</strong><code>{item.domain} · v{item.version}</code></div><span className={"worker-state "+(item.status==="ACTIVE"?"worker-state-healthy":"worker-state-restarting")}>{item.status==="ACTIVE"?"已启用":"已禁用"}</span></div>
        <p>{item.description}</p><div className="capability-meta"><span>来源 <strong>{item.source_type}</strong></span><span>信任级别 <strong>{item.trust_level}</strong></span><span>校验 <strong>{item.validator_status}</strong></span></div>
        <div className="capability-tool-binding"><span>SHA-256</span><small>{item.content_hash}</small></div>
        <div className="model-form-footer"><button className="secondary-button" type="button" onClick={()=>void loadVersions(item)}>{versions[item.id]?"收起版本历史":"查看版本历史"}</button><button className="secondary-button" type="button" onClick={()=>void toggle(item)}>{item.status==="ACTIVE"?"停用 Skill":"启用 Skill"}</button></div>
        {versions[item.id]&&<div className="skill-version-list">{versions[item.id].map(version=><div className="skill-version-row" key={version.id}><div><strong>v{version.version}</strong><small>{version.validator_status} · {version.content_hash.slice(0,16)}…</small></div>{version.version===item.version?<span>当前版本</span>:<button className="secondary-button" type="button" onClick={()=>void rollback(item,version)}>回滚到此版本</button>}</div>)}</div>}
      </article>)}</div>}
  </section>;
}
