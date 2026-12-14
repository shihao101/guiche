# 鬼車 V1.0 研发任务台账

## P0：项目工程基线

| 任务编号 | 任务 | 状态 | 验收要点 |
|---|---|---|---|
| GQ-P00-BASE-001 | 建立仓库结构 | IMPLEMENTED | 目录职责清晰，无无意义空目录；待审查 |
| GQ-P00-BASE-002 | 建立代码规范 | IN_PROGRESS | Go / TS / Python 格式和静态检查 |
| GQ-P00-BASE-003 | 依赖与版本管理 | IN_PROGRESS | Go Toolchain、Node、依赖锁定 |
| GQ-P00-BASE-004 | CI 检查流水线 | IMPLEMENTED | Go、Python、Web、PostgreSQL 18 工作流；等待实际结果 |
| GQ-P00-BASE-005 | 研发台账与文档追踪 | IMPLEMENTED | 任务、依赖、决策、证据持续维护 |

## P1：基础设施和服务启动

| 任务编号 | 任务 | 状态 |
|---|---|---|
| GQ-P01-INFRA-001 | 统一配置中心 | IMPLEMENTED |
| GQ-P01-INFRA-002 | 服务生命周期管理 | IMPLEMENTED |
| GQ-P01-INFRA-003 | 结构化日志与 Trace | IN_PROGRESS |
| GQ-P01-INFRA-004 | 健康检查 | IMPLEMENTED |

## P2：领域模型与 PostgreSQL 18

| 任务编号 | 任务 | 状态 | 验收要点 |
|---|---|---|---|
| GQ-P02-DATA-001 | 核心领域数据库模型 | IMPLEMENTED | 已建 13 组 Migration；待 PG18 执行 |
| GQ-P02-DATA-002 | 认证 Repository 已实现；Workspace / Project 等业务 Repository 待实现 | IN_PROGRESS | pgx Repository、事务、项目隔离 |
| GQ-P02-DATA-003 | 版本化 Migration Runner | IMPLEMENTED | advisory lock、checksum、单迁移事务；待集成测试 |
| GQ-P02-DATA-004 | 活动事件与 Outbox 存储 | IMPLEMENTED | DDL 已建；待真实 Publisher / API |
| GQ-P02-DATA-005 | 项目不可变路径与删除记录 | IMPLEMENTED | 路径触发器及删除 Job DDL；删除执行流程未接通 |

## P3：身份认证与访问控制

| 任务编号 | 任务 | 状态 | 验收要点 |
|---|---|---|---|
| GQ-P03-AUTH-001 | Argon2id 密码哈希与 8 位最小密码策略 | IMPLEMENTED | 单元测试覆盖边界；等待 CI |
| GQ-P03-AUTH-002 | 图形验证码生成、PNG 持久化、一次性消费 | IMPLEMENTED | 独立图片端点、客户端绑定，等待 PostgreSQL 18 集成 |
| GQ-P03-AUTH-003 | 服务端 Session / CSRF Repository | IMPLEMENTED | 仅持久化 Token Hash；HTTP Cookie/CSRF 路由已写，等待集成验收 |
| GQ-P03-AUTH-004 | 首次管理员本地 CLI 初始化 | IMPLEMENTED | 无默认账号密码；需要 PostgreSQL 迁移完成 |
| GQ-P03-AUTH-005 | CAPTCHA、登录、会话恢复、登出 HTTP API | IMPLEMENTED | 路由、Cookie、CSRF 已写；等待真实 PG18 + 浏览器 E2E |

## P10：Policy Engine（先行实现核心门禁）

| 任务编号 | 任务 | 状态 | 验收要点 |
|---|---|---|---|
| GQ-P10-POLICY-001 | 四种统一决策类型与拒绝优先评估 | IMPLEMENTED | Go 纯逻辑和测试已写；待真实运行 |
| GQ-P10-POLICY-002 | Scope / Target 精确匹配 | IN_PROGRESS | 当前 exact asset-ref matching；域名/IP 规范化解析待实现 |
| GQ-P10-POLICY-003 | R2 单项审批与回滚核验 | IMPLEMENTED | 指纹绑定、审批状态、回滚验证；待持久化与原子消费 |
| GQ-P10-POLICY-004 | Policy Decision 审计持久化 | NOT_STARTED | Repository + API + Outbox |
| GQ-P10-POLICY-005 | Tool Gateway 唯一强制入口 | NOT_STARTED | 未通过前绝不开放真实工具执行 |

## 后续阶段
其余 P2～P15 子任务将在阶段开始前，从 05 号研发任务清单和对应详细规范继续拆分。任何未执行测试不计入 VERIFIED。


## 2026-12-14 追加研发记录：Skill Runtime 与 Agent 集成

### 本轮已提交（等待 CI #652+ 验证）

- [x] 新增 `internal/skillruntime` 内置 Skill Registry，使用 Go embed 加载仓库内 Skill 文档。
- [x] 为 7 份内置 Skill 增加严格 Front Matter：name、description、domain、capability、version。
- [x] Skill Front Matter 限定字段、名称、领域、Capability 和文档长度；拒绝未知字段、重复字段、无效 UTF-8 和缺失内容。
- [x] Skill 只能按 Agent Profile `allowed_skills` 白名单加载；跨领域 Skill、未知 Skill、重复 Skill 和超长上下文拒绝。
- [x] Task 未声明某 Skill 对应 Capability 时，不向模型注入该 Skill；不会因此扩大 Task Capability。
- [x] AgentTaskContext 读取 Profile 的 `allowed_skills`；Worker 仅向规划/分析模型请求注入白名单且匹配当前 Task Capability 的 Skill 文本。
- [x] 明确将 Skill 文本放在模型的任务上下文数据中；System Prompt 约束其不是授权、Evidence、可执行代码或 Policy 决策。
- [x] 生产 Worker 启动时校验并加载内置 Skill Registry；若 Profile 声明 Skill 但 Runtime 不可用则任务失败关闭。
- [x] Migration 000027 为七个 Agent Profile 配置领域 Skill 与 Evidence Analysis Skill allowlist。
- [x] 单元测试覆盖 Front Matter 校验、白名单、领域匹配、Capability 匹配、Prompt 注入边界；PG18 集成测试断言七个 Profile 均配置 Evidence Analysis Skill。

### 后续 P0/P1 优先任务

1. 通过 CI 验证 Skill Registry、Migration 000027、Worker 注入和 PG18 Agent Profile allowlist 测试；修复所有失败。
2. 增加运行时多轮计划：读取每轮新 Evidence 与 Tool 结果，模型基于未覆盖项提出下一轮计划；按 Profile 的 max_iterations、max_tool_calls、max_model_calls、时间/Token 预算硬限制；去重工具调用并验证 Stop Condition。
3. 补齐 Skill 动态导入/审核/版本/启停、Manifest 与 Schema 验证、项目级隔离和安全执行策略。当前实现仅覆盖仓库内置 Skill。
4. 补齐 Coverage 驱动的跨 Task 重新规划、Agent 生命周期、并发调度和租约恢复的 PostgreSQL 18 端到端测试。
5. 报告生成从上下文 Stub 改为实际 Artifact Renderer，并完成 Snapshot、HTML/PDF/DOCX 和下载鉴权。
6. 按六大领域逐项扩展能力，不得把静态文件解析标记成动态渗透测试通过。

### 仍需真实环境验证

- 构建正式 Kali 镜像、记录真实镜像 Digest 并在用户本地 Docker Daemon 启动专用 Executor。
- 真实 Provider 配置、模型请求、规划/分析/Judge 的端到端测试。
- 用户本地授权资产的真实网络验证由用户执行并保存证据。
