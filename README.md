# 鬼車（Guiche）

鬼車是通用型、实战型 AI 自主渗透测试智能体。AI 负责理解目标、判断环境、制定和修订计划、选择 Skill / Capability / Tool、组织专业 Agent、分析真实 Evidence 并决定下一步；Go Runtime 负责授权门禁、执行状态、并发、预算、生命周期和审计。鬼車不是固定流程扫描器，也不是扫描结果摘要器。
> **当前状态：V1.0 NOT READY。** 23 份正式方案已进入主线整合。当前研发分支 `integration/v1.0-consolidated` 的最新代码提交为 `75846074fd286ae2d8bcb176c4333a21ea2f6872`。其父提交 `9f6c71aba0c41b26a37057a00c2b5d8631acb40e` 的 GitHub Actions Run #49758588149 中，Go、Python、Web（含真实 API 浏览器 E2E）、PostgreSQL 18 四个 Job 全部成功；最新代码提交仍待下一轮 Actions 验证。CI 通过不等于真实生产环境或 V1.0 产品验收。
> **当前状态：V1.0 NOT READY。** 23 份正式方案已进入主线整合。当前研发分支 integration/v1.0-consolidated 的核对 HEAD 为 `9f6c71aba0c41b26a37057a00c2b5d8631acb40e`。GitHub Actions Run #49758588149 的 Go、Python、Web（含真实 API 浏览器 E2E）、PostgreSQL 18 四个 Job 全部成功；CI 通过不等于真实生产环境或 V1.0 产品验收。ns Run #1540 的 Go、Python、Web（含真实 API 浏览器 E2E）、PostgreSQL 18 四个 Job 全部成功。CI 通过不等于真实生产环境或 V1.0 产品验收。

## 核心结构

- **AI Orchestrator**：LLM 生成计划；Go 校验项目、Engagement、授权目标、Capability、Agent Profile 和依赖。历史计划、Coverage、Evidence、Finding 进入重规划上下文；Task 批次完成时可原子评估 Coverage、消费 REPLAN_COUNT、创建 REPLAN Turn 并重新排队。后续行动由 AI 根据新证据和预算重新决策，不将测试流程固化为扫描步骤。
- **Agent Runtime**：固定基础 Definition + 项目 / Run 作用域动态专家 Profile；Agent Run 固化 Profile、Capability 和预算快照。Agent 在有界决策轮次内读取最新 Tool Result / Evidence，自主决定下一项已注册 Capability、委派协作或停止。Parent / Child / Peer 消息、取消传播、重试退避、Checkpoint / Resume 已有核心实现；多代恢复、长时故障和多主机负载仍需持续验收。
- **Skill / Knowledge / Memory**：内置 Skill、用户 Skill Registry、项目绑定和 Agent Profile allowlist 已接入；所有外部指导与知识均是不可信上下文，不能授予权限或覆盖 Policy。
- **Policy Engine / Tool Gateway**：拒绝优先；每次工具执行重新核验用户、项目、Engagement、授权 Scope、Risk Class、Capability 和预算。工具清单用于向 AI 暴露能力、适用场景和执行状态，不替代 AI 决策。
- **Kali Executor**：Worker 经 Unix Socket 请求独立 Executor；只有 Executor 接触 Docker Socket。Executor 在启动前通过只读数据库账号再次验证 Tool Run、Policy Decision、有效授权和精确 Scope。工具部署生命周期包含 Digest 校验、安装、健康检查、升级、卸载及操作代次 fencing；真实 Docker 生命周期检查已纳入 CI。
- **Evidence / Finding / Coverage / Report**：Evidence 保存来源与哈希；候选 Finding 必须引用 Evidence；独立 LLM Judge 决定 CONFIRMED / REJECTED / NEEDS_REVIEW；跨计划稳定 Coverage Key 保留测试维度状态；报告范围为 Markdown / HTML。

## 技术基线

- Go：API、Orchestrator、Agent Runtime、Policy Engine、Tool Gateway、独立 Executor。
- Python：受限协议执行与扩展分析。
- React + TypeScript：中文 Web 工作台，支持实时活动、Run 执行图谱、Agent 协作、Evidence / Finding / Coverage 追溯和报告入口。
- PostgreSQL 18：权威结构化状态，当前分支包含 41 组版本化 Migration。
- Docker Engine + Digest 固定镜像：隔离工具执行。
- SSE：实时事件与工作台刷新。

## 当前未完成的 V1.0 验收项

1. **六大领域实战能力**：Web、API、Cloud、APP、小程序、LLM 仍需逐领域补齐可执行能力、真实 Evidence、Coverage 与端到端验收；静态制品审查不能冒充动态实战能力。
2. **Agent Runtime**：继续完成多代 Parent / Child / Peer 恢复、并发压力、Worker 强杀 / 重启 / 网络分区下的长时恢复与取消竞态验收。
3. **Docker / Kali**：真实 Digest 固定 Kali 镜像、Docker 网络 / 代理 / 资源限制、运行健康检查、停止、清理和非共享 Tool 卸载 / 多版本升级恢复需要完整实测证据。
4. **Tool / Capability Catalog**：扩展真实可执行工具与 Capability 映射；每个工具必须具备清晰用途、参数 / 输出契约和 Agent 可读使用指导，不能仅登记名称或把工具清单变成固定扫描链。
5. **Skill / Memory**：用户 Skill ZIP 导入、审核、版本管理、隔离执行，以及完整 Memory 生命周期仍需完成。
6. **模型链路**：真实模型供应商下的路由、长流程预算、超时、重试、错误回退和上下文传递需要端到端验收。
7. **报告 / Web 工作台**：Markdown / HTML 报告取消与重试、浏览器完整业务链、SSE 断线续传、窄屏布局和实时交互仍需补齐。
8. **部署与最终安全审计**：目标 Linux 安装 / 升级 / 服务故障恢复及最后阶段的系统安全审计尚未完成。

## 开发与验收原则

- 先完成前后端业务功能，再集中进行最终系统自身安全审计。
- AI 是规划者、判断者和决策者；Agent 是能力执行者。不得把流程固化为扫描器，不得由规则或工具输出直接决定漏洞结论。
- 工具只需提供清单、用途、参数契约和执行方法；AI 根据目标和证据决定是否调用以及下一步做什么。
- IMPLEMENTED 表示代码存在；CI_VERIFIED 只表示指定 SHA 的指定自动化检查成功；两者都不等于真实部署验收或产品 VERIFIED。
- 不以 Fake Engine、Stub Model 或静态分析结果冒充真实 Docker、真实模型或六领域实战覆盖。
- 当前不能宣称 V1.0 最终完成。实施细节、阶段记录和证据索引见 docs/implementation/implementation-status.md。

## 本地开发

要求 Go 1.27.5、Node.js / npm 与 PostgreSQL 18。运行：

```bash
make check
make build
```

数据库结构通过独立命令显式升级，不会在 API 或 Worker 启动时静默修改：

```bash
GQ_DATABASE_URL='postgres://...' make migrate
```

Migration Runner 使用 PostgreSQL advisory lock、逐版本事务与 SHA-256 内容校验；已应用 Migration 不允许原地修改。

本地配置样例位于 configs/guiche.example.env。Linux systemd 部署说明、Worker / Executor 独立环境文件及 Socket 权限要求见 deploy/README.md。

## 安全边界

- 仅在明确、有效、当前项目和 Engagement 范围内执行。
- 所有工具执行必须通过 Tool Gateway 与 Policy Engine；Kali Executor 再做一次数据库授权核验。
- 普通 API / Worker / Agent / Python / Kali 容器不得持有 Docker Socket。
- R2 变更操作需逐项审批；R3 破坏性操作、DoS、暴力破解、凭据攻击和 OT / ICS 主动控制拒绝或保持不支持。
- 发现资产不自动等于授权资产；新目标必须重新核对授权范围。
- 不提交 API Key、密码、Token、私钥或其他 Secret。

## 发布验收状态

当前 CI Run #1540：Go checks、Python protocol tests、Web checks and real API browser E2E、PostgreSQL 18 migration and integrity tests 均成功。真实生产环境 Docker / Kali、六领域实战覆盖、真实模型供应商、多主机 Agent 故障恢复、浏览器完整业务链和目标 Linux 部署仍需分别提供可复核证据。
## Agent 与 Runtime 预算配置

Agent 与 Runtime 的执行预算由部署环境配置文件控制，不使用代码中的业务上限作为最终预算。可参考 `configs/guiche.example.env`，部署时将对应配置写入 API 与 Worker 使用的 systemd EnvironmentFile。

- `GQ_AGENT_MAX_*`：单个 Agent Task 的时长、决策轮数、工具/模型调用、重试、并发、输出、CPU、内存、磁盘和模型 Token 预算。
- `GQ_RUNTIME_MAX_*`：单个 Runtime Run 的总时长、模型/工具调用、Token、Agent 数量与委派深度、重规划、重试、并发和输出预算。
- `GQ_RUNTIME_PLANNING_*`：Planner 单次模型 Token 预留和输出 Token 上限。

配置在创建新的 Runtime Run / Task 时形成预算快照；修改配置不会追溯改变已经运行中的任务预算。子 Agent 的委派预算还必须受父 Agent 剩余预算约束。
