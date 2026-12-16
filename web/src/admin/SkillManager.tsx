import { useCallback, useEffect, useState } from "react";

interface AgentProfile {id:string;name:string;domain:string;allowed_skills:string[];}
interface SkillRegistryLimits {max_skill_file_bytes:number;max_skill_context_bytes:number;max_skill_archive_bytes:number;max_skill_unpacked_bytes:number;max_skills_per_agent:number;max_skill_files:number;max_skill_path_depth:number;zero_means_unlimited:boolean;}
interface SkillVersion {id:string;version:string;validator_status:string;content_hash:string;resource_count:number;created_at:string;}
interface SkillResource {relative_path:string;resource_type:string;media_type:string;size_bytes:number;content_hash:string;}
interface SkillItem {
  id:string; name:string; domain:string; description:string; source_type:string;
  trust_level:string; status:string; version:string; validator_status:string; content_hash:string; resource_count:number;
}
interface ProjectSkillBinding {
  skill_id:string; name:string; domain:string; global_status:string; version:string;
  content_hash:string; enabled:boolean; bound_by?:string; updated_at?:string;
}
interface ProjectOption { id:string; name:string; workspace_id:string; workspace_name:string; }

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
function formatConfiguredBytes(value:number):string {
  const configured=Number(value);
  if(!Number.isFinite(configured)||configured<=0)return "不限";
  const units=["B","KiB","MiB","GiB"];
  let amount=configured,index=0;
  while(amount>=1024&&index<units.length-1){amount/=1024;index++;}
  return (Number.isInteger(amount)?String(amount):amount.toFixed(1))+" "+units[index];
}
function formatConfiguredCount(value:number):string {
  const configured=Number(value);
  return !Number.isFinite(configured)||configured<=0?"不限":String(configured);
}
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
  const [registryLimits,setRegistryLimits]=useState<SkillRegistryLimits|null>(null);
  const [profileDrafts,setProfileDrafts]=useState<Record<string,string>>({});
  const [documentText,setDocumentText]=useState(starter);
  const [archiveFile,setArchiveFile]=useState<File|null>(null);
  const [resources,setResources]=useState<Record<string,SkillResource[]>>({});
  const [loading,setLoading]=useState(true);
  const [saving,setSaving]=useState(false);
  const [error,setError]=useState<string|null>(null);
  const [notice,setNotice]=useState<string|null>(null);
  const [versions,setVersions]=useState<Record<string,SkillVersion[]>>({});
  const [projectOptions,setProjectOptions]=useState<ProjectOption[]>([]);
  const [projectID,setProjectID]=useState("");
  const [projectBindings,setProjectBindings]=useState<ProjectSkillBinding[]>([]);
  const [loadingProjectBindings,setLoadingProjectBindings]=useState(false);
  const loadProjectOptions=useCallback(async()=>{
    const workspaceResponse=await adminRequest("/api/v1/workspaces");
    const workspacePayload=await workspaceResponse.json() as {data?:{items?:{id:string;name:string}[]};error?:{message?:string}};
    if(!workspaceResponse.ok)throw new Error(workspacePayload.error?.message??"读取 Workspace 失败");
    const workspaces=workspacePayload.data?.items??[];
    const grouped=await Promise.all(workspaces.map(async workspace=>{
      const response=await adminRequest("/api/v1/projects?workspace_id="+encodeURIComponent(workspace.id));
      const payload=await response.json() as {data?:{items?:{id:string;name:string;workspace_id:string}[]};error?:{message?:string}};
      if(!response.ok)throw new Error(payload.error?.message??"读取项目列表失败");
      return (payload.data?.items??[]).map(project=>({...project,workspace_name:workspace.name}));
    }));
    const next=grouped.flat();
    setProjectOptions(next);
    setProjectID(current=>next.some(item=>item.id===current)?current:(next[0]?.id??""));
  },[]);
  const loadProjectBindings=async()=>{
    const id=projectID.trim();
    if(!id){setError("当前账号没有可管理的项目，或尚未选择项目。");return;}
    setLoadingProjectBindings(true);setError(null);setNotice(null);
    try{
      const response=await adminRequest("/api/v1/admin/projects/"+encodeURIComponent(id)+"/skills");
      const payload=await response.json() as {data?:{items?:ProjectSkillBinding[]};error?:{message?:string}};
      if(!response.ok)throw new Error(payload.error?.message??"读取项目 Skill 绑定失败");
      setProjectBindings(payload.data?.items??[]);
    }catch(reason){setError(reason instanceof Error?reason.message:"读取项目 Skill 绑定失败");setProjectBindings([]);}
    finally{setLoadingProjectBindings(false);}
  };
  const toggleProjectBinding=async(item:ProjectSkillBinding)=>{
    const enabled=!item.enabled;
    setError(null);setNotice(null);
    try{
      const response=await adminRequest("/api/v1/admin/projects/"+encodeURIComponent(projectID.trim())+"/skills/"+encodeURIComponent(item.skill_id),{
        method:"PUT",body:JSON.stringify({enabled})
      });
      const payload=await response.json().catch(()=>null) as {error?:{message?:string}}|null;
      if(!response.ok)throw new Error(payload?.error?.message??"更新项目 Skill 绑定失败");
      await loadProjectBindings();
      setNotice(enabled?"Skill 已绑定到当前项目。":"Skill 已从当前项目解除绑定。");
    }catch(reason){setError(reason instanceof Error?reason.message:"更新项目 Skill 绑定失败");}
  };
  const load=useCallback(async()=>{
    setLoading(true);setError(null);
    try{
      const [response,profileResponse,limitsResponse]=await Promise.all([adminRequest("/api/v1/admin/skills"),adminRequest("/api/v1/admin/agent-profiles"),adminRequest("/api/v1/admin/skills/limits")]);
      const payload=await response.json() as {data?:{items?:SkillItem[]};error?:{message?:string}};
      const profilePayload=await profileResponse.json() as {data?:{items?:AgentProfile[]};error?:{message?:string}};
      const limitsPayload=await limitsResponse.json() as {data?:SkillRegistryLimits;error?:{message?:string}};
      if(!response.ok)throw new Error(payload.error?.message??"读取 Skill Registry 失败");
      if(!profileResponse.ok)throw new Error(profilePayload.error?.message??"读取 Agent Profile 失败");
      if(!limitsResponse.ok||!limitsPayload.data)throw new Error(limitsPayload.error?.message??"读取 Skill Registry 配置失败");
      const nextProfiles=profilePayload.data?.items??[];
      setItems(payload.data?.items??[]);
      setProfiles(nextProfiles);
      setRegistryLimits(limitsPayload.data);
      setProfileDrafts(Object.fromEntries(nextProfiles.map(profile=>[profile.id,profile.allowed_skills.join(", ")])));
      await loadProjectOptions();
    }catch(reason){setError(reason instanceof Error?reason.message:"读取 Skill Registry 失败");}
    finally{setLoading(false);}
  },[loadProjectOptions]);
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
  const importArchive=async()=>{
    if(saving||!archiveFile)return;
    setSaving(true);setError(null);setNotice(null);
    try{
      const body=new FormData();
      body.append("archive",archiveFile,archiveFile.name);
      const response=await fetch("/api/v1/admin/skills/archive",{
        method:"POST",body,credentials:"same-origin",cache:"no-store",
        headers:{Accept:"application/json","X-CSRF-Token":csrfToken()}
      });
      const payload=await response.json() as {data?:SkillItem;error?:{message?:string}};
      if(!response.ok)throw new Error(payload.error?.message??"导入 Skill ZIP 失败");
      setArchiveFile(null);
      setNotice("Skill ZIP 已校验并以不可变版本保存；资源文件仅存储，脚本未执行。新版本默认禁用。");
      await load();
    }catch(reason){setError(reason instanceof Error?reason.message:"导入 Skill ZIP 失败");}
    finally{setSaving(false);}
  };
  const loadResources=async(item:SkillItem,version:SkillVersion)=>{
    if(resources[version.id]){
      setResources(current=>{const next={...current};delete next[version.id];return next;});
      return;
    }
    try{
      const response=await adminRequest("/api/v1/admin/skills/"+encodeURIComponent(item.id)+"/versions/"+encodeURIComponent(version.id)+"/files");
      const payload=await response.json() as {data?:{items?:SkillResource[]};error?:{message?:string}};
      if(!response.ok)throw new Error(payload.error?.message??"读取 Skill 资源清单失败");
      setResources(current=>({...current,[version.id]:payload.data?.items??[]}));
    }catch(reason){setError(reason instanceof Error?reason.message:"读取 Skill 资源清单失败");}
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
    <article className="capability-card"><div className="capability-card-heading"><div><strong>导入 SKILL.md</strong><code>Front Matter · 文件 {registryLimits?formatConfiguredBytes(registryLimits.max_skill_file_bytes):"读取中…"} · 上下文 {registryLimits?formatConfiguredBytes(registryLimits.max_skill_context_bytes):"读取中…"} · ZIP {registryLimits?formatConfiguredBytes(registryLimits.max_skill_archive_bytes):"读取中…"} · 解压 {registryLimits?formatConfiguredBytes(registryLimits.max_skill_unpacked_bytes):"读取中…"} · 文件数 {registryLimits?formatConfiguredCount(registryLimits.max_skill_files):"读取中…"} · 路径深度 {registryLimits?formatConfiguredCount(registryLimits.max_skill_path_depth):"读取中…"}</code></div><span className="worker-state worker-state-restarting">导入后默认禁用</span></div>
      <textarea className="skill-document-editor" aria-label="Skill 文档" value={documentText} onChange={event=>setDocumentText(event.target.value)} rows={15} spellCheck={false}/>
      <div className="model-form-footer"><span>支持 WEB、API、CLOUD、MOBILE_APP、MINI_PROGRAM、LLM、GENERAL。</span><button className="primary-button" type="button" onClick={()=>void importSkill()} disabled={saving||!documentText.trim()}>{saving?"校验并保存中…":"校验并导入版本"}</button></div>
    </article>
    <article className="capability-card">
      <div className="capability-card-heading"><div><strong>导入完整 Skill ZIP</strong><code>SKILL.md · references/ · assets/ · scripts/</code></div><span className="worker-state worker-state-restarting">默认禁用 · 脚本不执行</span></div>
      <p>支持 Agent Skills 目录包。系统校验路径、重复条目、符号链接、资源清单和哈希；references 与 assets 作为惰性资源存储，scripts 只登记文件元数据，不自动运行。</p>
      <label className="capability-search-label" htmlFor="skill-archive-file">Skill ZIP 文件</label>
      <input id="skill-archive-file" aria-label="Skill ZIP 文件" className="capability-search-input" type="file" accept=".zip,application/zip" onChange={event=>setArchiveFile(event.target.files?.[0]??null)} />
      <div className="model-form-footer"><span>{archiveFile?archiveFile.name+" · "+formatConfiguredBytes(archiveFile.size):"选择 ZIP 文件后进行校验与导入。"}</span><button className="primary-button" type="button" onClick={()=>void importArchive()} disabled={saving||!archiveFile}>{saving?"校验并保存中…":"校验并导入 ZIP"}</button></div>
    </article>
    <article className="capability-card">
      <div className="capability-card-heading"><div><strong>项目级 Skill 绑定</strong><code>PROJECT SCOPE · EXPLICIT OPT-IN</code></div><span className="worker-state worker-state-restarting">未绑定默认不注入</span></div>
      <p>用户导入 Skill 必须先全局启用，再绑定到具体项目；Agent Runtime 还会叠加 Agent Profile 白名单和 Task Domain/Capability 限制。</p>
      <label className="capability-search-label" htmlFor="project-skill-binding-id">目标项目</label>
      <div className="model-form-footer"><select id="project-skill-binding-id" className="capability-search-input" value={projectID} onChange={event=>{setProjectID(event.target.value);setProjectBindings([]);}} disabled={projectOptions.length===0}>
        {projectOptions.length===0?<option value="">没有可访问项目</option>:projectOptions.map(item=><option key={item.id} value={item.id}>{item.workspace_name} / {item.name}</option>)}
      </select><button className="secondary-button" type="button" onClick={()=>void loadProjectBindings()} disabled={loadingProjectBindings||!projectID}>{loadingProjectBindings?"读取中…":"读取项目绑定"}</button></div>
      {projectBindings.length>0&&<div className="skill-version-list">{projectBindings.map(item=><div className="skill-version-row" key={item.skill_id}>
        <div><strong>{item.name}</strong><small>{item.domain} · v{item.version} · 全局 {item.global_status}</small></div>
        <button className="secondary-button" type="button" onClick={()=>void toggleProjectBinding(item)} disabled={loadingProjectBindings||(!item.enabled&&item.global_status!=="ACTIVE")}>{item.enabled?"解除项目绑定":"绑定到项目"}</button>
      </div>)}</div>}
      {projectBindings.length===0&&!loadingProjectBindings&&<p className="workspace-shortcut-copy">选择项目并读取 Skill 清单后，可逐项绑定或解除用户 Skill。</p>}
    </article>
    <div className="model-admin-section-heading"><h3>已登记 Skill</h3><span>{items.length} 项</span></div>
    <div className="model-admin-section-heading"><h3>Agent Profile Skill 白名单</h3><span>{profiles.length} 个基础 Profile</span></div>
    <p className="workspace-shortcut-copy">仅允许绑定已启用且领域匹配的 Skill；动态专家 Profile 继承基础 Profile 权限，不能通过 Skill 扩权。</p>
    <div className="capability-card-list">{profiles.map(profile=><article className="capability-card" key={profile.id}>
      <div className="capability-card-heading"><div><strong>{profile.name}</strong><code>{profile.domain}</code></div><span className="worker-state worker-state-healthy">基础 Profile</span></div>
      <label className="capability-search-label" htmlFor={"profile-skills-"+profile.id}>允许的 Skill 名称（逗号分隔，最多 {registryLimits?formatConfiguredCount(registryLimits.max_skills_per_agent):"读取中…"} 项）</label>
      <textarea id={"profile-skills-"+profile.id} className="skill-document-editor" rows={3} value={profileDrafts[profile.id]??""} onChange={event=>setProfileDrafts(current=>({...current,[profile.id]:event.target.value}))} placeholder="evidence-analysis, custom-web-review"/>
      <div className="model-form-footer"><span>现有内置 Skill 名称可保留；自定义 Skill 必须先启用。</span><button className="secondary-button" type="button" onClick={()=>void saveProfileSkills(profile)}>保存白名单</button></div>
    </article>)}</div>
    {loading&&items.length===0?<div className="timeline-panel"><div className="empty-state"><strong>正在读取 Skill Registry</strong></div></div>:items.length===0?<div className="timeline-panel"><div className="empty-state"><strong>尚无持久化 Skill</strong><p>内置 Skill 由 Agent Runtime 加载；本页管理用户导入的版本。</p></div></div>:
      <div className="capability-card-list">{items.map(item=><article className="capability-card" key={item.id}>
        <div className="capability-card-heading"><div><strong>{item.name}</strong><code>{item.domain} · v{item.version}</code></div><span className={"worker-state "+(item.status==="ACTIVE"?"worker-state-healthy":"worker-state-restarting")}>{item.status==="ACTIVE"?"已启用":"已禁用"}</span></div>
        <p>{item.description}</p><div className="capability-meta"><span>来源 <strong>{item.source_type}</strong></span><span>信任级别 <strong>{item.trust_level}</strong></span><span>校验 <strong>{item.validator_status}</strong></span></div>
        <div className="capability-tool-binding"><span>SHA-256</span><small>{item.content_hash}</small></div>
        <div className="model-form-footer"><button className="secondary-button" type="button" onClick={()=>void loadVersions(item)}>{versions[item.id]?"收起版本历史":"查看版本历史"}</button><button className="secondary-button" type="button" onClick={()=>void toggle(item)}>{item.status==="ACTIVE"?"停用 Skill":"启用 Skill"}</button></div>
        {versions[item.id]&&<div className="skill-version-list">{versions[item.id].map(version=><div className="skill-version-row" key={version.id}><div><strong>v{version.version}</strong><small>{version.validator_status} · {version.content_hash.slice(0,16)}… · {version.resource_count} 个资源文件</small></div><div className="workspace-shortcut-actions">{version.version===item.version?<span>当前版本</span>:<button className="secondary-button" type="button" onClick={()=>void rollback(item,version)}>回滚到此版本</button>}{version.resource_count>0&&<button className="secondary-button" type="button" onClick={()=>void loadResources(item,version)}>{resources[version.id]?"收起资源清单":"查看资源清单"}</button>}</div>{resources[version.id]&&<div className="skill-version-list">{resources[version.id].map(resource=><div className="skill-version-row" key={resource.relative_path}><div><strong>{resource.relative_path}</strong><small>{resource.resource_type} · {resource.media_type} · {formatConfiguredBytes(resource.size_bytes)}</small></div><small>{resource.resource_type==="SCRIPT"?"仅存储 · 未执行":resource.content_hash.slice(0,16)+"…"}</small></div>)}</div>}</div>)}</div>}
      </article>)}</div>}
  </section>;
}
