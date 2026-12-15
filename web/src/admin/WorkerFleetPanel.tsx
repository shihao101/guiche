import { useCallback, useEffect, useState } from "react";

interface WorkerInstance {
  worker_id: string;
  worker_type: string;
  hostname: string;
  process_id: number;
  status: string;
  started_at: string;
  heartbeat_at: string;
  lease_expires_at: string;
  stopped_at?: string;
  restart_count: number;
  last_error_code?: string;
  last_error_summary?: string;
}

const labels: Record<string,string> = {
  STARTING:"启动中", HEALTHY:"健康", RESTARTING:"重启中",
  STOPPING:"停止中", STOPPED:"已停止", FAILED:"失败", STALE:"心跳过期",
};

function timeLabel(value: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "—" : new Intl.DateTimeFormat("zh-CN", {
    month:"2-digit",day:"2-digit",hour:"2-digit",minute:"2-digit",second:"2-digit",
  }).format(date);
}

export function WorkerFleetPanel() {
  const [items,setItems]=useState<WorkerInstance[]>([]);
  const [loading,setLoading]=useState(true);
  const [error,setError]=useState<string|null>(null);
  const load=useCallback(async()=>{
    setLoading(true);setError(null);
    try {
      const response=await fetch("/api/v1/admin/workers",{credentials:"same-origin",cache:"no-store",headers:{Accept:"application/json"}});
      const payload=await response.json().catch(()=>null) as {data?:{items?:WorkerInstance[]};error?:{message?:string}}|null;
      if(!response.ok) throw new Error(payload?.error?.message??"无法读取 Worker 实例状态。");
      setItems(payload?.data?.items??[]);
    } catch(reason) {
      setError(reason instanceof Error?reason.message:"读取 Worker 实例状态失败。");
    } finally {setLoading(false);}
  },[]);
  useEffect(()=>{
    void load();
    const timer=window.setInterval(()=>void load(),10_000);
    return ()=>window.clearInterval(timer);
  },[load]);
  const healthy=items.filter(item=>item.status==="HEALTHY").length;
  const stale=items.filter(item=>item.status==="STALE"||item.status==="FAILED").length;
  return (
    <section className="content-section worker-fleet-panel">
      <div className="section-heading">
        <div><div className="section-kicker">WORKER OPERATIONS</div><h2>Worker 实例与生命周期</h2><p>跨进程实例登记、心跳租约、异常重启和故障恢复状态。</p></div>
        <button className="secondary-button" type="button" onClick={()=>void load()} disabled={loading}>{loading?"刷新中…":"刷新实例"}</button>
      </div>
      <div className="worker-fleet-summary">
        <div><span>实例总数</span><strong>{items.length}</strong></div>
        <div><span>健康实例</span><strong>{healthy}</strong></div>
        <div><span>异常 / 过期</span><strong>{stale}</strong></div>
      </div>
      {error&&<div className="login-error" role="alert">{error}</div>}
      {loading&&items.length===0?<div className="timeline-panel"><div className="empty-state"><strong>正在读取 Worker 实例</strong><p>从 PostgreSQL Worker Registry 获取最新心跳与状态。</p></div></div>:
      items.length===0?<div className="timeline-panel"><div className="empty-state"><strong>暂无 Worker 实例记录</strong><p>Worker 进程启动后会自动登记 Orchestrator、Agent、Report 和 Activity Outbox 实例。</p></div></div>:
      <div className="worker-instance-list">
        {items.map(item=>(
          <article className="worker-instance-card" key={item.worker_id}>
            <div className="worker-instance-heading">
              <div><strong>{item.worker_type}</strong><span>{item.hostname} · PID {item.process_id}</span></div>
              <span className={"worker-state worker-state-"+item.status.toLowerCase()}>{labels[item.status]??item.status}</span>
            </div>
            <div className="worker-instance-metrics">
              <span>最近心跳 <strong>{timeLabel(item.heartbeat_at)}</strong></span>
              <span>租约截止 <strong>{timeLabel(item.lease_expires_at)}</strong></span>
              <span>重启次数 <strong>{item.restart_count}</strong></span>
            </div>
            {item.last_error_summary&&<p className="worker-instance-error">{item.last_error_code??"WORKER_ERROR"} · {item.last_error_summary}</p>}
            <small>{item.worker_id}</small>
          </article>
        ))}
      </div>}
    </section>
  );
}
