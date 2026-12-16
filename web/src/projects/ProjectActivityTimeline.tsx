import { useEffect, useRef, useState } from "react";
import * as api from "./project-api";
import type { ProjectActivityEvent } from "./project-api";

function timeLabel(value: string): string {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "—";
  return new Intl.DateTimeFormat("zh-CN", {
    month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit",
  }).format(date);
}

function eventLabel(value: string): string {
  const labels: Record<string, string> = {
    RUNTIME_RUN_CREATED: "AI Runtime 已创建",
    RUNTIME_RUN_CANCELLED: "Runtime Run 已由用户取消",
    AGENT_RUN_STARTED: "Agent 开始执行",
    AGENT_TASK_COMPLETED: "Agent Task 已完成",
    AGENT_TASK_FAILED: "Agent Task 执行失败",
    MANUAL_CONSOLE_RUN_CREATED: "人工指令已进入规划",
    TOOL_RUN_COMPLETED: "工具调用完成",
    TOOL_RUN_FAILED: "工具调用失败",
    EVIDENCE_CREATED: "新证据已保存",
    FINDING_CANDIDATE_CREATED: "新增候选漏洞",
    COVERAGE_UPDATED: "测试覆盖状态已更新",
    AGENT_DELEGATION_CANCELLED: "专家委派及子执行已取消",
    AGENT_DELEGATION_PROPOSED: "Agent 提出专家委派",
    AGENT_DELEGATION_ACCEPTED: "专家委派已创建子任务",
    AGENT_MESSAGE_SENT: "Agent 发送协作消息",
    AGENT_CHECKPOINT_SAVED: "Agent 保存恢复检查点",
  };
  return labels[value] ?? value.replaceAll("_", " ").toLowerCase();
}

export function ProjectActivityTimeline({ projectID }: { projectID: string }) {
  const [items, setItems] = useState<ProjectActivityEvent[]>([]);
  const [loading, setLoading] = useState(true);
  const [streamState, setStreamState] = useState<"connecting" | "connected" | "reconnecting">("connecting");
  const [error, setError] = useState<string | null>(null);
  const cursor = useRef(0);

  useEffect(() => {
    let active = true;
    let source: EventSource | null = null;
    cursor.current = 0;
    setItems([]);
    setLoading(true);
    setError(null);
    setStreamState("connecting");

    if (!projectID) {
      setLoading(false);
      return () => { active = false; };
    }

    const connect = async () => {
      try {
        const initial = await api.listProjectActivityEvents(projectID, 0);
        if (!active) return;
        setItems(initial.items);
        cursor.current = initial.next_sequence;
        setLoading(false);

        // Connect only after the initial replay completes. This prevents the
        // snapshot response from overwriting events received by a racing stream.
        source = new EventSource(api.projectActivityStreamURL(projectID, cursor.current));
        source.onopen = () => {
          if (!active) return;
          setStreamState("connected");
          setError(null);
        };
        source.onerror = () => {
          if (active) setStreamState("reconnecting");
        };
        const receive = (event: MessageEvent<string>) => {
          if (!active) return;
          try {
            const item = JSON.parse(event.data) as ProjectActivityEvent;
            if (!Number.isSafeInteger(item.sequence) || item.sequence <= cursor.current) return;
            cursor.current = item.sequence;
            setItems((current) => [...current, item].slice(-100));
            setStreamState("connected");
          } catch {
            setError("项目活动事件格式无效。");
          }
        };
        source.addEventListener("activity", receive as EventListener);
        source.addEventListener("stream_error", () => {
          if (!active) return;
          // Keep EventSource alive: the server closes this response after the
          // error event, and EventSource must reconnect with Last-Event-ID.
          // Closing it here would permanently disable browser-managed replay.
          setError("项目活动事件续传失败，浏览器正在自动重连并续传。");
          setStreamState("reconnecting");
        });
      } catch (reason: unknown) {
        if (!active) return;
        setError(reason instanceof Error ? reason.message : "加载项目活动失败。");
        setLoading(false);
      }
    };

    void connect();
    return () => {
      active = false;
      source?.close();
    };
  }, [projectID]);

  return (
    <section className="project-activity-panel" aria-label="项目统一活动时间线">
      <div className="project-activity-head">
        <div>
          <strong>项目活动时间线</strong>
          <span>按项目全局序号记录规划、Agent、工具、证据与结果</span>
        </div>
        <span className={"project-activity-state " + (streamState === "connected" ? "connected" : "")}>
          {streamState === "connected" ? "实时连接" : streamState === "reconnecting" ? "重连中" : "连接中"}
        </span>
      </div>
      {error ? <div className="project-activity-error" role="alert">{error}</div> : null}
      {loading ? <div className="project-activity-empty">正在加载项目事件…</div> : null}
      {!loading && items.length === 0 ? (
        <div className="project-activity-empty">尚无项目执行事件。开始一项已授权的 AI 评估后，事件会在这里连续显示。</div>
      ) : (
        <div className="project-activity-list">
          {items.slice(-40).reverse().map((item) => (
            <details className="project-activity-event" key={item.id}>
              <summary>
                <span className={"project-activity-severity severity-" + item.severity.toLowerCase()} />
                <span className="project-activity-event-copy">
                  <strong>{item.summary || eventLabel(item.event_type)}</strong>
                  <small>{eventLabel(item.event_type)} · {timeLabel(item.occurred_at)}</small>
                </span>
                <code>#{item.sequence}</code>
              </summary>
              <div className="project-activity-detail">
                {item.engagement_id ? <span>Engagement: {item.engagement_id}</span> : null}
                {item.task_id ? <span>Task: {item.task_id}</span> : null}
                {item.agent_run_id ? <span>Agent Run: {item.agent_run_id}</span> : null}
                {item.tool_run_id ? <span>Tool Run: {item.tool_run_id}</span> : null}
                <pre>{JSON.stringify(item.detail, null, 2)}</pre>
              </div>
            </details>
          ))}
        </div>
      )}
    </section>
  );
}
