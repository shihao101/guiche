# 鬼車（Guiche）

鬼車是通用型、实战型 AI 自主渗透测试智能体。AI 负责理解目标、判断环境、制定和修订计划、选择 Skill/Capability/Tool、组织专业 Agent、分析真实 Evidence 并决定下一步；Go Runtime 负责授权门禁、执行状态、并发、预算、生命周期和审计。工具输出只作为证据来源，漏洞结论由 LLM Finding Judge 独立判断。

> **当前状态：V1.0 NOT READY。** 23 份正式方案已进入主线代码整合。main 已包含动态 Agent Profile、Run/Task 预算、历史上下文与有界多轮决策、专用 Kali Executor、数据库最后授权校验、固定 R1 TCP 服务指纹能力及跨计划 Coverage 身份。Run 级自动 Coverage 缺口触发再规划、Agent 间委派/消息协作、六领域完整实战能力、真实 Docker/Kali 运行验收、报告文件交付和浏览器全流程 E2E 仍未完成。

## 核心结构

- **AI Orchestrator**：LLM 生成计划，Go 校验项目/Engagement/授权目标、Capability、Agent Profile 和依赖；历史计划、Coverage、Evidence、Finding 已形成重规划上下文，REPLAN_COUNT 预算字段已建立；但 Task 全部结束后自动评估 Coverage、递增预算并重入队的 Run 级触发器仍未接通。
- **Agent Runtime**：固定基础 Definition + 项目/Run 作用域动态专业 Profile；Agent Run 固化 Profile、Capability 和预算快照；Agent 可在受限决策轮次内根据新 Evidence 决定是否调用下一项已授权 Capability。
- **Skill / Knowledge / Memory**：7 个内置 Skill 通过严格 Manifest 与 Profile allowlist 装载；Skill/Knowledge/Memory 均为不可信上下文，不能授予权限或覆盖 Policy。
- **Policy Engine / Tool Gateway**：拒绝优先；每次工具请求重新校验当前用户、项目、Engagement、授权 Scope、Risk Class、Capability 和预算。
- **Kali Executor**：Worker 经 Unix Socket 请求独立 Executor；只有 Executor 接触 Docker Socket。Executor 在启动前通过只读数据库账号再次验证 Tool Run、R1 Policy Decision、有效授权和精确 Scope。当前仅开放固定单主机 TCP Top-100 指纹工具，没有通用 Shell/任意命令入口。
- **Evidence / Finding / Coverage**：Evidence 具备来源、哈希与完整性状态；候选 Finding 必须引用 Evidence；独立 LLM Judge 决定 CONFIRMED / REJECTED / NEEDS_REVIEW；跨计划稳定 Coverage Key 保留同一测试维度的历史状态。

## 技术基线

- Go：API、Orchestrator、Agent Runtime、Policy Engine、Tool Gateway、独立 Executor。
- Python：受限协议执行与扩展分析。
- React + TypeScript：中文 Web 工作台。
- PostgreSQL 18：权威结构化状态，当前 29 组版本化 Migration。
- Docker Engine + Digest 固定 Kali 镜像：隔离工具执行。
- SSE / WebSocket：实时交互与事件通信基础。

## 本地开发

要求 Go 1.27.5、Node.js/npm 与 PostgreSQL 18。运行：

```bash
make check
make build
```

数据库结构通过独立命令显式升级，不会在 API 或 Worker 启动时静默修改：

```bash
GQ_DATABASE_URL='postgres://...' make migrate
```

Migration Runner 使用 PostgreSQL advisory lock、逐版本事务与 SHA-256 内容校验；已应用 Migration 不允许原地修改。

本地配置样例位于 `configs/guiche.example.env`。Linux systemd 部署说明、Worker/Executor 独立环境文件及 Socket 权限要求见 [deploy/README.md](deploy/README.md)。

## 安全边界

- 仅在明确、有效、当前项目和 Engagement 范围内执行。
- 所有工具执行必须通过 Tool Gateway 与 Policy Engine；Kali Executor 再做一次数据库授权核验。
- 普通 API/Worker/Agent/Python/Kali 容器不得持有 Docker Socket。
- R2 变更操作需逐项审批；R3 破坏性操作、DoS、暴力破解、凭据攻击和 OT/ICS 主动控制拒绝或保持不支持。
- 发现资产不自动等于授权资产；新目标必须重新核对授权范围。
- 不提交 API Key、密码、Token、私钥或其他 Secret。

## 发布验收状态

自动化 CI 通过只证明对应 Go/Python/Web/PG18 检查通过，不代表 V1.0 产品验收。真实 Docker/Kali、真实模型供应商、六领域实战覆盖、完整 Agent 间协作、浏览器 E2E、报告文件生成和生产部署仍需分别提供可复核证据。查看 `docs/implementation/` 中的实施状态、任务台账、已知问题、发布门禁与测试证据索引。
