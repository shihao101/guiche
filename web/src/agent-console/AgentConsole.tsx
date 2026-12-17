import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { FormEvent, KeyboardEvent } from "react";
import * as api from "../projects/project-api";
import type {
  ConsoleAgentDispatch,
  ConsoleConversation,
  ConsoleMessage,
  ConsoleTurn,
  ConsoleTurnEvent,
  Engagement,
  Project,
  Workspace,
} from "../projects/project-api";
import "./agent-console.css";

const activeTurnStatuses = new Set([
  "RECEIVED", "UNDERSTANDING", "PLANNING", "QUEUED", "WAITING_FOR_APPROVAL",
  "DISPATCHING", "RUNNING", "PAUSED", "WAITING_FOR_USER", "CANCELLING",
]);

function formatTime(value?: string): string {
  if (!value) return "—";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "—";
  return new Intl.DateTimeFormat("zh-CN", {
    month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit",
  }).format(date);
}

function statusLabel(value: string): string {
  const labels: Record<string, string> = {
    ACTIVE: "进行中", ARCHIVED: "已归档", RECEIVED: "已接收",
    UNDERSTANDING: "理解指令", PLANNING: "规划中", WAITING_FOR_APPROVAL: "等待审批",
    DISPATCHING: "正在分派", RUNNING: "执行中", PAUSED: "已暂停",
    WAITING_FOR_USER: "等待你补充", COMPLETED: "已完成", FAILED: "失败",
    CANCELLED: "已取消", CANCELLING: "正在取消", QUEUED: "排队中", INITIALIZING: "初始化",
    SUCCEEDED: "成功", TIMED_OUT: "超时", CREATED: "已创建",
    COMPLETING: "正在归并结果",
    PROPOSED: "已提出委派", ACCEPTED: "已接受委派", REJECTED: "委派已拒绝",
    WAITING_MODEL: "等待模型响应", WAITING_TOOL: "等待工具执行",
    QUARANTINED: "已隔离", BLOCKED: "受策略阻止",
  };
  return labels[value] ?? value;
}

function eventLabel(value: string): string {
  const labels: Record<string, string> = {
    HUMAN_MESSAGE_RECEIVED: "收到人工指令",
    RUNTIME_RUN_CREATED: "Runtime 已创建",
    PLAN_REVISION_CREATED: "AI 已生成或更新执行计划",
    REPLAN_QUEUED: "AI 根据执行结果安排动态重规划",
    MANUAL_CONSOLE_RUN_CREATED: "人工指令进入规划",
    RUNTIME_RUN_STATUS_CHANGED: "Runtime 生命周期状态更新",
    TURN_START_FAILED: "指令启动失败",
    AGENT_DISPATCH_QUEUED: "Agent 已分派",
    AGENT_RUN_STARTED: "Agent 开始执行",
    AGENT_RUN_COMPLETED: "Agent 执行完成",
    AGENT_ATTEMPT_RESUMED: "Agent 已从上次执行检查点恢复",
    AGENT_TASK_RETRY_SCHEDULED: "Agent 失败后已安排重试",
    AGENT_TASK_COMPLETED: "任务完成并保存证据",
    AGENT_EVIDENCE_AND_FINDINGS_PERSISTED: "证据与漏洞候选/裁决结果已持久化",
    AGENT_TASK_FAILED: "Agent 任务失败",
    AGENT_DELEGATION_FAILED: "专家 Agent 执行失败，父 Agent 可重新规划",
    AGENT_MESSAGE_SENT: "Agent 发送协作消息",
    AGENT_DELEGATION_PROPOSED: "提出专家 Agent 委派",
    AGENT_DELEGATION_ACCEPTED: "专家 Agent 委派已接受",
    AGENT_DELEGATION_REJECTED: "专家 Agent 委派已拒绝",
    AGENT_DELEGATION_COMPLETED: "专家 Agent 委派已完成",
    AGENT_DELEGATION_CANCELLED: "专家 Agent 委派树已取消",
    AGENT_WORK_CANCELLED: "Runtime 已取消未完成的 Agent 工作",
    AGENT_CHECKPOINT_SAVED: "Agent 恢复检查点已保存",
    TURN_COMPLETED: "本轮指令完成",
    TURN_FAILED: "本轮指令失败",
    TURN_CANCELLED: "本轮指令已取消",
  };
  return labels[value] ?? value.replaceAll("_", " ").toLowerCase();
}

function eventDetail(item: ConsoleTurnEvent): string | null {
  const payload = item.payload ?? {};
  const stringValue = (key: string) => typeof payload[key] === "string" ? String(payload[key]) : "";
  const countValue = (key: string) => typeof payload[key] === "number" ? String(payload[key]) : "0";
  switch (item.event_type) {
    case "RUNTIME_RUN_STATUS_CHANGED":
      return `${stringValue("from")} → ${stringValue("to")} · Turn ${stringValue("turn_status") || "状态已同步"}`;
    case "PLAN_REVISION_CREATED":
      return `修订 #${countValue("revision_number")} · ${countValue("task_count")} 个任务`;
    case "REPLAN_QUEUED":
      return `第 ${countValue("replan_count")} 次重规划 · 剩余 Coverage ${countValue("actionable_coverage_count")} 项`;
    case "AGENT_DISPATCH_QUEUED":
      return `${stringValue("agent_name") || "Agent"} · ${stringValue("domain")}`;
    case "AGENT_RUN_STARTED":
      return stringValue("agent_name") || "";
    case "AGENT_MESSAGE_SENT":
      return `${stringValue("message_type") || "协作消息"} · ${stringValue("sender_agent_run_id")} → ${stringValue("receiver_agent_run_id")}`;
    case "AGENT_RUN_COMPLETED":
      return `Finding ${countValue("candidate_finding_count")} · Coverage 更新 ${countValue("coverage_update_count")}`;
    case "AGENT_DELEGATION_PROPOSED":
      return `${stringValue("child_role") || "专家 Agent"} · 深度 ${countValue("depth")} · ${stringValue("delegation_id")}`;
    case "AGENT_DELEGATION_ACCEPTED":
      return `${stringValue("child_role") || "专家 Agent"} · 子 Task ${stringValue("child_task_id")}`;
    case "AGENT_DELEGATION_COMPLETED":
      return `${stringValue("child_role") || "专家 Agent"} · Finding ${countValue("candidate_finding_count")} · Coverage ${countValue("coverage_update_count")} · ${stringValue("summary")}`;
    case "AGENT_DELEGATION_REJECTED":
      return `${stringValue("child_role") || "专家 Agent"} · ${stringValue("reason")}`;
    case "AGENT_DELEGATION_CANCELLED":
      return `取消 ${countValue("cancelled_delegation_count")} 个委派 · ${countValue("cancelled_task_count")} 个 Task`;
    case "AGENT_WORK_CANCELLED":
      return `Agent ${countValue("agent_run_count")} · Task ${countValue("task_count")} · 委派 ${countValue("delegation_count")} · Tool ${countValue("tool_run_count")} · 审批 ${countValue("approval_count")}`;
    case "AGENT_EVIDENCE_AND_FINDINGS_PERSISTED":
      return `Evidence ${countValue("evidence_count")} · Finding ${countValue("candidate_finding_count")} · Coverage 更新 ${countValue("coverage_update_count")}`;
    case "AGENT_TASK_RETRY_SCHEDULED":
      return `第 ${countValue("attempt_count")} 次尝试 · ${stringValue("error_code") || "可重试错误"}`;
    case "AGENT_ATTEMPT_RESUMED":
      return `恢复自 Agent ${stringValue("previous_agent_run_id") || "未知 Attempt"}`;
    case "AGENT_CHECKPOINT_SAVED":
      return `检查点 #${countValue("checkpoint_number")} · ${stringValue("checkpoint_type") || "恢复点"} · Agent ${stringValue("agent_run_id")}`;
    case "AGENT_DELEGATION_FAILED":
    case "AGENT_TASK_FAILED":
      return `${stringValue("error_code") || "执行失败"} · ${stringValue("summary")}`;
    default:
      return null;
  }
}

interface AgentConsoleProps {
  initialDraft: string;
  onInitialDraftConsumed: () => void;
}

export function AgentConsole({ initialDraft, onInitialDraftConsumed }: AgentConsoleProps) {
  const [workspaces, setWorkspaces] = useState<Workspace[]>([]);
  const [workspaceID, setWorkspaceID] = useState("");
  const [projects, setProjects] = useState<Project[]>([]);
  const [projectID, setProjectID] = useState("");
  const [engagements, setEngagements] = useState<Engagement[]>([]);
  const [engagementID, setEngagementID] = useState("");
  const [conversations, setConversations] = useState<ConsoleConversation[]>([]);
  const [conversationID, setConversationID] = useState("");
  const [messages, setMessages] = useState<ConsoleMessage[]>([]);
  const [turns, setTurns] = useState<ConsoleTurn[]>([]);
  const [agents, setAgents] = useState<ConsoleAgentDispatch[]>([]);
  const [events, setEvents] = useState<ConsoleTurnEvent[]>([]);
  const [draft, setDraft] = useState("");
  const [conversationTitle, setConversationTitle] = useState("");
  const [creating, setCreating] = useState(false);
  const [sending, setSending] = useState(false);
  const [cancelling, setCancelling] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [connectionState, setConnectionState] = useState<"connecting" | "connected" | "reconnecting">("connecting");
  const messageEndRef = useRef<HTMLDivElement | null>(null);
  const eventCursorRef = useRef(0);
  const conversationLoadRef = useRef(0);
  const selectedConversationRef = useRef("");
  const refreshTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const pendingSubmissionRef = useRef<{ conversationID: string; content: string; key: ReturnType<Crypto["randomUUID"]> } | null>(null);
  selectedConversationRef.current = conversationID;

  useEffect(() => {
    if (!initialDraft.trim()) return;
    setDraft(initialDraft);
    onInitialDraftConsumed();
  }, [initialDraft, onInitialDraftConsumed]);

  const selectedProject = projects.find((item) => item.id === projectID) ?? null;
  const selectedEngagement = engagements.find((item) => item.id === engagementID) ?? null;
  const selectedConversation = conversations.find((item) => item.id === conversationID) ?? null;
  const currentTurn = turns.find((item) => activeTurnStatuses.has(item.status)) ?? turns[turns.length - 1] ?? null;
  const isTurnActive = Boolean(turns.some((item) => activeTurnStatuses.has(item.status)));
  const currentPlanSummary = currentTurn?.plan_summary ?? {};
  const planCoverageGoals = Array.isArray(currentPlanSummary.coverage_goals)
    ? currentPlanSummary.coverage_goals.filter((goal): goal is string => typeof goal === "string")
    : [];
  const planBlockedQuestions = Array.isArray(currentPlanSummary.blocked_questions)
    ? currentPlanSummary.blocked_questions.filter((question): question is string => typeof question === "string")
    : [];

  const loadConversationData = useCallback(async (id: string) => {
    const generation = ++conversationLoadRef.current;
    const [loadedMessages, loadedTurns] = await Promise.all([
      api.listConsoleMessages(id),
      api.listConsoleTurns(id),
    ]);
    if (generation !== conversationLoadRef.current) return;
    setMessages(loadedMessages);
    setTurns(loadedTurns);
    const active = loadedTurns.find((item) => activeTurnStatuses.has(item.status));
    const latest = active ?? loadedTurns[loadedTurns.length - 1];
    if (latest) {
      const dispatches = await api.listConsoleAgents(id, latest.id);
      if (generation !== conversationLoadRef.current) return;
      setAgents(dispatches);
    } else {
      setAgents([]);
    }
  }, []);

  useEffect(() => {
    let active = true;
    setLoading(true);
    api.listWorkspaces().then((items) => {
      if (!active) return;
      setWorkspaces(items);
      setWorkspaceID(items[0]?.id ?? "");
      if (items.length === 0) setLoading(false);
    }).catch((reason: unknown) => {
      if (active) {
        setError(reason instanceof Error ? reason.message : "加载工作空间失败。");
        setLoading(false);
      }
    });
    return () => { active = false; };
  }, []);

  useEffect(() => {
    if (!workspaceID) {
      setProjects([]);
      setProjectID("");
      setLoading(false);
      return;
    }
    let active = true;
    setLoading(true);
    api.listProjects(workspaceID).then((items) => {
      if (!active) return;
      setProjects(items);
      setProjectID((current) => items.some((item) => item.id === current) ? current : (items[0]?.id ?? ""));
    }).catch((reason: unknown) => {
      if (active) setError(reason instanceof Error ? reason.message : "加载项目失败。");
    }).finally(() => { if (active) setLoading(false); });
    return () => { active = false; };
  }, [workspaceID]);

  useEffect(() => {
    if (!projectID) {
      setEngagements([]);
      setEngagementID("");
      setConversations([]);
      setConversationID("");
      return;
    }
    let active = true;
    Promise.all([api.listEngagements(projectID), api.listConsoleConversations(projectID)]).then(([activities, items]) => {
      if (!active) return;
      setEngagements(activities);
      setEngagementID((current) => activities.some((item) => item.id === current) ? current : (activities[0]?.id ?? ""));
      setConversations(items);
      setConversationID((current) => items.some((item) => item.id === current) ? current : (items[0]?.id ?? ""));
    }).catch((reason: unknown) => {
      if (active) setError(reason instanceof Error ? reason.message : "加载项目对话失败。");
    });
    return () => { active = false; };
  }, [projectID]);

  useEffect(() => {
    if (!conversationID) {
      conversationLoadRef.current += 1;
      setMessages([]);
      setTurns([]);
      setAgents([]);
      setEvents([]);
      eventCursorRef.current = 0;
      return;
    }
    let active = true;
    setError(null);
    setConnectionState("connecting");
    setEvents([]);
    eventCursorRef.current = 0;
    void loadConversationData(conversationID).catch((reason: unknown) => {
      if (active) setError(reason instanceof Error ? reason.message : "加载会话失败。");
    });
    return () => { active = false; };
  }, [conversationID, loadConversationData]);

  useEffect(() => {
    if (!conversationID) return;
    const source = new EventSource(api.consoleEventsURL(conversationID, eventCursorRef.current));
    setConnectionState("connecting");
    const handleEvent = (event: MessageEvent<string>) => {
      try {
        const item = JSON.parse(event.data) as ConsoleTurnEvent;
        if (item.sequence <= eventCursorRef.current) return;
        eventCursorRef.current = item.sequence;
        setEvents((current) => [...current, item]);
        setConnectionState("connected");
        // Replay may deliver a full page of historical events. Coalesce the
        // resulting snapshot refreshes instead of issuing one API fan-out per event.
        if (refreshTimerRef.current !== null) clearTimeout(refreshTimerRef.current);
        refreshTimerRef.current = setTimeout(() => {
          refreshTimerRef.current = null;
          if (selectedConversationRef.current === conversationID) {
            void loadConversationData(conversationID).catch(() => undefined);
          }
        }, 100);
      } catch {
        setError("收到无法解析的活动事件。");
      }
    };
    source.onopen = () => {
      setConnectionState("connected");
      setError((current) => current === "实时事件回放失败，正在尝试重新连接。" ? null : current);
      // Reconcile the persisted snapshot after initial connect and every
      // automatic EventSource reconnect, including intervals with no events.
      void loadConversationData(conversationID).catch(() => undefined);
    };
    const handleStreamError = () => {
      setError("实时事件回放失败，正在尝试重新连接。");
      setConnectionState("reconnecting");
    };
    source.addEventListener("stream_error", handleStreamError);
    source.onerror = () => setConnectionState("reconnecting");
    source.onmessage = handleEvent;
    return () => {
      source.removeEventListener("stream_error", handleStreamError);
      source.close();
      if (refreshTimerRef.current !== null) {
        clearTimeout(refreshTimerRef.current);
        refreshTimerRef.current = null;
      }
    };
  }, [conversationID, loadConversationData]);

  useEffect(() => {
    messageEndRef.current?.scrollIntoView({ behavior: "smooth", block: "end" });
  }, [messages]);

  const createConversation = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!selectedProject || !selectedEngagement || !conversationTitle.trim()) return;
    setCreating(true);
    setError(null);
    try {
      const item = await api.createConsoleConversation({
        project_id: selectedProject.id,
        engagement_id: selectedEngagement.id,
        title: conversationTitle.trim(),
      });
      setConversations((current) => [item, ...current]);
      setConversationID(item.id);
      setConversationTitle("");
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "创建对话失败。");
    } finally {
      setCreating(false);
    }
  };

  const sendMessage = async (event?: FormEvent<HTMLFormElement>) => {
    event?.preventDefault();
    const content = draft.trim();
    const targetConversationID = conversationID;
    if (!targetConversationID || !content || sending || isTurnActive) return;
    setSending(true);
    setError(null);
    const pending = pendingSubmissionRef.current;
    const submission = pending && pending.conversationID === targetConversationID && pending.content === content
      ? pending
      : { conversationID: targetConversationID, content, key: globalThis.crypto.randomUUID() };
    pendingSubmissionRef.current = submission;
    try {
      const result = await api.sendConsoleMessage(targetConversationID, content, submission.key);
      if (pendingSubmissionRef.current?.key === submission.key) pendingSubmissionRef.current = null;
      if (selectedConversationRef.current !== targetConversationID) return;
      setMessages((current) => [...current, result.message]);
      setTurns((current) => [...current, result.turn]);
      setDraft("");
      setConversations((current) => current.map((item) => item.id === targetConversationID
        ? { ...item, last_message_at: new Date().toISOString() } : item));
      const dispatches = await api.listConsoleAgents(targetConversationID, result.turn.id);
      if (selectedConversationRef.current === targetConversationID) setAgents(dispatches);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "提交人工指令失败。");
    } finally {
      setSending(false);
    }
  };

  const cancelCurrentRun = async () => {
    const targetConversationID = conversationID;
    const targetTurn = currentTurn;
    if (!selectedProject || !targetConversationID || !targetTurn?.runtime_run_id || cancelling || !isTurnActive) return;
    setCancelling(true);
    setError(null);
    try {
      const run = await api.cancelRuntimeRun(
        selectedProject.id,
        targetTurn.runtime_run_id,
        "Operator requested cancellation from the AI Agent Console.",
      );
      if (selectedConversationRef.current !== targetConversationID) return;
      const turnStatus = run.status === "SUCCEEDED" ? "COMPLETED"
        : run.status === "FAILED" || run.status === "BUDGET_EXHAUSTED" ? "FAILED"
        : run.status === "CANCELLED" ? "CANCELLED" : "CANCELLING";
      setTurns((current) => current.map((item) => item.id === targetTurn.id
        ? { ...item, status: turnStatus, runtime_status: run.status }
        : item));
      await loadConversationData(targetConversationID);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : "取消当前 Runtime 执行失败。");
    } finally {
      setCancelling(false);
    }
  };

  const handleComposerKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key === "Enter" && !event.shiftKey) {
      event.preventDefault();
      void sendMessage();
    }
  };

  const latestAgentByName = useMemo(() => {
    const result = new Map<string, ConsoleAgentDispatch>();
    for (const agent of agents) result.set(agent.id, agent);
    return [...result.values()];
  }, [agents]);

  return (
    <section className="agent-console-page" aria-label="AI 对话控制台">
      <header className="agent-console-toolbar">
        <div className="agent-console-title">
          <div className="agent-console-mark">✳</div>
          <div>
            <div className="agent-console-eyebrow">MANUAL AGENT CONTROL</div>
            <h2>AI 对话控制台</h2>
            <p>由人工指令启动一轮执行；AI 自主规划和调度 Agent，完成后等待下一条指令。</p>
          </div>
        </div>
        <div className="agent-console-context">
          <label>
            <span>项目</span>
            <select value={workspaceID} onChange={(event) => setWorkspaceID(event.target.value)}>
              {workspaces.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
            </select>
          </label>
          <label>
            <span>Project</span>
            <select value={projectID} onChange={(event) => setProjectID(event.target.value)}>
              {projects.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
            </select>
          </label>
          <label>
            <span>Engagement</span>
            <select value={engagementID} onChange={(event) => setEngagementID(event.target.value)}>
              {engagements.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
            </select>
          </label>
        </div>
      </header>

      {error && <div className="agent-console-error" role="alert">{error}</div>}

      <div className="agent-console-layout">
        <aside className="agent-console-conversations">
          <div className="agent-console-column-heading">
            <strong>对话历史</strong>
            <span>{conversations.length}</span>
          </div>
          <form className="agent-console-new-form" onSubmit={(event) => void createConversation(event)}>
            <input
              value={conversationTitle}
              onChange={(event) => setConversationTitle(event.target.value)}
              maxLength={160}
              placeholder="新对话名称"
              aria-label="新对话名称"
            />
            <button type="submit" disabled={creating || !selectedProject || !selectedEngagement || !conversationTitle.trim()}>
              {creating ? "创建中…" : "＋ 新建"}
            </button>
          </form>
          <div className="agent-console-conversation-list">
            {loading ? <div className="agent-console-hint">正在加载项目…</div> : null}
            {!loading && conversations.length === 0 ? (
              <div className="agent-console-hint">当前项目还没有对话。创建一个新对话后，输入人工指令即可启动一轮 Agent 执行。</div>
            ) : null}
            {conversations.map((item) => (
              <button
                type="button"
                key={item.id}
                className={"agent-console-conversation-item " + (conversationID === item.id ? "selected" : "")}
                onClick={() => setConversationID(item.id)}
              >
                <span className="agent-console-conversation-icon">◌</span>
                <span className="agent-console-conversation-copy">
                  <strong>{item.title}</strong>
                  <small>{formatTime(item.last_message_at ?? item.updated_at)}</small>
                </span>
                {item.id === conversationID ? <span className="agent-console-selected-dot" /> : null}
              </button>
            ))}
          </div>
          <div className="agent-console-side-foot">
            <span className="agent-console-connection-dot" />
            {connectionState === "connected" ? "事件流已连接" : connectionState === "reconnecting" ? "事件流重连中" : "事件流连接中"}
          </div>
        </aside>

        <section className="agent-console-chat">
          <div className="agent-console-chat-header">
            <div>
              <div className="agent-console-eyebrow">CONVERSATION</div>
              <strong>{selectedConversation?.title ?? "选择或新建一个对话"}</strong>
              <span>{selectedProject?.name ?? "未选择项目"} · {selectedEngagement?.name ?? "未选择测试活动"}</span>
            </div>
            <div className="agent-console-turn-controls">
              {currentTurn && (
                <span className={"agent-console-turn-status " + (isTurnActive ? "active" : "terminal")}>
                  {statusLabel(currentTurn.status)}
                </span>
              )}
              {isTurnActive && currentTurn?.runtime_run_id && (
                <button
                  type="button"
                  className="agent-console-cancel-button"
                  onClick={() => void cancelCurrentRun()}
                  disabled={cancelling}
                >
                  {cancelling ? "正在取消…" : "停止执行"}
                </button>
              )}
            </div>
          </div>

          <div className="agent-console-messages">
            {!conversationID ? (
              <div className="agent-console-welcome">
                <div className="agent-console-welcome-mark">✳</div>
                <h3>从一条人工指令开始</h3>
                <p>告诉鬼車你要分析什么。AI 会在这条指令的边界内制定计划、调度专业 Agent、调用已注册能力并分析证据。</p>
                <p className="agent-console-welcome-note">不会自动扩展到指令之外的新测试目标；发现新的范围需求时，会等待你确认。</p>
              </div>
            ) : messages.length === 0 ? (
              <div className="agent-console-welcome compact">
                <div className="agent-console-welcome-mark">◌</div>
                <h3>对话已准备就绪</h3>
                <p>提交第一条指令后，执行过程将在右侧展示。</p>
              </div>
            ) : (
              messages.map((item) => (
                <article className={"agent-console-message " + (item.role === "USER_MESSAGE" ? "user" : "assistant")} key={item.id}>
                  <div className="agent-console-message-avatar">{item.role === "USER_MESSAGE" ? "你" : item.role === "SYSTEM_NOTICE" ? "!" : "鬼"}</div>
                  <div className="agent-console-message-body">
                    <div className="agent-console-message-meta">
                      <strong>{item.role === "USER_MESSAGE" ? "你" : item.role === "SYSTEM_NOTICE" ? "系统通知" : "鬼車 AI"}</strong>
                      <time>{formatTime(item.created_at)}</time>
                    </div>
                    <p>{item.content}</p>
                  </div>
                </article>
              ))
            )}
            <div ref={messageEndRef} />
          </div>

          <form className="agent-console-composer" onSubmit={(event) => void sendMessage(event)}>
            {isTurnActive && (
              <div className="agent-console-running-notice">
                <span className="agent-console-pulse" />
                当前指令仍在执行中。完成后即可提交下一条人工指令。
              </div>
            )}
            <textarea
              rows={3}
              value={draft}
              onChange={(event) => setDraft(event.target.value)}
              onKeyDown={handleComposerKeyDown}
              disabled={!conversationID || isTurnActive || sending}
              placeholder={!conversationID ? "请先新建或选择一个对话…" : isTurnActive ? "等待当前指令完成…" : "输入指令…（Enter 发送，Shift+Enter 换行）"}
              aria-label="人工指令输入框"
            />
            <div className="agent-console-composer-footer">
              <span>仅由你的人工消息启动 Turn · 所有工具调用仍经过 Policy Engine</span>
              <button type="submit" disabled={!conversationID || !draft.trim() || isTurnActive || sending}>
                {sending ? "正在提交…" : "发送指令"} <span>↑</span>
              </button>
            </div>
          </form>
        </section>

        <aside className="agent-console-execution">
          <div className="agent-console-column-heading">
            <strong>实时执行</strong>
            <span>{agents.length} Agents</span>
          </div>
          <section className="agent-console-execution-card">
            <div className="agent-console-card-title">当前指令</div>
            {currentTurn ? (
              <>
                <div className="agent-console-execution-status">{statusLabel(currentTurn.status)}</div>
                <p>{currentTurn.instruction_summary}</p>
                <small>Run · {currentTurn.runtime_run_id ?? "等待 Runtime"}</small>
              </>
            ) : (
              <div className="agent-console-hint">尚无活动指令。提交一条人工指令后，此处会显示 Runtime 状态。</div>
            )}
          </section>

          {currentTurn && Object.keys(currentPlanSummary).length > 0 && (
            <section className="agent-console-execution-card">
              <div className="agent-console-card-title">AI 当前计划</div>
              <strong>{String(currentPlanSummary.plan_title ?? "执行计划")}</strong>
              {typeof currentPlanSummary.objective === "string" && (
                <p>{currentPlanSummary.objective as string}</p>
              )}
              {typeof currentPlanSummary.reasoning_summary === "string" && (
                <small>{currentPlanSummary.reasoning_summary as string}</small>
              )}
              <small>
                修订 #{String(currentPlanSummary.revision_number ?? "—")}
                {" · "}
                {String(currentPlanSummary.task_count ?? 0)} 个任务
              </small>
              {planCoverageGoals.length > 0 && (
                <div>
                  <small>计划覆盖目标</small>
                  <ul>
                    {planCoverageGoals.map((goal, index) => <li key={`${index}-${goal}`}>{goal}</li>)}
                  </ul>
                </div>
              )}
              {planBlockedQuestions.length > 0 && (
                <div>
                  <small>待澄清问题</small>
                  <ul>
                    {planBlockedQuestions.map((question, index) => <li key={`${index}-${question}`}>{question}</li>)}
                  </ul>
                </div>
              )}
            </section>
          )}

          <section className="agent-console-agent-section">
            <div className="agent-console-card-title">Agent Dispatch</div>
            {latestAgentByName.length === 0 ? (
              <div className="agent-console-hint">Agent 尚未分派。</div>
            ) : latestAgentByName.map((agent) => (
              <div className="agent-console-agent-row" key={agent.id} style={{ paddingLeft: agent.depth > 0 ? `${agent.depth * 14}px` : undefined }}>
                <div className="agent-console-agent-avatar">✳</div>
                <div className="agent-console-agent-copy">
                  <strong>{agent.agent_name}</strong>
                  <span>{agent.assigned_objective}</span>
                  <small>{agent.depth > 0 ? `第 ${agent.depth} 层专家 · 父 Agent ${agent.parent_agent_execution_id ?? "待启动"}` : "主 Agent"}</small>
                  {agent.resumes_agent_execution_id && (
                    <small>恢复自 Agent {agent.resumes_agent_execution_id}</small>
                  )}
                </div>
                <span className="agent-console-agent-state">{statusLabel(agent.status)}</span>
              </div>
            ))}
          </section>

          <section className="agent-console-event-section">
            <div className="agent-console-card-title">本轮事件</div>
            {events.length === 0 ? (
              <div className="agent-console-hint">等待第一条执行事件…</div>
            ) : (
              <div className="agent-console-event-list">
                {events.map((item) => (
                  <div className="agent-console-event-row" key={item.id}>
                    <span className="agent-console-event-dot" />
                    <div>
                      <strong>{eventLabel(item.event_type)}</strong>
                      <small>{formatTime(item.occurred_at)} · #{item.sequence}</small>
                      {eventDetail(item) && <small>{eventDetail(item)}</small>}
                    </div>
                  </div>
                ))}
              </div>
            )}
          </section>
          <div className="agent-console-safety-note">
            <strong>执行边界</strong>
            <span>新目标需人工确认；越权、破坏性和不支持的操作由 Go Policy Engine 拒绝。</span>
          </div>
        </aside>
      </div>
    </section>
  );
}
