import { useEffect, useState } from "react";
import { useAuth } from "./auth/AuthContext";
import { LoginPage } from "./auth/LoginPage";
import { ProjectWorkspace } from "./projects/ProjectWorkspace";
import type { ProjectWorkspaceView } from "./projects/ProjectWorkspace";
import { ModelProviderSettings } from "./models/ModelProviderSettings";
import { AgentConsole } from "./agent-console/AgentConsole";
import { WorkerFleetPanel } from "./admin/WorkerFleetPanel";
import { ToolCapabilityCatalog } from "./admin/ToolCapabilityCatalog";
import { SkillManager } from "./admin/SkillManager";
import { MemoryManager } from "./memory/MemoryManager";

const navigation = [
  { section: "工作空间", items: ["工作台", "项目空间", "AI 对话控制台"] },
  { section: "安全评估", items: ["资产中心", "测试任务", "Agent 运行", "漏洞与证据", "测试覆盖", "报告交付"] },
  { section: "平台", items: ["技能管理", "记忆管理", "工具与能力", "模型配置", "系统管理"] }
];

function Icon({ name }: { name: string }) {
  const symbols: Record<string, string> = {
    dashboard: "▦",
    folder: "▰",
    chat: "◌",
    asset: "⌘",
    task: "≡",
    agent: "✳",
    finding: "◇",
    coverage: "▤",
    report: "▧",
    tools: "⌁",
    model: "◎",
    settings: "⚙",
    sun: "☼",
    moon: "☾",
    menu: "☰",
    arrow: "↗",
    chevron: "›"
  };
  return <span className="icon" aria-hidden="true">{symbols[name] ?? "·"}</span>;
}

function workspaceViewFor(page: string): ProjectWorkspaceView {
  switch (page) {
    case "资产中心": return "assets";
    case "测试任务": return "runs";
    case "Agent 运行": return "activity";
    case "漏洞与证据":
    case "测试覆盖": return "assessment";
    case "报告交付": return "reports";
    default: return "all";
  }
}

function Dashboard() {
  const { user, logout } = useAuth();
  const [theme, setTheme] = useState<"dark" | "light">(() => {
    try {
      return window.localStorage.getItem("guiche-theme") === "dark" ? "dark" : "light";
    } catch {
      return "light";
    }
  });
  useEffect(() => {
    try {
      window.localStorage.setItem("guiche-theme", theme);
    } catch {
      // Theme persistence is a convenience; a restricted storage context must
      // not prevent the authenticated workspace from rendering.
    }
    document.documentElement.dataset.theme = theme;
    document.documentElement.style.colorScheme = theme;
  }, [theme]);
  const [sidebarOpen, setSidebarOpen] = useState(false);
  const [workspaceOpen, setWorkspaceOpen] = useState(false);
  const [commandDraft, setCommandDraft] = useState("");
  const [activePage, setActivePage] = useState("工作台");

  return (
    <div className={`app-shell theme-${theme} ${workspaceOpen ? "workspace-visible" : "workspace-collapsed"}`}>
      <aside className={`sidebar ${sidebarOpen ? "sidebar-open" : ""}`}>
        <div className="brand">
          <div className="brand-mark">鬼</div>
          <div>
            <div className="brand-name">鬼車</div>
            <div className="brand-subtitle">GUICHE SECURITY AI</div>
          </div>
          <button className="icon-button sidebar-close" onClick={() => setSidebarOpen(false)} aria-label="关闭导航">×</button>
        </div>

        <div className="workspace-switcher">
          <div className="workspace-avatar">G</div>
          <div className="workspace-copy">
            <strong>个人工作空间</strong>
            <span>本地安全评估环境</span>
          </div>
          <Icon name="chevron" />
        </div>

        <nav className="primary-nav" aria-label="主导航">
          {navigation.map((group) => (
            <div className="nav-group" key={group.section}>
              <div className="nav-heading">{group.section}</div>
              {group.items.map((item) => (
                <button type="button" className={`nav-item nav-item-button ${item === activePage ? "nav-item-active" : ""}`} key={item} onClick={() => setActivePage(item)}>
                  <Icon name={iconFor(item)} />
                  <span>{item}</span>
                  {item === "AI 对话控制台" && <span className="nav-tag">NEW</span>}
                </button>
              ))}
            </div>
          ))}
        </nav>

        <div className="sidebar-bottom">
          <div className="connection-state">
            <span className="state-dot state-dot-muted" />
            <span>已登录 · 会话有效</span>
          </div>
          <div className="sidebar-version">GUICHE · DEVELOPMENT</div>
        </div>
      </aside>

      <main className="main-column">
        <header className="topbar">
          <div className="topbar-leading">
            <button className="icon-button mobile-menu" onClick={() => setSidebarOpen(true)} aria-label="打开导航">
              <Icon name="menu" />
            </button>
            <div className="breadcrumbs">
              <span>平台</span><Icon name="chevron" /><strong>{activePage}</strong>
            </div>
          </div>
          <div className="topbar-actions">
            <span className="environment-pill"><span className="state-dot" />会话有效</span>
            <button
              className="icon-button"
              onClick={() => setTheme(theme === "dark" ? "light" : "dark")}
              aria-label={theme === "dark" ? "切换到浅色主题" : "切换到深色主题"}
              title={theme === "dark" ? "浅色主题" : "深色主题"}
            >
              <Icon name={theme === "dark" ? "sun" : "moon"} />
            </button>
            <button className="user-avatar user-avatar-button" type="button" title={`退出登录：${user?.username ?? ""}`} aria-label="退出登录" onClick={() => void logout()}>{user?.username?.slice(0, 1).toUpperCase() ?? "U"}</button>
          </div>
        </header>

        <div className="page-scroll">
          {activePage === "模型配置" ? (
            <ModelProviderSettings />
          ) : activePage === "AI 对话控制台" ? (
            <AgentConsole initialDraft={commandDraft} onInitialDraftConsumed={() => setCommandDraft("")} />
          ) : activePage === "技能管理" ? (
            <SkillManager />
          ) : activePage === "记忆管理" ? (
            <MemoryManager />
          ) : activePage === "系统管理" ? (
            <WorkerFleetPanel />
          ) : activePage === "工具与能力" ? (
            <ToolCapabilityCatalog />
          ) : (
            <>
          <section className="welcome-block">
            <div className="eyebrow"><span className="eyebrow-line" /> AI 自主安全评估</div>
            <div className="welcome-heading-row">
              <div>
                <h1>{activePage === "工作台" ? "AI 安全指挥中心" : activePage}</h1>
                <p>{activePage === "工作台" ? "从目标理解、测试规划到证据分析，由 AI 驱动安全评估流程。" : "查看并管理当前项目的真实业务数据与执行结果。"}</p>
              </div>
              <div className="welcome-actions">
                <button className="secondary-button" onClick={() => setWorkspaceOpen(true)}>查看项目工作区 <Icon name="arrow" /></button>
              </div>
            </div>
          </section>

          <section className="content-section">
            <div className="section-heading">
              <div>
                <div className="section-kicker">项目运行</div>
                <h2>{activePage === "工作台" ? "项目空间与安全评估" : activePage}</h2>
              </div>
              <span className="subtle-label">主目录 · 子项目</span>
            </div>
            <ProjectWorkspace view={workspaceViewFor(activePage)} />
          </section>

            </>
          )}
          <footer className="page-footer">
            <span>AI 主导决策 · Agent 执行 · LLM 证据判定</span>
            <span>授权范围内的自主安全评估与证据管理</span>
          </footer>
        </div>

        {activePage !== "AI 对话控制台" && (
          <form className="command-dock command-dock-entry" onSubmit={(event) => {
            event.preventDefault();
            if (commandDraft.trim()) setActivePage("AI 对话控制台");
          }}>
            <div className="command-dock-header">
              <span className="command-ai-mark">✳</span>
              <strong>AI 指令</strong>
              <span>人工消息驱动 · 不会自动创建独立测试任务</span>
            </div>
            <textarea
              aria-label="工作台 AI 指令"
              rows={2}
              value={commandDraft}
              onChange={(event) => setCommandDraft(event.target.value)}
              placeholder="描述你希望 AI 调查的问题、目标或下一步工作…"
            />
            <div className="command-dock-footer">
              <span>提交后进入对话控制台，由 AI 理解指令并决定是否开展工作。</span>
              <button className="send-button" type="submit" disabled={!commandDraft.trim()}>进入对话控制台 <span>↗</span></button>
            </div>
          </form>
        )}
      </main>

      <aside className={`workspace-panel ${workspaceOpen ? "workspace-open" : ""}`}>
        <div className="workspace-panel-header">
          <div>
            <div className="section-kicker">项目工作区</div>
            <h2>项目工作区快捷入口</h2>
          </div>
          <button className="icon-button workspace-close" onClick={() => setWorkspaceOpen(false)} aria-label="关闭项目工作区">×</button>
        </div>

        <section className="workspace-card">
          <div className="workspace-card-heading"><strong>项目与授权</strong></div>
          <p className="workspace-shortcut-copy">管理项目、测试活动和授权范围。</p>
          <button className="secondary-button" type="button" onClick={() => { setActivePage("项目空间"); setWorkspaceOpen(false); }}>打开项目空间</button>
        </section>

        <section className="workspace-card">
          <div className="workspace-card-heading"><strong>资产与测试覆盖</strong></div>
          <p className="workspace-shortcut-copy">查看资产清单、漏洞证据和未完成测试项。</p>
          <div className="workspace-shortcut-actions">
            <button className="secondary-button" type="button" onClick={() => { setActivePage("资产中心"); setWorkspaceOpen(false); }}>资产中心</button>
            <button className="secondary-button" type="button" onClick={() => { setActivePage("测试覆盖"); setWorkspaceOpen(false); }}>测试覆盖</button>
          </div>
        </section>

        <section className="workspace-card">
          <div className="workspace-card-heading"><strong>执行与报告</strong></div>
          <p className="workspace-shortcut-copy">提交 AI 测试任务、查看运行状态并交付报告。</p>
          <div className="workspace-shortcut-actions">
            <button className="secondary-button" type="button" onClick={() => { setActivePage("测试任务"); setWorkspaceOpen(false); }}>测试任务</button>
            <button className="secondary-button" type="button" onClick={() => { setActivePage("报告交付"); setWorkspaceOpen(false); }}>报告交付</button>
          </div>
        </section>

        <div className="workspace-panel-foot">
          <span className="state-dot" />
          <span>入口连接项目工作区中的真实业务 API</span>
        </div>
      </aside>

      {sidebarOpen && <button className="mobile-scrim" aria-label="关闭导航菜单" onClick={() => setSidebarOpen(false)} />}
      {workspaceOpen && <button className="mobile-scrim workspace-scrim" aria-label="关闭项目工作区" onClick={() => setWorkspaceOpen(false)} />}
    </div>
  );
}

export default function App() {
  const { status, error, login, retry } = useAuth();

  if (status === "loading") {
    return (
      <main className="auth-state-shell">
        <div className="auth-state-card">
          <div className="login-brand-mark">鬼</div>
          <strong>正在验证登录状态</strong>
          <span>正在连接鬼車认证服务…</span>
        </div>
      </main>
    );
  }

  if (status === "unavailable") {
    return (
      <main className="auth-state-shell">
        <div className="auth-state-card">
          <div className="login-brand-mark">鬼</div>
          <strong>认证服务暂时不可用</strong>
          <span>{error ?? "无法连接后端，请检查服务和数据库状态。"}</span>
          <button className="login-submit" type="button" onClick={retry}>重新连接</button>
        </div>
      </main>
    );
  }

  if (status === "unauthenticated") {
    return <LoginPage onLogin={login} />;
  }

  return <Dashboard />;
}

function iconFor(label: string): string {
  if (label.includes("工作台")) return "dashboard";
  if (label.includes("项目")) return "folder";
  if (label.includes("对话")) return "chat";
  if (label.includes("资产")) return "asset";
  if (label.includes("任务")) return "task";
  if (label.includes("Agent")) return "agent";
  if (label.includes("漏洞")) return "finding";
  if (label.includes("覆盖")) return "coverage";
  if (label.includes("报告")) return "report";
  if (label.includes("工具")) return "tools";
  if (label.includes("模型")) return "model";
  return "settings";
}
