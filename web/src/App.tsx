import { useState } from "react";
import { useAuth } from "./auth/AuthContext";
import { LoginPage } from "./auth/LoginPage";

const navigation = [
  { section: "工作空间", items: ["工作台", "项目空间", "AI 对话控制台"] },
  { section: "安全评估", items: ["资产中心", "测试任务", "Agent 运行", "漏洞与证据", "测试覆盖", "报告交付"] },
  { section: "平台", items: ["工具与能力", "模型配置", "系统管理"] }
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

function EmptyState({ title, detail }: { title: string; detail: string }) {
  return (
    <div className="empty-state">
      <div className="empty-mark">◇</div>
      <strong>{title}</strong>
      <p>{detail}</p>
    </div>
  );
}

function Dashboard() {
  const { user, logout } = useAuth();
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [sidebarOpen, setSidebarOpen] = useState(false);
  const [workspaceOpen, setWorkspaceOpen] = useState(false);

  return (
    <div className={`app-shell theme-${theme}`}>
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
                <div className={`nav-item ${item === "工作台" ? "nav-item-active" : ""}`} key={item}>
                  <Icon name={iconFor(item)} />
                  <span>{item}</span>
                  {item === "AI 对话控制台" && <span className="nav-tag">NEW</span>}
                </div>
              ))}
            </div>
          ))}
        </nav>

        <div className="sidebar-bottom">
          <div className="connection-state">
            <span className="state-dot state-dot-muted" />
            <span>PostgreSQL 认证服务已连接</span>
          </div>
          <div className="sidebar-version">GUICHE V1.0 · DEVELOPMENT</div>
        </div>
      </aside>

      <main className="main-column">
        <header className="topbar">
          <div className="topbar-leading">
            <button className="icon-button mobile-menu" onClick={() => setSidebarOpen(true)} aria-label="打开导航">
              <Icon name="menu" />
            </button>
            <div className="breadcrumbs">
              <span>工作空间</span><Icon name="chevron" /><strong>工作台</strong>
            </div>
          </div>
          <div className="topbar-actions">
            <span className="environment-pill"><span className="state-dot" />认证已连接</span>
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
          <section className="welcome-block">
            <div className="eyebrow"><span className="eyebrow-line" /> AI AUTONOMOUS SECURITY OPERATIONS</div>
            <div className="welcome-heading-row">
              <div>
                <h1>AI 安全指挥中心</h1>
                <p>从目标理解、测试规划到证据分析，由 AI 驱动安全评估流程。</p>
              </div>
              <div className="welcome-actions">
                <button className="secondary-button" onClick={() => setWorkspaceOpen(true)}>查看项目工作区 <Icon name="arrow" /></button>
              </div>
            </div>
          </section>

          <section className="status-grid" aria-label="系统概况">
            <div className="status-card status-card-featured">
              <div className="status-card-top"><span>系统状态</span><span className="status-icon">◈</span></div>
              <div className="status-value status-value-text">认证服务已连接</div>
              <div className="status-foot"><span className="state-dot" />当前账号 Session 已验证</div>
            </div>
            <div className="status-card">
              <div className="status-card-top"><span>活动项目</span><span className="status-icon">▰</span></div>
              <div className="status-value">—</div>
              <div className="status-foot">等待创建真实项目</div>
            </div>
            <div className="status-card">
              <div className="status-card-top"><span>运行中的 Agent</span><span className="status-icon">✳</span></div>
              <div className="status-value">—</div>
              <div className="status-foot">尚未接入 Agent Runtime</div>
            </div>
            <div className="status-card">
              <div className="status-card-top"><span>待处理审批</span><span className="status-icon">◇</span></div>
              <div className="status-value">—</div>
              <div className="status-foot">Policy Engine 尚未接入</div>
            </div>
          </section>

          <section className="content-section">
            <div className="section-heading">
              <div>
                <div className="section-kicker">LIVE OPERATIONS</div>
                <h2>AI 活动时间线</h2>
              </div>
              <span className="subtle-label">实时事件接入后显示</span>
            </div>
            <div className="timeline-panel">
              <EmptyState
                title="等待 Orchestrator 接入"
                detail="AI 规划、Agent 调度、工具执行、证据产生和漏洞判断将按时间顺序显示在这里。"
              />
            </div>
          </section>

          <section className="content-section">
            <div className="section-heading">
              <div>
                <div className="section-kicker">PROJECT DIRECTORY</div>
                <h2>项目空间</h2>
              </div>
              <span className="subtle-label">主目录 · 子项目</span>
            </div>
            <div className="directory-panel">
              <div className="directory-root">
                <div className="directory-root-icon"><Icon name="folder" /></div>
                <div>
                  <strong>项目主目录</strong>
                  <span>项目创建后，每个项目拥有独立且不可变更的存储路径。</span>
                </div>
              </div>
              <div className="directory-children">
                <div className="directory-placeholder"><span>＋</span><strong>创建项目后显示子目录</strong></div>
                <div className="directory-note">子项目目录可在主目录下横向浏览；项目文件、证据和报告仍按各自目录隔离存储。</div>
              </div>
            </div>
          </section>

          <footer className="page-footer">
            <span>鬼車 V1.0 · AI 主导决策 · Go 强制执行边界</span>
            <span>开发初始化界面，不代表业务能力已验收</span>
          </footer>
        </div>

        <div className="command-dock">
          <div className="command-dock-header">
            <span className="command-ai-mark">✳</span>
            <strong>向鬼車下达指令</strong>
            <span className="command-disabled-label">等待人工指令控制模块接通</span>
          </div>
          <textarea
            disabled
            rows={2}
            placeholder="后端人工指令入口尚未接通。完成后，你可以在这里直接指挥 AI 和 Agent。"
            aria-label="AI 指令输入框（尚未启用）"
          />
          <div className="command-dock-footer">
            <span>所有执行请求仍须经过授权范围与 Policy Engine 检查。</span>
            <button disabled className="send-button">发送指令 <span>↑</span></button>
          </div>
        </div>
      </main>

      <aside className={`workspace-panel ${workspaceOpen ? "workspace-open" : ""}`}>
        <div className="workspace-panel-header">
          <div>
            <div className="section-kicker">PROJECT WORKSPACE</div>
            <h2>实时项目工作区</h2>
          </div>
          <button className="icon-button workspace-close" onClick={() => setWorkspaceOpen(false)} aria-label="关闭项目工作区">×</button>
        </div>

        <section className="workspace-card">
          <div className="workspace-card-heading"><strong>当前项目</strong><span className="muted-chip">未选择</span></div>
          <EmptyState title="尚未选择项目" detail="创建或选择项目后，这里显示资产、测试活动、授权范围和项目文件。" />
        </section>

        <section className="workspace-card">
          <div className="workspace-card-heading"><strong>测试覆盖</strong><span className="muted-chip">等待数据</span></div>
          <EmptyState title="暂无覆盖数据" detail="覆盖矩阵由实际测试计划和任务结果动态建立，不以静态数字代替。" />
        </section>

        <section className="workspace-card">
          <div className="workspace-card-heading"><strong>最近输出物</strong><span className="muted-chip">0 项</span></div>
          <EmptyState title="暂无交付物" detail="报告和证据将在真实生成并持久化后展示。" />
        </section>

        <div className="workspace-panel-foot">
          <span className="state-dot state-dot-muted" />
          <span>项目数据面板等待 API 联调</span>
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
