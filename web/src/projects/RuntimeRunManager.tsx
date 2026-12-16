import { useCallback, useEffect, useState } from "react";
import type { FormEvent } from "react";
import * as api from "./project-api";
import type { RuntimeExecutionSnapshot, RuntimeRun } from "./project-api";

const statusLabels: Record<string, string> = {
  CREATED: "已创建", QUEUED: "排队中", INITIALIZING: "初始化", PLANNING: "AI 规划中",
  RUNNING: "执行中", WAITING_APPROVAL: "等待审批", WAITING_USER: "等待补充信息",
  PAUSED: "已暂停", CANCELLING: "正在取消", SUCCEEDED: "已完成", FAILED: "失败",
  CANCELLED: "已取消", BUDGET_EXHAUSTED: "预算耗尽",
};

const cancellableRunStatuses = new Set(["CREATED", "QUEUED", "INITIALIZING", "PLANNING", "RUNNING", "WAITING_APPROVAL", "WAITING_USER", "PAUSED"]);


function timeLabel(value: string): string {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "—" : new Intl.DateTimeFormat("zh-CN", {
    year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit",
  }).format(date);
}

const runBudgetLabels:Record<string,string> = {
  TOTAL_RUNTIME_SECONDS:"运行时长",MODEL_CALLS:"模型调用",MODEL_TOKENS:"模型 Token",
  TOOL_CALLS:"工具调用",AGENT_COUNT:"Agent 数量",AGENT_DEPTH:"委派深度",
  REPLAN_COUNT:"重规划",RETRY_COUNT:"重试",CONCURRENCY:"并发",OUTPUT_BYTES:"输出字节",
};
function runBudgetSummary(run:RuntimeRun):string[] {
  const policy=run.budget_policy??{};
  const usage=run.usage_summary??{};
  return Object.entries(runBudgetLabels).flatMap(([key,label])=>{
    const maximum=policy[key];
    if(typeof maximum!=="number")return [];
    const used=typeof usage[key]==="number"?usage[key]:0;
    const unit=key==="TOTAL_RUNTIME_SECONDS"?" 秒":key==="OUTPUT_BYTES"?" B":"";
    return [maximum === 0 ? `${label} ${used} · 不限` : `${label} ${used}/${maximum}${unit}`];
  });
}

export function RuntimeRunManager({ projectID, engagementID }: { projectID: string; engagementID?: string }) {
  const [items, setItems] = useState<RuntimeRun[]>([]);
  const [objective, setObjective] = useState("");
  const [loading, setLoading] = useState(true);
  const [starting, setStarting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [expandedRunID, setExpandedRunID] = useState<string | null>(null);
  const [runDetails, setRunDetails] = useState<Record<string, RuntimeExecutionSnapshot>>({});
  const [detailLoadingID, setDetailLoadingID] = useState<string | null>(null);
  const [cancellingDelegationID, setCancellingDelegationID] = useState<string | null>(null);
  const [cancellingRunID, setCancellingRunID] = useState<string | null>(null);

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
        const detail = await api.getRuntimeExecutionSnapshot(projectID, expandedRunID);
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
      const detail = await api.getRuntimeExecutionSnapshot(projectID, runID);
      setRunDetails((current) => ({ ...current, [runID]: detail }));
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "加载运行详情失败。");
    } finally {
      setDetailLoadingID((current) => current === runID ? null : current);
    }
  };


  const cancelRun = async (runID: string) => {
    if (cancellingRunID) return;
    if (!window.confirm("确定取消整个 Runtime Run 吗？所有未完成 Task、Agent 和专家委派都会停止；已完成的 Evidence 与 Finding 会保留。")) return;
    const reason = window.prompt("请输入取消原因（必填，最多 1200 字）：", "用户在 Runtime 工作台手动取消整个测试运行");
    if (reason === null) return;
    if (!reason.trim() || reason.trim().length > 1200) {
      setError("取消原因不能为空且不能超过 1200 字。");
      return;
    }
    setCancellingRunID(runID);
    setError(null);
    setNotice(null);
    try {
      const cancelled = await api.cancelRuntimeRun(projectID, runID, reason.trim());
      setItems((current) => current.map((item) => item.id === runID ? cancelled : item));
      setNotice("Runtime Run 已取消；未完成的 Agent、Task、委派、消息和执行租约已停止，已收集证据仍可查看。");
      await load();
    } catch (reasonError) {
      setError(reasonError instanceof Error ? reasonError.message : "取消 Runtime Run 失败。");
    } finally {
      setCancellingRunID(null);
    }
  };

  const cancelDelegation = async (runID: string, delegationID: string) => {
    if (cancellingDelegationID) return;
    if (!window.confirm("确定取消此专家委派及其尚未完成的后代任务吗？已完成的任务不会回滚。")) return;
    const reason = window.prompt("请输入取消原因（必填，最多 1200 字）：", "用户在 Runtime 工作台手动取消专家委派");
    if (reason === null) return;
    if (!reason.trim() || reason.trim().length > 1200) {
      setError("取消原因不能为空且不能超过 1200 字。");
      return;
    }
    setCancellingDelegationID(delegationID);
    setError(null);
    setNotice(null);
    try {
      await api.cancelRuntimeDelegation(projectID, runID, delegationID, reason.trim());
      setNotice("专家委派及未完成的后代执行已提交取消。");
      const detail = await api.getRuntimeExecutionSnapshot(projectID, runID);
      setRunDetails((current) => ({ ...current, [runID]: detail }));
      await load();
    } catch (reasonError) {
      setError(reasonError instanceof Error ? reasonError.message : "取消专家委派失败。");
    } finally {
      setCancellingDelegationID(null);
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
      <div className="runtime-run-list-heading"><strong>最近运行</strong><span>按创建时间倒序显示项目内可见运行</span></div>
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
                {runBudgetSummary(item).length>0&&<div className="runtime-run-budget-summary" aria-label="Runtime 预算与使用量">
                  {runBudgetSummary(item).map(value=><span key={value}>{value}</span>)}
                </div>}
                {item.last_error_summary && <small className="runtime-run-error-summary">{item.last_error_code}: {item.last_error_summary}</small>}
              </div>
              <div className="runtime-run-row-actions">
                <span className={"runtime-run-status runtime-run-status-" + item.status.toLowerCase()}>{statusLabels[item.status] ?? item.status}</span>
                {cancellableRunStatuses.has(item.status) && <button
                  className="secondary-button"
                  type="button"
                  onClick={() => void cancelRun(item.id)}
                  disabled={cancellingRunID !== null}
                >{cancellingRunID === item.id ? "正在取消…" : "取消运行"}</button>}
                <button className="secondary-button" type="button" onClick={() => void toggleDetails(item.id)}>
                  {expandedRunID === item.id ? "收起详情" : "运行详情"}
                </button>
              </div>
              {expandedRunID === item.id && (
                <div className="runtime-run-detail">
                  {detailLoadingID === item.id ? <span>正在读取最新运行状态…</span> : runDetails[item.id] ? (() => {
                    const detail = runDetails[item.id];
                    return <>
                      <div className="runtime-run-detail-summary">
                        <span>计划修订 <strong>{detail.plan_revisions.length}</strong></span>
                        <span>任务 <strong>{detail.tasks.length}</strong></span>
                        <span>Agent 执行 <strong>{detail.agents.length}</strong></span>
                        <span>Agent 委派 <strong>{detail.delegations.length}</strong></span>
                        <span>工具执行 <strong>{detail.tool_runs.length}</strong></span>
                        <span>Evidence <strong>{detail.evidence.length}</strong></span>
                        <span>Finding <strong>{detail.findings.length}</strong></span>
                        <span>Coverage <strong>{detail.coverage.length}</strong></span>
                      </div>
                      <section className="runtime-run-detail-section">
                        <strong>AI 计划修订</strong>
                        {detail.plan_revisions.length ? detail.plan_revisions.map((plan) => (
                          <article className="runtime-run-plan" key={plan.id}>
                            <div><b>R{plan.revision_number} · {plan.plan_title || "未命名计划"}</b><span>{plan.validation_status} · {timeLabel(plan.created_at)}</span></div>
                            <p>{plan.objective}</p>
                            <small>{plan.change_reason}</small>
                            {plan.reasoning_summary && <small>AI 推理摘要：{plan.reasoning_summary}</small>}
                          </article>
                        )) : <small>尚未持久化计划修订，Run 可能仍在排队或规划阶段。</small>}
                      </section>
                      <section className="runtime-run-detail-section">
                        <strong>任务执行队列</strong>
                        {detail.tasks.length ? detail.tasks.map((task) => (
                          <article className="runtime-run-task" key={task.id}>
                            <div className="runtime-run-task-heading"><b>{task.title}</b><span>{task.status}</span></div>
                            <p>{task.description}</p>
                            <small>{task.domain} · Agent 角色：{task.agent_role || "待分配"} · 尝试次数：{task.attempt_count} · Agent 执行：{task.agent_execution_count}</small>
                            {task.status === "READY" && task.attempt_count > 0 && <small>计划重试时间：{timeLabel(task.next_attempt_at)}</small>}
                            <small>目标：{task.target_refs.length ? task.target_refs.join("、") : "未指定"} </small>
                            <small>所需能力：{task.required_capabilities.length ? task.required_capabilities.join("、") : "未记录"}</small>
                            {task.completion_criteria.length > 0 && <small>完成标准：{task.completion_criteria.join("；")}</small>}
                          </article>
                        )) : <small>当前 Run 尚无任务记录。</small>}
                      </section>
                      <section className="runtime-run-detail-section">
                        <strong>Agent 执行与步骤</strong>
                        {detail.agents.length ? detail.agents.map((agent) => (
                          <article className="runtime-run-agent" key={agent.id}>
                            <div className="runtime-run-task-heading"><b>{agent.profile_name} · {agent.task_title}</b><span>{agent.status}</span></div>
                            <small>Agent Run：{agent.id}</small>
                            {agent.parent_agent_run_id && <small>父 Agent：{agent.parent_agent_run_id}</small>}
                            {agent.resumes_agent_run_id && <small>恢复自：{agent.resumes_agent_run_id}</small>}
                            {agent.steps.length > 0 ? <ol className="runtime-run-step-list">
                              {agent.steps.map((step) => <li key={step.step_number}>
                                <span>#{step.step_number} {step.step_type}</span><small>{step.status}{step.error_code ? " · " + step.error_code : ""}</small>
                                {step.tool_run_id && <code>Tool Run：{step.tool_run_id}</code>}
                                {step.model_invocation_id && <code>Model Invocation：{step.model_invocation_id}</code>}
                              </li>)}
                            </ol> : <small>暂无已持久化执行步骤。</small>}
                            <div className="runtime-run-checkpoint-history">
                              <strong>检查点历史（{agent.checkpoints?.length ?? (agent.latest_checkpoint ? 1 : 0)}）</strong>
                              {(agent.checkpoints?.length ? agent.checkpoints : agent.latest_checkpoint ? [agent.latest_checkpoint] : []).map((checkpoint) => (
                                <small key={checkpoint.id}>#{checkpoint.checkpoint_number} · {checkpoint.checkpoint_type} · Turn {checkpoint.current_turn} / Step {checkpoint.current_step} · SHA-256 {checkpoint.state_hash} · {timeLabel(checkpoint.created_at)}</small>
                              ))}
                              {!(agent.checkpoints?.length || agent.latest_checkpoint) && <small>尚无持久化检查点。</small>}
                            </div>
                            {agent.error_summary && <small className="runtime-run-error-summary">{agent.error_code}: {agent.error_summary}</small>}
                            {Object.keys(agent.output_summary).length > 0 && <pre>{JSON.stringify(agent.output_summary, null, 2)}</pre>}
                          </article>
                        )) : <small>尚无 Agent Execution 记录。</small>}
                      </section>
                      <section className="runtime-run-detail-section" aria-label="Agent 消息协作时间线">
                        <strong>Agent 消息协作时间线</strong>
                        {detail.messages.length ? detail.messages.map((message) => (
                          <article className="runtime-run-task" key={message.id}>
                            <div className="runtime-run-task-heading">
                              <b>{message.sender_profile_name} → {message.receiver_profile_name}</b>
                              <span>{message.message_type} · {message.status}</span>
                            </div>
                            <small>Message：{message.id} · Correlation：{message.correlation_id}</small>
                            {message.delegation_id && <small>关联委派：{message.delegation_id}</small>}
                            <small>发送：{timeLabel(message.created_at)} · 尝试次数：{message.attempts}{message.acknowledged_at ? " · 已确认：" + timeLabel(message.acknowledged_at) : " · 尚未确认"}</small>
                            {message.last_error_summary && <small className="runtime-run-error-summary">{message.last_error_code}: {message.last_error_summary}</small>}
                            <details>
                              <summary>查看结构化消息与信任分类</summary>
                              <pre>{JSON.stringify({
                                content_schema: message.content_schema,
                                content: message.content,
                                trust_classification: message.trust_classification,
                              }, null, 2)}</pre>
                            </details>
                          </article>
                        )) : <small>当前 Run 尚无 Agent 间消息；委派、协作或交接发生后会在此显示。</small>}
                      </section>
                      <section className="runtime-run-detail-section">
                        <strong>动态 Agent 委派关系</strong>
                        {detail.delegations.length ? detail.delegations.map((delegation) => (
                          <article className="runtime-run-delegation" key={delegation.id}>
                            <div className="runtime-run-task-heading"><b>{delegation.child_role} · 深度 {delegation.depth}</b><span>{delegation.status}</span></div>
                            <p>{delegation.objective}</p>
                            <small>父 Agent：{delegation.parent_agent_run_id} · 父任务：{delegation.parent_task_id}</small>
                            {delegation.child_agent_run_id && <small>子 Agent：{delegation.child_agent_run_id}</small>}
                            {delegation.child_task_id && <small>子任务：{delegation.child_task_id}</small>}
                            {Object.keys(delegation.result_summary).length > 0 && <pre>{JSON.stringify(delegation.result_summary, null, 2)}</pre>}
                            {["PROPOSED", "ACCEPTED", "QUEUED", "RUNNING"].includes(delegation.status) && (
                              <button className="secondary-button" type="button"
                                disabled={cancellingDelegationID !== null}
                                onClick={() => void cancelDelegation(item.id, delegation.id)}>
                                {cancellingDelegationID === delegation.id ? "正在取消…" : "取消此专家委派"}
                              </button>
                            )}
                          </article>
                        )) : <small>当前 Run 尚无 Agent 委派记录。</small>}
                      </section>
                      <section className="runtime-run-detail-section">
                        <strong>工具执行明细</strong>
                        {detail.tool_runs.length ? detail.tool_runs.map((tool) => (
                          <article className="runtime-run-task" key={tool.id}>
                            <div className="runtime-run-task-heading"><b>{tool.tool_name} · {tool.tool_version}</b><span>{tool.status}</span></div>
                            <small>Capability：{tool.capability_key} · Exit：{tool.exit_code ?? "—"} · 耗时：{tool.duration_ms ?? "—"} ms</small>
                            <small>Tool Run：{tool.id} · Task：{tool.task_id}</small>
                            {tool.agent_run_id && <small>Agent Run：{tool.agent_run_id}</small>}
                            <small>目标：{tool.target_refs.join("、") || "未记录"}</small>
                            {tool.output_ref && <small>输出引用：{tool.output_ref}</small>}
                            {tool.output_hash && <small>输出 SHA-256：{tool.output_hash}</small>}
                            <details><summary>输入摘要与执行环境</summary><pre>{JSON.stringify({input_summary:tool.input_summary,execution_environment:tool.execution_environment},null,2)}</pre></details>
                          </article>
                        )) : <small>当前 Run 尚无 Tool Run 记录。</small>}
                      </section>
                      <section className="runtime-run-detail-section">
                        <strong>Evidence 证据链</strong>
                        {detail.evidence.length ? detail.evidence.map((evidence) => (
                          <article className="runtime-run-task" key={evidence.id}>
                            <b>{evidence.title}</b>
                            <p>{evidence.summary}</p>
                            <small>{evidence.source_type} · {evidence.content_type} · {evidence.size_bytes} bytes</small>
                            <small>Evidence：{evidence.id} · SHA-256：{evidence.content_hash}</small>
                            <small>完整性：{evidence.integrity_state} · 脱敏：{evidence.redaction_state}</small>
                            {evidence.task_id && <small>关联 Task：{evidence.task_id}</small>}
                          </article>
                        )) : <small>当前 Run 尚无关联 Task 的 Evidence。</small>}
                      </section>
                      <section className="runtime-run-detail-section">
                        <strong>Finding 漏洞判断</strong>
                        {detail.findings.length ? detail.findings.map((finding) => (
                          <article className="runtime-run-task" key={finding.id}>
                            <div className="runtime-run-task-heading"><b>{finding.title}</b><span>{finding.severity} · {finding.status}</span></div>
                            <small>{finding.domain} · 置信度：{finding.confidence} · Finding：{finding.id}</small>
                            <p>{finding.reasoning}</p>
                            <small>支撑 Evidence：{finding.evidence_ids.join("、") || "无"}</small>
                            {finding.evidence_ids.length > 0 && (
                              <details>
                                <summary>查看 Finding 关联的 Evidence 来源</summary>
                                {finding.evidence_ids.map((evidenceID) => {
                                  const evidence = detail.evidence.find((item) => item.id === evidenceID);
                                  return <small key={evidenceID}>Evidence 标题：{evidence?.title ?? "该 Evidence 不在当前快照中"} · {evidence?.source_type ?? "UNKNOWN"} · {evidenceID}{evidence ? " · SHA-256 " + evidence.content_hash : ""}</small>;
                                })}
                              </details>
                            )}
                          </article>
                        )) : <small>当前 Run 尚无由本次 Run Evidence 支撑的 Finding。</small>}
                      </section>
                      <section className="runtime-run-detail-section">
                        <strong>Coverage 覆盖状态</strong>
                        {detail.coverage.length ? detail.coverage.map((coverage) => (
                          <article className="runtime-run-task" key={coverage.id}>
                            <div className="runtime-run-task-heading"><b>{coverage.domain} · {coverage.category}</b><span>{coverage.status}</span></div>
                            <p>{coverage.description}</p>
                            <small>{coverage.test_dimension} · Coverage：{coverage.id}</small>
                            <small>关联 Task：{coverage.task_id || "—"} · Evidence：{coverage.evidence_id || "—"}</small>
                            {coverage.evidence_id && (() => { const evidence = detail.evidence.find((item) => item.id === coverage.evidence_id); return <small>Evidence 标题：{evidence?.title ?? "该 Evidence 不在当前快照中"} · {evidence?.source_type ?? "UNKNOWN"} · SHA-256：{evidence?.content_hash ?? "—"}</small>; })()}
                            {coverage.blocker_reason && <small className="runtime-run-error-summary">阻塞原因：{coverage.blocker_reason}</small>}
                          </article>
                        )) : <small>当前 Run 尚无关联 Task 的 Coverage 记录。</small>}
                      </section>
                      <section className="runtime-run-detail-section">
                        <strong>Agent 消息协作时间线</strong>
                        {detail.messages.length ? detail.messages.map((message) => (
                          <article className="runtime-run-delegation" key={message.id}>
                            <div className="runtime-run-task-heading">
                              <b>{message.sender_profile_name} → {message.receiver_profile_name} · {message.message_type}</b>
                              <span>{message.status} · 投递 {message.attempts} 次</span>
                            </div>
                            <small>发送时间：{timeLabel(message.created_at)}{message.acknowledged_at ? " · 已确认：" + timeLabel(message.acknowledged_at) : ""}</small>
                            <small>消息 ID：{message.id}</small>
                            {message.delegation_id && <small>关联委派：{message.delegation_id}</small>}
                            <small>Schema：{message.content_schema} · Correlation：{message.correlation_id}</small>
                            {message.last_error_summary && <small className="runtime-run-error-summary">{message.last_error_code}: {message.last_error_summary}</small>}
                            <details>
                              <summary>查看结构化消息与信任分类</summary>
                              <pre>{JSON.stringify({ content: message.content, trust_classification: message.trust_classification }, null, 2)}</pre>
                            </details>
                          </article>
                        )) : <small>当前 Run 尚无 Agent 消息。</small>}
                      </section>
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
