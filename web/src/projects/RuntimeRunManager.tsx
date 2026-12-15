import { useCallback, useEffect, useState } from "react";
import type { FormEvent } from "react";
import * as api from "./project-api";
import type { RuntimeRun } from "./project-api";

const statusLabels: Record<string, string> = {
  QUEUED: "排队中", INITIALIZING: "初始化", PLANNING: "AI 规划中",
  RUNNING: "执行中", WAITING_APPROVAL: "等待审批", WAITING_USER: "等待补充信息",
  PAUSED: "已暂停", SUCCEEDED: "已完成", FAILED: "失败",
  CANCELLED: "已取消", BUDGET_EXHAUSTED: "预算耗尽",
};

function timeLabel(value: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "—" : new Intl.DateTimeFormat("zh-CN", {
    year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit",
  }).format(date);
}

export function RuntimeRunManager({ projectID, engagementID }: { projectID: string; engagementID?: string }) {
  const [items, setItems] = useState<RuntimeRun[]>([]);
  const [objective, setObjective] = useState("");
  const [loading, setLoading] = useState(true);
  const [starting, setStarting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [expandedRunID, setExpandedRunID] = useState<string | null>(null);
  const [runDetails, setRunDetails] = useState<Record<string, RuntimeRun>>({});
  const [detailLoadingID, setDetailLoadingID] = useState<string | null>(null);

  const load = useCallback(async () => {
    if (!projectID) {
      setItems([]);
      setLoading(false);
      return;
    }
    setLoading(true);
    setError(null);
    try {
      const runs = await api.listRuntimeRuns(projectID);
      setItems(runs);
      if (expandedRunID) {
        const detail = await api.getRuntimeRun(projectID, expandedRunID);
        setRunDetails((current) => ({ ...current, [expandedRunID]: detail }));
      }
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "加载测试运行记录失败。");
    } finally {
      setLoading(false);
    }
  }, [projectID, expandedRunID]);

  useEffect(() => { void load(); }, [load]);

  useEffect(() => {
    if (!projectID) return;
    let active = true;
    let source: EventSource | null = null;
    let refreshing = false;
    let refreshQueued = false;
    api.listProjectActivityEvents(projectID, 0).then((result) => {
      if (!active) return;
      source = new EventSource(api.projectActivityStreamURL(projectID, result.next_sequence));
      const refresh = () => {
        if (refreshing) {
          refreshQueued = true;
          return;
        }
        refreshing = true;
        void load().finally(() => {
          refreshing = false;
          if (refreshQueued && active) {
            refreshQueued = false;
            refresh();
          }
        });
      };
      source.addEventListener("activity", refresh as EventListener);
    }).catch(() => undefined);
    return () => {
      active = false;
      source?.close();
    };
  }, [projectID, load]);

  const toggleDetails = async (runID: string) => {
    if (expandedRunID === runID) {
      setExpandedRunID(null);
      return;
    }
    setExpandedRunID(runID);
    setDetailLoadingID(runID);
    try {
      const detail = await api.getRuntimeRun(projectID, runID);
      setRunDetails((current) => ({ ...current, [runID]: detail }));
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "加载运行详情失败。");
    } finally {
      setDetailLoadingID((current) => current === runID ? null : current);
    }
  };

  const start = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!engagementID || !objective.trim() || starting) return;
    setStarting(true);
    setError(null);
    setNotice(null);
    try {
      const run = await api.startRuntimeRun(projectID, engagementID, objective.trim());
      setObjective("");
      setNotice("测试运行已提交，AI Orchestrator 将根据授权范围开始理解目标和制定计划。");
      setItems((current) => [run, ...current.filter((item) => item.id !== run.id)]);
      await load();
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "启动测试运行失败。");
    } finally {
      setStarting(false);
    }
  };

  return (
    <section className="runtime-run-manager" aria-label="测试任务与运行记录">
      <div className="runtime-run-heading">
        <div><strong>测试运行（Runtime Runs）</strong><span>AI Orchestrator · 计划 · Agent 调度 · 执行状态</span></div>
        <button className="secondary-button" type="button" onClick={() => void load()} disabled={loading}>刷新</button>
      </div>
      <form className="runtime-run-start" onSubmit={(event) => void start(event)}>
        <label htmlFor="runtime-run-objective">测试目标与人工指令</label>
        <textarea
          id="runtime-run-objective"
          value={objective}
          onChange={(event) => setObjective(event.target.value)}
          rows={3}
          maxLength={12000}
          required
          placeholder="描述本次测试目标、重点、限制和期望结果。AI 将自主制定计划并选择已授权的能力。"
        />
        <div className="runtime-run-start-footer">
          <small>{engagementID ? "当前测试活动已选中；是否可启动仍由服务端核验授权状态和 Scope。" : "请先创建并选择测试活动，再提交测试指令。"}</small>
          <button className="primary-button" type="submit" disabled={!engagementID || !objective.trim() || starting}>
            {starting ? "正在提交…" : "提交 AI 测试任务"}
          </button>
        </div>
      </form>
      {error && <div className="runtime-run-error" role="alert">{error}</div>}
      {notice && <div className="runtime-run-notice" role="status">{notice}</div>}
      <div className="runtime-run-list-heading"><strong>最近运行</strong><span>最多显示最近 100 项</span></div>
      {loading ? <div className="runtime-run-empty">正在加载运行记录…</div> : items.length === 0 ? (
        <div className="runtime-run-empty">当前项目还没有测试运行。提交上方人工指令后，运行状态和计划结果会显示在这里。</div>
      ) : (
        <div className="runtime-run-list">
          {items.map((item) => (
            <article className="runtime-run-row" key={item.id}>
              <div className="runtime-run-row-main">
                <strong>{item.objective}</strong>
                <span>{item.source_type === "MANUAL_CONSOLE" ? "人工对话控制台" : "自主测试"} · {timeLabel(item.created_at)}</span>
                <code>{item.id}</code>
                {item.last_error_summary && <small className="runtime-run-error-summary">{item.last_error_code}: {item.last_error_summary}</small>}
              </div>
              <div className="runtime-run-row-actions">
                <span className={"runtime-run-status runtime-run-status-" + item.status.toLowerCase()}>{statusLabels[item.status] ?? item.status}</span>
                <button className="secondary-button" type="button" onClick={() => void toggleDetails(item.id)}>
                  {expandedRunID === item.id ? "收起详情" : "运行详情"}
                </button>
              </div>
              {expandedRunID === item.id && (
                <div className="runtime-run-detail">
                  {detailLoadingID === item.id ? <span>正在读取最新运行状态…</span> : runDetails[item.id] ? (() => {
                    const detail = runDetails[item.id];
                    const budgets = Object.entries(detail.budget_policy ?? {});
                    const usage = detail.usage_summary ?? {};
                    return <>
                      <div className="runtime-run-detail-grid">
                        <div><small>当前计划版本</small><code>{detail.current_plan_revision_id ?? "尚未生成"}</code></div>
                        <div><small>最近更新</small><span>{timeLabel(detail.updated_at)}</span></div>
                        <div><small>开始时间</small><span>{detail.started_at ? timeLabel(detail.started_at) : "尚未开始"}</span></div>
                        <div><small>完成时间</small><span>{detail.completed_at ? timeLabel(detail.completed_at) : "进行中"}</span></div>
                      </div>
                      <div className="runtime-run-budget-list"><strong>运行预算 / 已用量</strong>
                        {budgets.length ? budgets.map(([key, maximum]) => <span key={key}>{key}: {usage[key] ?? 0} / {maximum}</span>) : <span>暂无预算数据</span>}
                      </div>
                      {detail.last_error_summary && <p className="runtime-run-error-summary">{detail.last_error_code}: {detail.last_error_summary}</p>}
                    </>;
                  })() : <span>暂无运行详情。</span>}
                </div>
              )}
            </article>
          ))}
        </div>
      )}
    </section>
  );
}
