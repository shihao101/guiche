# 鬼車 V1.0 研发任务台账

## 研发分支快照（2026-12-15）

- 当前开发分支：`integration/v1.0-consolidated`；合并基线 main HEAD `fbf4b97`。本轮修改暂未合入 main。
- 当前分支 CI Run #978（提交 `38c5a91`）：Go checks、Python protocol tests、Web checks、PostgreSQL 18 migration/integrity 全部成功。Run 级 Coverage 自动再入队、报告快照/Worker/Markdown+HTML Artifact/下载已在 PG18 集成测试中通过。
- 当前分支包含 41 组 Migration；稳定 Coverage Key、历史上下文、动态 Agent、不可变 Snapshot、有界多轮决策均在分支上。
- V1.0 仍 NOT READY：Agent 多代恢复压力验收、六领域实战、真实 Docker/Kali、浏览器全流程 E2E 未完成。报告当前仅交付 Markdown/HTML。

## P0：项目工程基线

| 任务编号 | 任务 | 状态 | 验收要点 |
|---|---|---|---|
| GQ-P00-BASE-001 | 建立仓库结构 | IMPLEMENTED | 目录职责清晰，无无意义空目录；待审查 |
| GQ-P00-BASE-002 | 建立代码规范 | CI_VERIFIED | Go / TS / Python 格式和静态检查通过最新研发分支 CI Run #787 |
| GQ-P00-BASE-003 | 依赖与版本管理 | CI_VERIFIED | Go 模块、Node 锁文件与 CI 依赖解析通过最新 研发分支 CI Run #787 |
| GQ-P00-BASE-004 | CI 检查流水线 | CI_VERIFIED | Go、Python、Web、PostgreSQL 18 四个 Job 在最新 main CI Run #49343727407 全部成功 |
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
| GQ-P02-DATA-001 | 核心领域数据库模型 | CI_VERIFIED | 当前 30 组 Migration 在最新 main CI Run #49343727407 PostgreSQL 18 空 Schema 成功执行 |
| GQ-P02-DATA-002 | 认证、Workspace、Project、Runtime 等 Repository | CI_VERIFIED / IN_PROGRESS | 已有 Repository 与 PG18 集成测试；全生命周期 E2E 仍待验收 |
| GQ-P02-DATA-003 | 版本化 Migration Runner | CI_VERIFIED | advisory lock、checksum、事务和 30 组 PG18 Migration 集成测试在最新 main CI Run #49343727407 通过 |
| GQ-P02-DATA-004 | 活动事件与 Outbox 存储 | IMPLEMENTED | DDL 已建；待真实 Publisher / API |
| GQ-P02-DATA-005 | 项目不可变路径与删除记录 | IMPLEMENTED | 路径触发器及删除 Job DDL；删除执行流程未接通 |

## P3：身份认证与访问控制

| 任务编号 | 任务 | 状态 | 验收要点 |
|---|---|---|---|
| GQ-P03-AUTH-001 | Argon2id 密码哈希与 8 位最小密码策略 | CI_VERIFIED | 单元与 PostgreSQL 集成测试通过 历史 CI #666；浏览器 E2E 待做 |
| GQ-P03-AUTH-002 | 图形验证码生成、PNG 持久化、一次性消费 | CI_VERIFIED / IN_PROGRESS | 独立图片端点、客户端绑定和 PG18 集成测试通过；真实浏览器 E2E 待做 |
| GQ-P03-AUTH-003 | 服务端 Session / CSRF Repository | CI_VERIFIED / IN_PROGRESS | 仅持久化 Token Hash；PG18 集成通过；Cookie/CSRF 浏览器 E2E 待做 |
| GQ-P03-AUTH-004 | 首次管理员本地 CLI 初始化 | IMPLEMENTED | 无默认账号密码；需要 PostgreSQL 迁移完成 |
| GQ-P03-AUTH-005 | CAPTCHA、登录、会话恢复、登出 HTTP API | CI_VERIFIED / IN_PROGRESS | PG18 集成测试通过；完整浏览器 E2E 待做 |

## P10：Policy Engine（先行实现核心门禁）

| 任务编号 | 任务 | 状态 | 验收要点 |
|---|---|---|---|
| GQ-P10-POLICY-001 | 四种统一决策类型与拒绝优先评估 | IMPLEMENTED | Go 纯逻辑和测试已写；待真实运行 |
| GQ-P10-POLICY-002 | Scope / Target 精确匹配 | IN_PROGRESS | 固定 Kali R1 Executor 具有一次性 DNS IPv4 pinning 及解析 IP 的独立 INCLUDE/EXCLUDE 核验；其他工具类型的通用规范化策略仍需逐项验证 |
| GQ-P10-POLICY-003 | R2 单项审批与回滚核验 | IMPLEMENTED | 指纹绑定、审批状态、回滚验证；待持久化与原子消费 |
| GQ-P10-POLICY-004 | Policy Decision 审计持久化 | IN_PROGRESS | Policy Decision 持久化和 Tool Gateway 决策链已接入；Outbox/审计 E2E 待做 |
| GQ-P10-POLICY-005 | Tool Gateway 唯一强制入口 | IMPLEMENTED / IN_PROGRESS | 工具请求经授权、Scope、预算、Policy、映射与执行门禁；仍需完整绕过回归测试 |

## 后续阶段
其余 P2～P15 子任务将在阶段开始前，从 05 号研发任务清单和对应详细规范继续拆分。任何未执行测试不计入 VERIFIED。


## 2026-12-14 追加研发记录：Skill Runtime 与 Agent 集成

### 本轮已提交并通过 CI #666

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

1. CI #666 已验证 Skill Registry、Migration 000027、Worker 注入和 PG18 Agent Profile allowlist；仍需补充动态管理生命周期。
2. 增加运行时多轮计划：读取每轮新 Evidence 与 Tool 结果，模型基于未覆盖项提出下一轮计划；按 Profile 的 max_iterations、max_tool_calls、max_model_calls、时间/Token 预算硬限制；去重工具调用并验证 Stop Condition。
3. 补齐 Skill 动态导入/审核/版本/启停、Manifest 与 Schema 验证、项目级隔离和安全执行策略。当前实现仅覆盖仓库内置 Skill。
4. 补齐 Coverage 驱动的跨 Task 重新规划、Agent 生命周期、并发调度和租约恢复的 PostgreSQL 18 端到端测试。
5. 报告生成从上下文 Stub 改为实际 Artifact Renderer，并完成 Snapshot、Markdown/HTML 和下载鉴权。
6. 按六大领域逐项扩展能力，不得把静态文件解析标记成动态渗透测试通过。

### 仍需真实环境验证

- 构建正式 Kali 镜像、记录真实镜像 Digest 并在用户本地 Docker Daemon 启动专用 Executor。
- 真实 Provider 配置、模型请求、规划/分析/Judge 的端到端测试。
- 用户本地授权资产的真实网络验证由用户执行并保存证据。


## 2026-12-15 追加研发记录：Run 级 Coverage 自动重规划

### 已提交并通过 GitHub Actions Run #787
- [x] Task 终结后在 PostgreSQL 事务中锁定 Runtime Run 行，串行化“最后一个 Task”判定，避免并发完成导致 Run 永久不收敛。
- [x] 仅当当前 Run 全部 Task 进入终态时，查询该 Engagement 下当前 Run 范围内的全局 Coverage。
- [x] IN_PROGRESS / PLANNED / NOT_TESTED / NOT_ASSESSED 作为可继续审查的 Coverage；BLOCKED 保留阻塞原因，不会自动重试。
- [x] 有可继续项时原子消费 REPLAN_COUNT、写入已提交预算 Reservation、创建 RECEIVED 的 REPLAN Turn、将 Run 重新置为 QUEUED。
- [x] REPLAN 预算耗尽时 Run 进入 BUDGET_EXHAUSTED，保留 Coverage 缺口并明确记录原因；无可继续项时才成功结束，并保留 BLOCKED 统计。
- [x] Planner 保存第二版及后续 Plan 时复用待处理 REPLAN Turn，Turn 与 Plan Revision 保持同一 ID，不重复创建 Turn。
- [x] PG18 集成测试已覆盖 NOT_TESTED 触发重规划、BLOCKED 不触发盲重试、REPLAN_COUNT 台账、重新领取 Run、真实测试 Model Gateway 的 LLM Planner、Plan Revision 递增和 Turn 完成。
- [x] [GitHub Actions Run #787](https://github.com/shihao101/guiche/actions/runs/49424270298)：Go、Python、Web、PostgreSQL 18 四个 Job 全部成功；Commit `3b098a0`。

### 下一批最高优先级
1. 完成 Agent-to-Agent Parent/Child/Peer Delegation、Messaging、循环检测、深度/预算限制与恢复机制。
2. 完成 Outbox Publisher、SSE 断线续传与前端活动流 E2E。
3. 完成 Markdown/HTML 报告取消/重试与浏览器 E2E；PDF/DOCX 已从 V1.0 范围移除。
4. 六大领域逐个从静态审阅扩展到真实、可复验的能力与 Evidence。


## 2026-12-15 追加研发记录：报告生成与交付链路

### 已提交并通过 GitHub Actions Run #815
- [x] 新增报告 API：创建/列表/详情/版本/生成任务/Artifact 列表/下载，并复用项目 Session、CSRF 和权限检查。
- [x] 新增报告 Worker 并接入正式 Worker 进程；支持任务租约领取、快照生成、渲染、文件持久化和任务完成状态。
- [x] 使用 PostgreSQL REPEATABLE READ 生成项目数据快照，快照行由数据库触发器保护不可变。
- [x] Markdown 与 HTML 从同一 ReportDocument 渲染；未实现的 PDF/DOCX 明确拒绝，不生成伪文件。
- [x] Artifact 使用项目固定存储根目录、原子写入、SHA-256 校验、幂等重试和项目级下载授权。
- [x] 项目工作台新增报告管理 UI：创建、选择、生成进度、版本与 Artifact 下载。
- [x] 新增 PG18 集成测试，真实验证 Report → Job → Snapshot → Markdown/HTML Artifact → Download 与快照不可变性。
- [x] [GitHub Actions Run #815](https://github.com/shihao101/guiche/actions/runs/49429326192)：Go、Python、Web、PostgreSQL 18 四个 Job 全部成功；当前 HEAD `8809205`。

### 报告模块剩余工作
- [x] V1.0 报告范围限定为 Markdown/HTML；PDF/DOCX 不作为待完成项。
- [x] AI 辅助报告叙述、引用 Evidence / Finding / Coverage 的来源追溯（当前新增了受约束模型叙述、引用 ID 校验和模型调用预算；待最新 Actions 验收）。
- [ ] 任务取消、失败重试策略、租约过期恢复与并发竞争测试。
- [x] 浏览器端报告管理与下载 E2E（真实 API、Report Worker、Markdown/HTML 下载及来源追溯已通过 #1300 验收）。


## 2026-12-15 追加研发记录：Agent Resume Recovery 与报告格式收敛

### 本轮实现与验证
- [x] Agent Task 租约过期后创建新 Agent Run，并通过 `resumes_agent_run_id` 保留不可变前序谱系。
- [x] Agent Checkpoint 保存要求绑定当前 Worker / Lease Token / Lease Generation；旧租约写入被拒绝。
- [x] Agent Worker 恢复时重载 Checkpoint 中的 Evidence 引用、工具结果、工具运行 ID 和待处理委派 ID。
- [x] Agent 邮箱恢复支持读取前序 Agent Run 的消息，并以消息自身 Receiver Agent Run ID 完成 ACK。
- [x] 消息租约过期后可重新投递；Checkpoint 保持不可变。
- [x] 增加 PostgreSQL 18 集成断言，验证过期租约恢复和 Checkpoint 恢复。
- [x] 报告正式范围收敛为 Markdown / HTML：Go Renderer、Service 校验、PostgreSQL 格式约束、React 类型和 UI 提示统一；PDF / DOCX 请求被拒绝。
- [x] 报告格式数据库约束测试验证 PDF 不可写入 Job Formats 和 Artifact File Format。

### 后续必须完成
1. 验证多代 Agent Resume Lineage 下的 Parent / Child / Peer 发现、委派接受和消息发送/接收。
2. 增加 Agent 委派的并发、循环、深度预算、取消和长时间故障恢复集成测试。
3. 验证动态 Agent 子任务在真实多 Worker 调度下执行，并验证父 Agent 能够吸收子 Agent 的 Evidence-linked 结果。
4. 继续完成六大领域实战能力、真实 Docker/Kali 执行链路和浏览器端到端验收。

## 2026-12-15 追加研发记录：Runtime Run 管理与工作台导航

- [x] 新增项目级 Runtime Run 列表 API，使用与 GetRun 一致的项目读取权限检查，最多返回最近 100 项。
- [x] PG18 集成测试覆盖项目所有者可读取、非项目成员不可读取。
- [x] 新增 Runtime Run 管理 UI：列出运行状态和错误摘要，选择 Engagement 后可提交 AI 测试指令。
- [x] 运行列表从项目活动 SSE 当前游标之后接收更新，并串行合并刷新请求。
- [x] 工作台导航接通项目、资产、测试运行、Agent 活动、漏洞/证据/覆盖和报告页面。
- [x] 右侧项目快捷面板替换静态占位；未接入的工具/能力和系统管理入口明确显示待实现。
- [x] CI Run #978：Go、Python、Web、PostgreSQL 18 四个 Job 全部成功；提交 `38c5a91`。
- [x] 浏览器端登录到启动 Runtime Run、实时事件、Finding/Coverage 和 Markdown/HTML 报告下载的完整 E2E（真实 API + PostgreSQL + Worker）。

## 2026-12-15 追加研发记录：Runtime 执行可视化

- [x] 新增按 Project + Runtime Run 约束的执行快照 Repository Read Model。
- [x] 新增授权后的 Run Execution API；先执行 GetRun 项目读取权限检查，再读取计划/任务/Agent 图谱。
- [x] 展示 Plan Revision、计划推理摘要、Task 状态/目标/Capability/完成标准和 Agent 执行计数。
- [x] 展示 Agent Run、执行步骤、Model Invocation / Tool Run 引用、错误信息、Resume 父链及最新 Checkpoint。
- [x] 展示动态 Agent Delegation 父子关系、深度、状态和结果摘要。
- [x] Runtime Run 详情面板支持按项目活动 SSE 更新已展开的执行图谱。
- [x] PostgreSQL 18 集成测试覆盖真实 Plan / Task / Agent / Checkpoint 读取，并覆盖无 Checkpoint Agent 的空值处理。
- [ ] 增加 API 路由层权限与响应结构测试。
- [ ] 增加浏览器 E2E：启动 Run → Plan → Task → Agent Steps → Delegation / Checkpoint → 实时刷新。
- [ ] 后续扩展 Agent Message 时间线、Tool Run 详细输出、Evidence / Finding / Coverage 逐项关联视图。


## 2026-12-15 追加研发记录：Runtime 执行产物关联视图

- [x] Runtime Execution Snapshot 增加 Run 范围内 Tool Run 详情：工具名称/版本、Capability、目标、输入摘要、执行环境、状态、退出码、输出引用/哈希、耗时和时间戳。
- [x] 增加 Task-linked Evidence 快照，呈现来源、摘要、内容哈希、完整性和脱敏状态；不在执行图谱 API 中暴露 Evidence 原始文件内容。
- [x] 增加由本 Run Task Evidence 支撑的 Finding 快照及 Evidence ID 关系。
- [x] 增加 latest_task_id 指向本 Run Task 的 Coverage 快照，呈现状态、维度、阻塞原因和关联 Evidence。
- [x] 工作台新增工具执行、Evidence、Finding、Coverage 关联区及数量摘要。
- [x] PostgreSQL 18 集成测试扩展：验证真实 Tool Run 记录、Evidence、Finding-Evidence 关系和 Task Coverage 能从同一 Runtime Run 快照读取。
- [ ] 浏览器 E2E：验证上述关联区在真实登录、运行、SSE 刷新后正确更新。


## 2026-12-15 追加研发记录：Runtime 活动事件与 Outbox 发布

- [x] Runtime Task 完成/失败事件写入 agent_run_id，可从项目活动时间线回溯到具体 Agent Execution。
- [x] Tool Run 完成/失败事件与 Tool Run 状态转换在同一 PostgreSQL 事务内持久化；事件关联 agent_run_id / tool_run_id，并创建 Outbox 记录。
- [x] Evidence 保存与 EVIDENCE_CREATED 活动事件在同一事务提交；事件 detail 只含证据元数据、摘要引用和哈希，不包含证据原始文件内容。
- [x] Agent Task 完成时按真实持久化结果发出 FINDING_CANDIDATE_CREATED 与 COVERAGE_UPDATED 事件，并保留 Agent Run 关联。
- [x] 前端活动时间线修复初始 REST 回放与 SSE 并发造成的事件覆盖竞态：初始回放完成后再建立 EventSource，保留游标去重和浏览器自动重连。
- [x] 新增 PostgreSQL Outbox Publisher Worker：使用 FOR UPDATE SKIP LOCKED 领取待发布事件，通过 pg_notify('guiche_activity_events', payload) 发布，并在同一事务标记 PUBLISHED；过期 PUBLISHING 锁可回收，失败事务不会丢失待发布事件。
- [x] Outbox Worker 已接入正式 guiche-worker 进程，与 Orchestrator、Agent、Report Worker 一同启停。
- [ ] PostgreSQL 18 集成测试正在扩展，覆盖真实 NOTIFY 订阅、事件 payload、PUBLISHED 状态和过期锁恢复；以最新分支 HEAD 的 Actions 结果为准。
- [ ] 浏览器 E2E 验证 REST 初始回放、SSE 更新、断线重连、Outbox 通知和事件关联 UI。


## 2026-12-15 追加研发记录：Agent 并发委派预算与 SSE 自动续传修复

- [x] 修复 Agent Delegation 对 max_concurrency 只检查单个 Child 提案、未扣除同一 Parent Agent 已预留并发额度的问题。
- [x] 在 Parent Task / Budget 行锁保护的事务内，汇总 PROPOSED / ACCEPTED / QUEUED / RUNNING 委派的 max_concurrency 预留量；新提案只能使用剩余额度，避免多个 Child 提案分别通过而超卖并发预算。
- [x] PostgreSQL 18 集成测试将 Parent max_concurrency 限定为 1，验证第一个 Child 预留后第二个 Child 提案被 ErrAgentDelegationBudget 拒绝。
- [x] 修复 Web ProjectActivityTimeline 在收到 stream_error 后主动 close EventSource、导致浏览器自动 Last-Event-ID 重连被永久关闭的问题；现在保留 EventSource，由浏览器重连并从服务端 Last-Event-ID 游标续传。
- [ ] 新增并发竞争测试，验证两个同时到达的 Child 提案只有一个能获得最后一个并发预留。
- [ ] 最新 HEAD 的 Go / Web / PostgreSQL 18 Actions 验证；浏览器 E2E 仍待完成。


- [x] 项目活动时间线补齐 Agent Delegation 提案/接受、Agent Message 发送、Agent Checkpoint 保存事件的中文语义标签，避免核心协作事件以原始枚举名呈现。


## 2026-12-15 追加研发记录：Agent 委派幂等重试

- [x] 修复 Agent Delegation 幂等重试顺序：相同 delegation_key 的请求现在先读取原有委派与预算预留，再进行新增预算检查，避免第一次请求已经预留最后一个并发槽位后，重试请求反而被自己的预留额度拒绝。
- [x] PostgreSQL 18 集成测试覆盖相同委派提案重放后返回同一 Delegation ID，以及不同提案仍因并发额度耗尽而被拒绝。
- [ ] 最新 HEAD Go / PostgreSQL 18 CI 验证。


## 2026-12-15 追加研发记录：委派幂等顺序修复与多代谱系验收

- [x] PostgreSQL 18 Run #1034（提交 fc06d47）已验证 Parent max_concurrency=1 时第二个子委派因预算耗尽被拒绝；Go / Python / Web / PostgreSQL 18 四项成功。
- [x] 对 Run #1037 的 PostgreSQL 失败进行日志定位：相同委派重试测试暴露幂等查询虽然已添加，但插入位置仍在预算检查之后，导致原有并发预留先被扣除后，重试仍被拒绝。
- [x] 将 delegation_key 幂等查询移动到剩余资源预算检查之前；保留 Parent Agent / Task / Run 状态、Capability、Target 和祖先循环检查。
- [x] 扩展 PostgreSQL 18 集成测试：同一委派重放必须返回相同 Delegation ID；不同提案仍必须因并发额度耗尽被拒绝。
- [x] 扩展多代 Agent 委派集成测试：激活 Child Agent，创建第二代专家 Profile，验证 Grandchild Delegation 的 depth=2 与 parent_delegation_id 真实持久化。
- [ ] 最新 HEAD 的 Go / PostgreSQL 18 集成测试结果；Run #1037 的失败仅针对当时的幂等重试实现，修复已提交，待新运行验证。


- [x] 多代委派测试继续暴露 Retry Budget 语义问题：task.attempt_count 包含首次执行，不应将首次执行算作一次 Retry。剩余重试额度现按 max(0, attempt_count - 1) 扣减；深层 Agent 在 max_retries=0 且首次尝试时仍可合法委派，但真实重试会扣减额度。
- [ ] 最新 HEAD PostgreSQL 18 集成验证多代委派、幂等重放与 Retry Budget 边界。


- [x] 多代委派集成测试改为通过带租约校验的 markAgentRunRunning 激活 Child Agent，再验证第二代委派；测试不再依赖该专用测试动态 Profile 的额外动态输入元数据解析，因为本测试目标是持久化谱系与预算合同，而非动态 Profile 构造流程。
- [ ] 最新 PostgreSQL 18 集成测试验证修复后的多代委派链路。


## 2026-12-15 追加研发记录：Parent / Child / Peer 协作生命周期补齐

- [x] 新增 CancelAgentDelegation：同一 PostgreSQL 事务内取消目标委派及所有未完成后代委派、Child Tasks 和 Agent Runs。
- [x] 取消时释放所有后代 Agent 的 CONCURRENCY 预算预留，删除 Task Lease，并将后代 Agent 消息邮箱中的 PENDING / PROCESSING 消息置为 EXPIRED。
- [x] 取消事件写入 Runtime 活动流；重复取消幂等；已完成/失败/拒绝的终态委派不允许被改写为取消。
- [x] 修复 CompleteAgentDelegation 将 CANCELLED 错误映射成 FAILED 的状态转换。
- [x] Parent Agent 等待子委派时收到取消信号，会使用有界清理上下文级联取消未完成的专家执行，避免孤儿子任务。
- [x] 增加 PG18 集成测试：第二代 depth=2 / parent_delegation_id 谱系、两个并发子委派竞争最后一个 max_concurrency 槽位、同一邮箱消息的并发领取仅一个获胜、旧 lease_generation ACK 被拒绝、过期租约重投、最大投递次数耗尽转 FAILED、父委派级联取消及预算/租约/消息清理。
- [x] 新增委派祖先和消息重试领取查询索引。
- [ ] 最新 HEAD Go / Web / PostgreSQL 18 Actions 通过；真实多 worker 压力测试和浏览器 E2E 仍待执行。


## 2026-12-15 多实例 Worker 生命周期、浏览器 E2E 与 Capability Catalog

- [x] 新增 Migration 000033：worker_instances 持久化 Worker 类型、主机、PID、状态、心跳时间、租约过期时间、重启次数和最后错误。
- [x] 新增 Worker Registry：注册、心跳、状态迁移、历史实例查询；租约过期的 STARTING / HEALTHY / RESTARTING 实例会被读取为 STALE，仍允许有效心跳恢复。
- [x] 新增 Worker Supervisor：独立监督 Orchestrator / Agent / Report / Activity Outbox；捕获 panic 和意外退出，使用 1 秒起步、最多 30 秒的指数退避重启；心跳丢失会标记 FAILED 并让进程管理器重启；SIGTERM/SIGINT 记录 STOPPING → STOPPED。
- [x] Worker 进程四个子组件全部接入实例登记和监督，Worker ID 由每次进程启动生成的唯一 UUID 派生，支持多进程/多主机并行登记。
- [x] 新增 PG18 集成测试：两个不同主机 Worker 实例注册、健康心跳、租约过期 STALE、心跳恢复、RESTARTING 计数、STOPPED 状态。
- [x] 新增 Supervisor 单元测试：瞬时错误重启、panic 恢复、心跳丢失终止、优雅停止。
- [x] 新增受平台模型管理权限保护的 Worker Registry API 和系统管理 UI；展示健康、重启、失败、停止、STALE，10 秒刷新。
- [x] 新增 Tool Capability Catalog API / UI：读取持久化 Capability、Tool Version、效果/风险等级、Tool 映射和当前 API 实例 Handler 注册状态；支持搜索过滤。
- [x] 新增 Capability Catalog PG18 集成断言，检查 API Schema Review 能力与内置 Handler 的真实映射。
- [x] 新增 Playwright Chromium 浏览器 E2E：登录、一次性 CAPTCHA 失败刷新、登录后导航、主题切换、工作区入口、Capability 搜索与 Handler 状态、Worker 健康/STALE 展示和退出登录。
- [x] CI Run #1079（提交 `1f91f18c961a573d0904b5bd15d4ec5fb70d59a7`）Go、Python、Web（含 Chromium E2E）、PostgreSQL 18 四个 Job 全部通过。
- [x] Capability Catalog 查询别名修复提交 `b24e1391e4ad1b3cae3b43da8ea5c54fd00ec3df` 与 PG18 Capability → Tool Version → Handler 映射断言由 Run #1126（提交 `2d2c79cfdc0e08df3f8085af0ed838ceb0d44355`）验证通过；Go / Python / Web（Playwright）/ PostgreSQL 18 四个 Job 全部成功。
- [ ] 多主机长时间负载、真实进程 kill -9 / 网络分区 / PostgreSQL failover 故障注入尚未完成；当前 PG 测试验证了登记租约恢复和既有 Runtime Run / Task Lease fencing，不等于生产容量测试。
- [ ] 浏览器 E2E 目前对 HTTP API 使用 Playwright route mock；尚未完成浏览器通过真实 API + PostgreSQL + 真实登录/授权数据的端到端系统验收。


## 2026-12-15 追加研发记录：多主机 Worker 故障注入、真实 API E2E、Skill / Tool 管理

### 本阶段实现
- [x] Migration 000034 为 Skill Version 增加 BYTEA 内容存储和 20 KiB 数据库约束；历史 Migration 不修改。
- [x] 新增 PostgreSQL Skill Admin：严格复用 Skill Runtime Front Matter / Domain / Capability / UTF-8 / 大小校验，导入内容以 SHA-256 标识并保存不可变版本。
- [x] 用户导入 Skill 默认 DISABLED；平台管理员可在 CSRF + RBAC 校验后启用/停用。Skill 指导仍受 Agent Profile allowlist、Task Capability 与 Tool Gateway 约束。
- [x] 新增 Skill 管理 API 与 Web UI：导入、校验、版本元数据、内容哈希、启停。
- [x] 新增 Tool Inventory API / UI：读取 Tool、OCI Image Reference / Digest、Tool Version、Effect / Risk；支持 Tool 启停和 Tool Version ACTIVE / DISABLED / RETIRED 生命周期操作。
- [x] Tool Version 激活在 PostgreSQL 事务中退役同一 Tool 的旧活动版本，并锁定 Tool 父行串行化版本切换。
- [x] 增加 PostgreSQL 18 Skill 导入/重复冲突/非法文档/启停集成测试，以及 Tool Inventory / Tool Version 状态转换集成测试。
- [x] 增加多主机 Worker 故障注入：模拟一台主机进程无 graceful stop 后租约过期，验证另一台实例保持 HEALTHY、故障实例 STALE、新进程以新 ID 恢复；并通过 PostgreSQL-backed Supervisor 注入 Worker loop crash，验证 RESTARTING、restart_count 和 graceful STOPPED。
- [x] 增加测试环境专用 CAPTCHA 固定答案开关，仅在 GQ_ENV=test 时由 API 读取 GQ_TEST_CAPTCHA_ANSWER；测试仍使用真实 CAPTCHA challenge / image / one-time consumption / PostgreSQL Session。
- [x] Playwright Web Job 增加 PostgreSQL 18、Migration、受限测试管理员初始化和真实 Go API 服务；Vite 将浏览器 API 请求代理至真实 Go API。
- [x] 增加真实浏览器登录、真实数据库 Skill 导入/启停、Tool/Capability 目录读取、真实登出 E2E。原有 Mock UI 测试保留用于前端错误态与交互覆盖。

### 明确验收边界
- “多主机故障注入”覆盖 PostgreSQL 租约过期、存活 Peer、替换进程和 Supervisor loop crash；尚不等同于真实云主机 kill -9、网络分区、PostgreSQL 主备切换或跨机房长期压测。
- 真实 API E2E 使用独立 PostgreSQL 18 与真实 Go API；测试 CAPTCHA 固定答案只用于 GQ_ENV=test，生产/开发默认仍生成随机 CAPTCHA。
- Tool 管理目前覆盖数据库 Tool 开关和已登记版本状态；尚未接通从镜像仓库拉取、签名验证、Kali 节点安装、Digest 运行态探测和回滚的完整 Executor 安装流水线。
- Skill 当前支持全局用户导入和启停；项目级 Skill Binding、版本升级/回滚、审核工作流与 Agent Runtime 动态热加载仍待实现。
- 本阶段没有进行最终安全加固；安全审计仍留在最后阶段。

### Skill Runtime 接通补充
- 用户导入的 ACTIVE Skill Version 现在由 Agent Worker 在每个 Task 开始前从 PostgreSQL 刷新，不需要重启 Worker 才能看到启停/版本切换。
- Skill 文档仍必须同时满足 Agent Profile 的领域、Skill allowlist 和 Profile 请求的 Capability；Task 没有声明该 Capability 时不会注入 Skill。
- Skill 被停用后，Runtime 会从活动 Skill 集合移除它；若 Profile 仍保留该名称，只跳过指导文本，不因此使 Task 失败。
- 管理 API 支持基础 Agent Profile Skill allowlist 查看/编辑，校验最多 8 项、Skill 状态、领域匹配和 Profile Capability 匹配；项目级动态 Profile 继承基础 Profile。
- Skill 版本升级后自动切换为当前版本并禁用；回滚也会禁用，必须重新人工启用。

## 2026-12-15 Tool Version 历史管理补齐

- [x] 新增受管理权限保护的 `GET /api/v1/admin/tools/{toolID}/versions`，返回单个 Tool 的完整不可变版本元数据历史；未知 Tool 返回 404。
- [x] Tool 管理 UI 增加按 Tool 展开版本历史，可查看版本状态、OCI 引用/Digest、风险/效果分类，并对历史版本执行激活、停用、退役。
- [x] Tool Version 状态变更后清除对应历史缓存并重新读取，避免 UI 保留过期状态。
- [x] PostgreSQL 18 集成测试断言当前版本包含在完整历史列表；真实 Go API Playwright E2E 展开版本历史并检查渲染。
- [ ] 本次新增提交的最新 HEAD Go / Web / PostgreSQL 18 Actions 结果待完成；本阶段不等同于 Tool 镜像下载、签名校验、Kali 安装、运行时健康探测和回滚流水线。



## 2026-12-15 Tool Healthcheck 与部署状态机语义修复

- [x] 将 Executor Tool Healthcheck 拆为独立的管理 IPC 操作，不再复用 Install。
- [x] Docker Engine 增加严格 Digest 的本地镜像检查；Healthcheck 不调用 EnsureImage，不触发镜像 Pull。
- [x] PostgreSQL Migration 000037 增加 HEALTHCHECKING 状态及独立 HEALTHCHECK_REQUESTED / SUCCEEDED / FAILED 事件。
- [x] API 部署服务以 Tool Version 行锁串行化 Healthcheck、Install 和 Uninstall；健康检查失败持久化 FAILED 和专属事件。
- [x] 修正过期操作回收时旧状态丢失的问题，避免卸载/健康检查超时被误记为安装失败。
- [x] Tool 管理页面识别服务端 INSTALLING / UNINSTALLING / HEALTHCHECKING，避免刷新页面后重复发起操作。
- [ ] GitHub Actions Go / PostgreSQL 18 / Web / 真实 Docker IPC 健康检查验收；以本阶段最新 HEAD 的工作流结果为准。


## 2026-12-15 Runtime Execution API 路由权限验收补强

- [x] 增加已登录用户读取 Run Execution Snapshot 的路由层测试，验证响应携带目标 Run ID。
- [x] 验证项目/Run 不可访问时返回 404，并且在 GetRun 权限检查通过前不会查询 Execution Snapshot。
- [x] 将 Migration 000037 纳入嵌入迁移数量和顺序校验。
- [x] 扩展过期 Tool 操作 PostgreSQL 测试，分别断言 UNINSTALL_FAILED 与 HEALTHCHECK_FAILED，不再只验证 FAILED 终态。
- [ ] 新增测试由最新 GitHub Actions 验证；浏览器端完整 Runtime Run 真实执行流程仍未完成。


- [x] Playwright 浏览器回归：服务端部署状态为 HEALTHCHECKING 时，Tool 管理页面显示健康检查中并禁用重复操作按钮。
- [x] 新增真实 API Runtime Run 浏览器 E2E：真实登录、授权校验、AI 计划、Agent 执行、只读 API Schema Tool、Evidence、独立 Finding Judge 与 Coverage。
- [ ] 新增 Runtime Run 浏览器闭环须通过 GitHub Actions 的真实 PostgreSQL/API/Worker Job 后才能验收；本测试使用仅 loopback 的确定性 Ollama，不访问真实目标。


## 2026-12-15 报告来源可追溯性补强

- [x] Markdown / HTML 报告展示稳定的 Finding ID、Coverage ID 和 Evidence ID。
- [x] 新增完整 Evidence 索引，包含来源、内容类型、SHA-256、完整性、脱敏状态和采集时间。
- [x] Finding 关联 Evidence 的 ID 与全局 Evidence 索引保持一致；不在报告中输出 Evidence 原始内容。
- [x] 报告渲染单测断言两种格式保留来源标识与证据哈希。
- [x] AI 辅助叙述、结构化来源引用校验和报告生成模型预算控制已实现：最多单次模型调用、75 秒超时、输入 48 KiB、输出上限 1600 token，Evidence ID 必须属于当前快照且完整性/脱敏有效；Finding 关联 Evidence 必须是真实关联。


## 2026-12-15 Activity Outbox PostgreSQL NOTIFY 实测补强

- [x] 增加 PG18 集成测试，使用独立 schema、真实 Project、监听连接和真实 Outbox Worker。
- [x] 验证 pg_notify 事务提交后实际收到通知，并断言 channel、event_id、project_id、sequence 和 event_type。
- [x] 验证 Outbox PUBLISHED 状态、attempts、lease lock 清理。
- [x] 验证超过一分钟的 PUBLISHING 过期锁可重新领取并成功发布。
- [x] 将 internal/activity 纳入 PostgreSQL 18 Integration Job。
- [x] 浏览器端真实 Outbox/SSE 断线续传完整流程：真实 Worker 写入 Outbox、故障代理中断 SSE、Last-Event-ID 重连、REST 回放及 UI 恢复均已验证。


- [x] Activity SSE 路由层 HTTP 测试覆盖有效 Session、Last-Event-ID 续传和事件序号单调推进；重连不会回放旧事件。
- [x] 端到端浏览器触发 Outbox 写入、EventSource 断线重连并验证 UI 自动恢复已通过 #1300。


## 2026-12-15 项目级 Skill 绑定与 Runtime 隔离

- [x] 复用 Migration 000005 已存在的 project_skill_bindings 表；Migration 000038 只增加 bound_by（user_accounts FK），不重复创建或删除既有表。
- [x] 新增 Project Skill 清单与绑定/解除绑定 Admin API。
- [x] Project API 读取要求 project.read，写入要求 project.manage；并保留平台 Skill 管理权限与 CSRF 门禁。
- [x] Admin 数据层再次校验 project.manage，避免仅依赖前端或 API 层权限判断。
- [x] Agent Worker 对用户管理 Skill 执行全局 ACTIVE、当前版本 VALID、项目绑定版本 VALID、Profile allowlist、Task Domain/Capability 五重过滤。
- [x] Project Binding 固定 skill_version_id；全局导入新版本不会静默改变已批准项目的指导文本，只有显式重新绑定才升级项目版本。
- [x] Skill Manager 从当前用户可访问的 Workspace/Project 列表中选择项目，不再要求手工粘贴 UUID。
- [x] Go HTTP 权限测试覆盖缺少平台权限与跨项目访问拒绝。
- [x] PostgreSQL 18 集成测试覆盖未绑定不注入、项目间隔离、Profile 过滤、全局停用优先级。
- [x] Playwright 覆盖项目选择、绑定、解除绑定，以及全局禁用 Skill 不可绑定。
- [x] Migration 000038、项目 Skill 版本固定、Project/Workspace 权限、Runtime 注入隔离和真实浏览器绑定流程均通过 #1300 Actions。


## 2026-12-15 Project-scoped Skill binding real browser coverage

- [x] Repair internal/skillruntime/admin.go from the clean parent revision and reapply Project binding logic without source concatenation.
- [x] Preserve layered authorization: platform Skill administration permission plus project.read/project.manage membership check; persistence also checks actor project.manage permission.
- [x] Seed a real PostgreSQL Project and globally ACTIVE user Skill for browser verification.
- [x] Add real API Playwright coverage for loading project Skill bindings and binding/unbinding a Skill through the browser.
- [x] Repaired Go source and project Skill binding implementation verified by #1300 Go and PostgreSQL 18 jobs; #1289 remains historical only.
- [x] PostgreSQL 18 project binding isolation, immutable version pinning and real API browser binding verified by #1300.
- [x] Corrected migration 000038 after PostgreSQL exposed the pre-existing project_skill_bindings table from migration 000005; up/down now add/remove only the binding actor column.

- [x] Fix direct-handler route test to populate the Go 1.22+ PathValue used by the project-scoped handler; verify through the next Go Actions run.


## 2026-12-15 Runtime AI Commander 真实浏览器闭环

- [x] 新增 CI 专用确定性 Ollama 协议服务，只监听 127.0.0.1，覆盖 Planner、Agent、Evidence Analyst、独立 Finding Judge。
- [x] 扩展 E2E seed：创建真实 Project、有效授权 Scope、READY Engagement、合成 OpenAPI Evidence、Ollama Provider 与 Model。
- [x] Web E2E Job 启动真实 Orchestrator / Agent / Report / Activity Outbox Worker，不再仅依赖 REST API Mock。
- [x] Playwright 通过真实 API 登录并提交 Runtime Run，检查 Plan Revision、Agent、api.schema_review Tool、Evidence、Finding Judge 结论与 Coverage。
- [x] 所有目标数据均为合成 fixture；Ollama 仅 loopback，API Schema Review 仅解析已上传 Evidence，不发起网络扫描。
- [x] 真实 Worker 运行链路、AI Planner/Agent/Tool/Evidence/Finding/Coverage 浏览器验收通过 #1300。

- [x] #1294 真实 Runtime E2E Job 已成功启动 Ollama、API 和四类 Worker；Go/Python/PostgreSQL 均通过。浏览器首轮失败仅为导航按钮严格匹配及 Worker 空状态断言与新启动环境不符，已改为校验四个健康 Worker 并使用唯一导航项定位；Runtime 真实浏览器流程等待下一轮 Actions 验收。


## 2026-12-15 Activity SSE browser reconnect verification

- [x] Add a real browser test that receives live Project Activity events while a second authenticated browser submits a Run through the real API.
- [x] Interrupt the first browser network after it receives an SSE event, verify EventSource reports reconnecting, then verify the reconnect carries Last-Event-ID.
- [x] Verify events committed while the browser was offline are replayed after reconnect and event sequence IDs are not duplicated.
- [x] Add a bounded delay to the loopback-only deterministic Ollama test service so the Worker produces observable events across the interruption window.
- [x] Full Activity SSE reconnect browser test passed in #1300, including real Outbox replay during the injected disconnect.

- [x] Runtime Run 与 Activity SSE 浏览器用例按文件内 serial 执行，避免 fullyParallel 配置下两个真实 Run 竞争同一项目；首个 Run 断言达到 SUCCEEDED/已完成后再启动 SSE 重连用例。


## 2026-12-15 Runtime repeated-assessment and Activity reconnect repairs

- [x] Root cause confirmed from #1296/#1297 real Worker logs: a subsequent Run on the same Engagement took over the stable Coverage item while the previous terminal state was retained; the result writer treated that valid cross-Run reassessment as a task failure.
- [x] Coverage upsert now preserves terminal status only when old and new Tasks belong to the same Runtime Run; a new Run reopens the stable Coverage item for reassessment and clears stale blocker metadata.
- [x] Coverage result persistence now locks by Engagement + stable test-case key, skips stale Tasks superseded by a newer Task, and treats repeated terminal results as idempotent rather than rolling back all Agent output.
- [x] BLOCKED, NOT_TESTED and NOT_ASSESSED are retryable/actionable after a fresh AI planning decision; IN_PROGRESS is handled separately.
- [x] Fix Memory PostgreSQL retrieval: bind the owner identity in the GLOBAL scope predicate and explicitly cast optional Task/Turn IDs to nullable UUIDs.
- [x] Add PostgreSQL 18 integration coverage for user-owned GLOBAL Memory visibility, cross-user isolation and Run-level retrieval with empty Task/Turn scopes.
- [x] Add PostgreSQL 18 assertions that same-Run replans preserve terminal Coverage, a distinct Run reopens it, and a late result from a superseded Task cannot overwrite the new owner.
- [x] Replace unreliable Chromium context.setOffline SSE test with a loopback-only fault proxy that cuts the stream after one event, records the automatic Last-Event-ID reconnect, delays upstream resume and verifies intervening REST events are replayed into the UI.
- [x] Coverage reassessment race, stale Task fencing and Memory owner/nullable UUID fixes verified by #1300 Go and PostgreSQL 18 jobs.


## 2026-12-15 Real browser route capture and report downloads

- [x] #1298 verified that the main Runtime browser flow now succeeds, Memory retrieval emits no warning, and PostgreSQL 18 / Go / Python jobs pass; the remaining SSE test failure was only that its interceptor was registered after the default workspace had already mounted EventSource.
- [x] Register the Activity proxy route before the first page navigation so the first EventSource connection and all reconnects are observed and fault-injected.
- [x] Add real browser report delivery coverage: create a Project Report, wait for the real Report Worker, download Markdown and HTML, and validate source-traceability content.
- [x] Corrected SSE interception and real Markdown/HTML report downloads verified by #1300 browser E2E.

- [x] #1299 SSE reconnect browser test passed end-to-end with the real loopback proxy; the only browser failure was a strict-mode ambiguity between duplicate Report navigation buttons. The navigation locator now selects the primary sidebar item; report download and final browser rerun remain pending.


## 2026-12-15 Evidence-constrained AI report narrative

- [x] Report Worker selects a text-capable model through Model Gateway and makes at most one bounded narrative request for each report generation attempt.
- [x] Narrative context contains only immutable snapshot metadata and Finding/Evidence/Coverage records; raw Evidence bodies are never sent to the model.
- [x] Require structured JSON executive summary, risk analysis and prioritized actions. Every claim must cite exact Finding, Evidence or Coverage IDs from this report snapshot.
- [x] Validate every cited ID; Evidence references must be integrity VALID and redaction NOT_REQUIRED/REDACTED; when a Finding is cited alongside Evidence, the Evidence must be explicitly linked to that Finding.
- [x] Reject malformed, oversized, uncited, unknown-ID, unlinked-Evidence or non-approved-Evidence output; rejected model text is not rendered.
- [x] Model unavailability, no source data or budget overflow falls back to static report with an explicit narrative status instead of blocking artifact delivery.
- [x] Model invocation ID and model identity are visible in the generated report artifact; actual invocation/usage is recorded by Model Gateway.
- [x] Unit tests cover valid citations, unknown IDs, unlinked Evidence, absent citations, bad integrity state and token bounds.
- [x] Real API/browser E2E asserts the generated Markdown and HTML contain the AI narrative and model provenance, using only the CI loopback deterministic Ollama server.
- [x] Evidence-constrained AI narrative, model provenance and Markdown/HTML downloads verified by #1300 browser E2E.


## 2026-12-15 Runtime Agent Message visibility

- [x] Expose persisted Agent-to-Agent messages in the Runtime execution detail timeline, including sender/receiver, type/status, correlation ID, delivery attempts, acknowledgement and error state.
- [x] Keep structured message content and trust classification collapsed by default and render them as escaped JSON text; do not interpret Agent-provided content as HTML or instructions.
- [ ] Add a deterministic real multi-Agent delegation fixture and assert at least one delivered/acknowledged Agent Message is visible in browser E2E.
- [x] Extend the execution snapshot with ordered full checkpoint history (while preserving latest_checkpoint compatibility) and display checkpoint number/type, turn/step, state hash and timestamp in the Runtime workspace; PG18 coverage now writes two immutable checkpoints and asserts ordering/latest selection (await CI).

- [x] Agent Message timeline and full Agent checkpoint history are now visible in Runtime detail; structured Agent content remains collapsed and safely rendered as text. PG18 now asserts persisted sender/receiver, correlation, ACK timestamp, structured content and trust classification in the execution snapshot, plus two ordered immutable checkpoints. Browser E2E checks the message and checkpoint sections are present.

- [ ] Verify Agent Message snapshot provenance and full checkpoint history additions in the current GitHub Actions run.

- [x] 修复 Activity SSE 故障代理的 TCP chunk/SSE frame 边界：代理只向浏览器转发第一个完整、带 ID 的 SSE frame 后立即断开，避免同一 TCP chunk 中后续 frame 被提前交付而导致 EventSource 的 Last-Event-ID 大于代理记录值；首次重连 ID 单独保留。下一轮 Actions 复验。


## Runtime HTTP execution snapshot route tests

- [x] Add direct HTTP route tests for unauthenticated access, inaccessible Run rejection before snapshot reads, and authorized response envelope.
- [x] Assert the route preserves Agent Message content/trust classification and ordered checkpoint history in the JSON response.
- [ ] Verify the new route tests through Go GitHub Actions.

- [x] 修复 Agent Message PG18 测试中重复短变量声明；复用同一执行快照变量，避免 integration build 编译失败。后续 Actions 复验。

- [x] 修复 Runtime execution route test 中 snapshot fixture 多余的复合字面量闭合括号；由 Go Actions 暴露，已在下一提交修正。

- [x] 复用现有 auth_routes_test.go 已有的 Runtime 路由 stub 时发现名称冲突；新增 snapshot 专用 stub 已改为唯一类型名，避免测试包重复声明。后续 Actions 复验。

- [x] 增加 Runtime Agent collaboration UI E2E fixture：浏览器登录、选择项目、加载执行快照，验证 Agent Message 的 sender/receiver、类型、结构化内容与 trust classification，以及两条有序 checkpoint 历史记录。该测试使用受控快照 fixture；后端真实 PG18 快照来源由 runtime 集成测试单独验证。待 Actions 验收。


## Bounded transient Model retry policy

- [x] Add persisted `tasks.next_attempt_at` with a queue index and make Task claims honor the schedule.
- [x] Retry only transient Model Gateway selection/plan/analysis transport failures; invalid model output, authorization, policy and evidence validation failures remain terminal.
- [x] Use the persisted Task `max_retries` budget with capped exponential backoff; failed Agent attempts are retained, lease/concurrency reservations are released, and the Runtime Run remains active while a retry is scheduled.
- [x] Expose the scheduled retry time in Runtime execution details.
- [x] Add Go unit coverage for the retryable error-code allowlist and PostgreSQL 18 coverage for two retries, Agent resume lineage, event records, delayed scheduling and terminal exhaustion (await Actions).

- [x] 修复 Agent Message/Checkpoint 浏览器 UI fixture 的 JSON 响应对象多余闭合括号；由 #1958 的 Playwright parser 捕获，已在下一提交修正。

- [x] 修复 PostgreSQL Retry Budget 集成测试的任务竞争：测试项目中原有 Run 仍有可领取任务，现将非目标 Run 的排队任务推迟到隔离窗口，确保 claim 验证针对本次 retry fixture。

- [x] Activity SSE 浏览器测试现在记录同一故障窗口内的全部 Last-Event-ID 重连请求，并验证至少一条重连精确续接被中断事件的 ID；故障代理按 SSE frame 而非 TCP chunk 截断。
- [x] Runtime Agent Message UI E2E 使用同步 DOM 导航触发，避免登录后 React 导航重建造成 Playwright locator 在 click 过程中 detach。
- [ ] 验证以上两项修复与 Retry Budget 完整流程的最新 HEAD Actions。

- [x] 调整 Activity SSE 真实浏览器故障注入顺序：先提交真实 Run 产生事件，再由代理截断首个完整事件帧，浏览器携带 Last-Event-ID 重连；代理在重连期间延迟 8 秒，让真实 Worker 持续写入可回放事件。
- [x] 修复 Agent Message/Checkpoint UI E2E 的 Engagement 路由 glob，使带查询参数的 API 请求也由 fixture 响应。
- [ ] 复验 SSE 断线重连与 Agent Message/Checkpoint UI E2E。

- [x] Activity SSE browser test now passes with deterministic frame-level disconnect, exact Last-Event-ID continuation, real Worker writes during the interruption, REST verification of missed rows and UI replay after reconnect (#8e2d9c5).
- [x] Runtime Message/Checkpoint UI fixture no longer depends on Engagement selector rendering; the component under test only requires the selected project and its Runtime Run list. Real API E2E continues to validate project/engagement-bound Run creation.
- [ ] Re-run browser UI fixture and verify all four Actions jobs on the new HEAD.


## Runtime Finding/Coverage Evidence cross-reference

- [x] Finding cards now expand the exact referenced Evidence titles, source types, IDs and SHA-256 hashes from the same Run snapshot.
- [x] Coverage cards resolve their Evidence ID to the same Evidence title/source/hash instead of leaving only opaque identifiers.
- [x] Extend the real API browser E2E to open Finding Evidence references and verify Coverage Evidence labels; await Actions.

- [x] 将 Agent Message/Checkpoint UI 快照 fixture 移入统一 mockBackend 路由分发，避免测试内新增 route 与全局 API catch-all 的优先级竞争；通过显式 fixture 开关只影响目标测试。
- [ ] 验证统一 mockBackend 的 Agent snapshot fixture 在浏览器中可加载 Run 和完整执行快照。

- [x] 将 Runtime mock fixture 路由匹配改为基于规范化 pathname 的项目 Run/Execution 路径模式，兼容尾部斜杠；测试额外确认 RuntimeRunManager 的“最近运行”区域已挂载。
- [ ] 验证 Runtime Agent Message/Checkpoint mock UI 测试在统一 mockBackend 中成功读取 Run 列表与执行快照。

- [x] 为 Agent snapshot mock route 增加明确的 intercepted Run/Execution 日志，定位最近运行列表未加载的真实请求路径与 fixture 命中情况。

- [x] 修正 Runtime Message/Checkpoint UI 测试的导航入口：`Agent 运行` 映射 Activity Timeline，RuntimeRunManager 实际挂载在 `测试任务` 页面；测试改为进入正确页面后选择项目。
## 2026-12-15 Tool deployment operation fencing

- [x] Add a monotonic `operation_generation` to every Tool deployment record; installation, upgrade, healthcheck and uninstall each advance the generation before contacting the isolated Executor.
- [x] Stale-operation reconciliation advances the generation before marking the abandoned transition FAILED, fencing any delayed Executor response from the expired operation.
- [x] Completion transactions update status and append terminal events only when the operation generation still matches; superseded completions return a conflict instead of overwriting newer lifecycle state.
- [x] Add PostgreSQL 18 integration coverage for an abandoned install, stale reconciliation, a replacement install and the late first completion; assert the replacement remains INSTALLED and event history is consistent.
- [x] Add Migration 000040 and update migration-count assertions and deployment API conflict mapping.
- [ ] Verify Go, PostgreSQL 18 and Web jobs on the latest branch HEAD; no local build or test was run by request.


## 2026-12-15 Cloud configuration review coverage expansion

- [x] Extend static cloud configuration review beyond generic IAM wildcard and public-network checks to identify GCP-style `allUsers` / `allAuthenticatedUsers`, broad privileged roles, AWS AdministratorAccess/PowerUserAccess role ARNs, Kubernetes wildcard verbs and cluster-admin bindings, privileged containers and host-network settings.
- [x] Add synthetic self-generated regression fixtures for public identities, privileged cloud role assignments and Kubernetes container/RBAC settings.
- [ ] Verify Go checks and PostgreSQL 18 / Web jobs on the latest branch HEAD.


## 2026-12-15 Runtime collaboration UI regression coverage

- [x] Expand the Runtime workspace browser fixture from an isolated Agent Message into a completed Parent/Child delegation with explicit parent/child Agent Run and Task references.
- [x] Link the persisted-message fixture to that delegation and assert sender/receiver profiles, ACKNOWLEDGED status, delivery attempts, acknowledgement timestamp, trust classification and delegation association are rendered.
- [x] Assert the completed delegation objective and result summary are visible in the same Runtime execution detail.
- [ ] Keep the DB-backed multi-Agent worker/delegation-to-browser E2E as a separate acceptance item; the UI fixture is deterministic presentation coverage, not proof of live browser-to-database orchestration.


## 2026-12-15 Azure cloud configuration review coverage

- [x] Recognize Azure built-in Owner, Contributor and User Access Administrator role-definition IDs in static role-assignment review.
- [x] Add a synthetic Azure Owner role assignment regression fixture; retain the existing AWS IAM and GCP public-principal checks.
- [ ] Verify Go checks and the full PostgreSQL 18 / Web Actions matrix on the latest code HEAD.


## 2026-12-15 DB-backed multi-Agent browser E2E expansion

- [x] Add a dedicated API_EVIDENCE_REVIEWER profile whose capability allowlist is limited to `api.schema_review`, matching the parent's immutable Task-scoped capability set so delegation cannot broaden the parent's authority.
- [x] Extend the loopback-only deterministic Ollama fixture to have the parent Agent independently invoke the approved API schema capability, delegate a second review to API_EVIDENCE_REVIEWER, and have the child Agent invoke the same bounded read-only capability.
- [x] Child Agent sends an Evidence-reference-only RESULT_READY message to its related parent; parent receives and acknowledges it through the PostgreSQL mailbox.
- [x] Extend the real API + PostgreSQL + Worker Playwright flow to assert completed delegation, child Agent Run, delivered RESULT_READY message and ACKNOWLEDGED state.
- [ ] Verify migration, Go, Web/browser E2E and PostgreSQL 18 jobs on the new HEAD. This fixture uses only synthetic OpenAPI Evidence and never contacts a live target.

## 2026-12-15 Web HTTPS/TLS posture evidence expansion

- [x] Extend the existing exact-target HTTPS metadata request to capture negotiated TLS protocol and cipher suite plus bounded leaf-certificate metadata (subject, issuer, validity, signature/public-key algorithms and SANs).
- [x] Emit distinct evidence observations for legacy TLS, unverified chain state, certificate validity failures and weak signature/public-key parameters; keep them as observations for the LLM Judge rather than final vulnerability verdicts.
- [x] Avoid exporting raw certificates/private keys/full chains and preserve the existing single-request, no-redirect, exact-authorized-origin behavior.
- [x] Add deterministic synthetic tests for legacy TLS, expired certificates, weak signatures and weak RSA keys.
- [ ] Verify Go, Web/browser and PostgreSQL 18 Actions jobs on the latest HEAD; no local build or test was run by request.

## 2026-12-15 Kali TCP profile expansion

- [x] Expose a default `tcp-top100` and a broader bounded `tcp-top1000` profile for the existing digest-pinned Kali Nmap tool.
- [x] Allow AI selection only through a strict profile enum; do not accept model-authored executables, flags, port expressions or arbitrary commands.
- [x] Preserve exact authorized single-host scope, DNS pinning, exclusion checks, bounded retries and fixed host timeouts.
- [x] Add handler and Manager tests for valid profile propagation and rejection of unreviewed profile values.
- [ ] Verify Go, PostgreSQL 18 and real API/browser E2E Actions on the latest HEAD; no local build or tests were run by request.

## 2026-12-15 Web TCP fingerprint Skill integration

- [x] Add built-in `web-tcp-service-fingerprint` Skill with bounded profile selection and strict target/evidence/safety guidance.
- [x] Inject the Skill only when WEB Specialist is allowlisted for `web.tcp_service_fingerprint`.
- [x] Add reversible Migration 000042 to update only the Web profile's Skill allowlist.
- [x] Update embedded Skill and migration-count tests plus PostgreSQL integration assertion.
- [ ] Verify all Go, PostgreSQL 18 and real API/browser E2E Actions on latest HEAD; no local build/tests were run by request.

## 2026-12-15 Mobile package XML metadata expansion

- [x] Parse bounded plaintext AndroidManifest.xml metadata for debuggable, cleartext, exported components and sensitive permission declarations.
- [x] Parse Android network_security_config.xml for cleartext and user-CA trust observations.
- [x] Parse XML iOS Info.plist ATS booleans for arbitrary-load exceptions.
- [x] Bound each metadata archive member to 1 MiB and preserve explicit binary-format/dynamic-testing limitations.
- [x] Add Android and iOS synthetic archive regression tests.
- [ ] Verify Go and PostgreSQL 18 Actions on latest HEAD; local build/tests were not run by request.

## 2026-12-15 Multi-Agent Coverage ownership persistence fix

- [x] Carry immutable parent Task lineage into Agent Task context and model analysis payload.
- [x] Restrict Engagement Coverage updates to top-level planned Tasks; delegated children cannot create or update parent Coverage records.
- [x] Omit parent Coverage cases from child Agent analysis context and explicitly instruct the model to return no child coverage_updates.
- [x] Add defense-in-depth rejection in Agent output validation and PostgreSQL result persistence.
- [x] Update real API E2E model fixture and add parent/child Coverage ownership unit tests.
- [ ] Verify Go, PostgreSQL 18 and real API/browser E2E on latest HEAD; no local build/tests were run by request.

## 2026-12-15 Engagement Finding deduplication and parent/child evidence merge

- [x] Add reversible Migration 000043 with Engagement-scoped Finding fingerprint and unique index.
- [x] Canonicalize target asset ordering and finding title whitespace in fingerprint generation.
- [x] Merge historical duplicate Finding Evidence links into the canonical record and retain auditable DUPLICATE rows with rollback metadata.
- [x] Upsert concurrent parent/child Agent candidate findings to one canonical Finding while linking all supporting Evidence.
- [x] Extend PostgreSQL migration integration checks and real API browser E2E to require exactly one Finding card.
- [ ] Verify Go, PostgreSQL 18 and real API/browser E2E on latest HEAD; local build/tests were not run by request.

## 2026-12-15 API / Mini-program / LLM static review depth expansion

- [x] Inspect OpenAPI 3 and Swagger 2 security definitions, query-string API keys, Basic auth, legacy OAuth grants, undefined security references and plaintext HTTP server declarations.
- [x] Merge mini-program app.json, project.config.json and project.private.config.json; inspect URL validation, debug/isolation settings and privacy-sensitive permission declarations.
- [x] Bound mini-program ZIP JSON members and preserve the limitation that production platform-side domain allowlists are not present in uploaded project files.
- [x] Detect partial wildcard tool permissions in LLM configuration.
- [x] Add deterministic tests for Swagger/OpenAPI, mini-program archive config and partial wildcard permissions.
- [ ] Verify Go, PostgreSQL 18 and real API/browser E2E Actions on latest HEAD; local build/tests were not run by request.

## 2026-12-16 API / Cloud YAML and mobile archive limits

- [x] Support bounded JSON/YAML OpenAPI and Swagger parsing with deterministic path and security scheme ordering.
- [x] Support bounded multi-document Cloud/Kubernetes YAML and additional role-binding/container posture observations.
- [x] Cap APK/IPA matching metadata extraction at 16 entries and 4 MiB aggregate uncompressed bytes; report skipped metadata.
- [x] Add synthetic regression tests for YAML schemas, Kubernetes manifests and archive read limits.
- [ ] Verify latest Go checks and database/browser regression Actions; no local builds/tests were run by request.

## 2026-12-16 Mini-program source evidence static review

- [x] Analyze bounded JS/WXML/WXSS source files in mini-program ZIP packages for dynamic code, credential-like literals, HTML sinks, debugger, HTTP URLs, WebView and wx.request patterns.
- [x] Never return source excerpts or credential-like values; emit only path, pattern category and match count.
- [x] Enforce 200-file, 1 MiB-per-file and 5 MiB aggregate source read budgets, with skipped file counts.
- [x] Fix Cloud YAML subject principal detection and route all Android network security config reads through the aggregate mobile metadata budget.
- [ ] Verify Go and PostgreSQL/browser Actions on latest HEAD; local builds/tests were not run by request.

## 2026-12-16 LLM application configuration review depth expansion

- [x] Parse bounded single-document JSON/YAML LLM application configuration.
- [x] Identify broad shell/exec, Python/code interpreter, file-write, SQL/database, HTTP, browser and computer-control tool surfaces.
- [x] Flag missing explicit untrusted-input boundaries and configuration-declared HTTP endpoints as observations only.
- [x] Redact API keys, client secrets, passwords, access/refresh tokens, Bearer tokens, URL query credentials and PEM private-key blocks before emitting prompt excerpts.
- [x] Mark supplied prompt text as untrusted configuration data and add synthetic regression tests.
- [ ] Verify latest Go, PostgreSQL 18 and real API/browser Actions; no local build/tests were run by request.

## 2026-12-16 LLM configuration redaction and Cloud IAM action review

- [x] Verify LLM configuration YAML/tool-surface/prompt-redaction phase with full Actions matrix (run `49674401240`: Go, Python, PostgreSQL 18 and real API/browser all successful).
- [x] Detect cross-cloud IAM identity mutation/escalation actions, secret/decryption reads and storage policy/write actions.
- [x] Add synthetic AWS IAM action-family regression coverage and extend Cloud Skill review guidance.
- [ ] Verify latest Cloud IAM action changes on latest HEAD Actions; local builds/tests were not run by request.

## 2026-12-16 Web well-known passive resource review

- [x] Add a Web Specialist capability for one fixed `security.txt`, `robots.txt` or `sitemap.xml` HTTPS GET per invocation.
- [x] Deny arbitrary paths, URL/API_ENDPOINT targets, redirects, crawling, credentials, query parameters and target expansion.
- [x] Retain only bounded metadata, response hash and resource structure counts; omit contact values, robots path values and sitemap URLs.
- [x] Add reversible Migration 000045, Tool Registry registration, Skill allowlist, PostgreSQL registration assertion and handler tests.
- [ ] Verify Go, PostgreSQL 18 and real API/browser Actions on latest HEAD; local builds/tests were not run by request.

## 2026-12-16 追加研发记录：API 单端点动态观察与 Android Manifest 语义解析

- [x] 增加 `api.safe_endpoint_probe`，单次无凭据 HTTPS GET，目标必须是 Task 内的精确 API_ENDPOINT 且由 Tool Gateway 校验 Task target 与 INCLUDE/EXCLUDE 授权 Scope。
- [x] 限制无认证、无 Cookie、无查询参数、无请求体、无自定义方法、无重定向、无路由枚举；响应只保存有界元数据、JSON 顶层键和哈希，不保存敏感响应值。
- [x] 新增 Tool / Tool Version / Capability / Agent Profile Skill 绑定 Migration 000044 及 Down Migration。
- [x] 新增 API Safe Endpoint Probe Skill 与单元测试；PG18 集成测试覆盖 Capability、Profile allowlist 和 Tool Mapping。
- [x] APK Binary XML Manifest 解码与权限/组件语义检查；新增 Android binary parser 依赖锁定。
- [ ] 最新 Go、Python、PostgreSQL 18、Web + 真实 API Browser E2E 仍以 Run #49681101191 为准；上一轮 Web 启动失败的 go.sum 缺项已修复，禁止将尚未完成的 Run 标记为通过。
- [ ] API 动态验证仍限单端点、单次匿名 GET；认证态、授权矩阵、业务流程和参数级验证需独立能力与显式授权设计，不能由本能力冒充完成。

## 2026-12-16 追加研发记录：移动 Manifest 元数据与跨类型 Scope 排除

- [x] Android Binary XML 与普通 XML Manifest 统一提取包名、版本、SDK、组件、导出数量、权限数量和安全开关。
- [x] API probe 输出对响应体、JSON key、响应头字段做边界限制，明确 public-routable HTTPS 网络边界。
- [x] Tool Gateway 排除逻辑支持 DOMAIN/SUBDOMAIN ↔ URL/API_ENDPOINT、URL 路径前缀及 IP ↔ CIDR 的重叠判断。
- [x] 新增跨类型 Scope 排除回归测试。
- [ ] 等待最新 HEAD GitHub Actions：Go、Python、PostgreSQL 18、Web/真实 API Browser E2E；不以本地未运行的测试作为通过证据。


## 2026-12-16 追加研发记录：API Endpoint 响应结构化元数据

- [x] API Safe Endpoint Probe 在既有单个、精确授权 HTTPS GET 约束下，新增 JSON 响应结构摘要：字段路径、JSON 类型、对象键名、数组元素数量与采样数量。
- [x] 结构摘要不保存 JSON 字段值、Cookie 值或原始响应体；响应体仍受 256 KiB 上限约束。
- [x] 结构遍历受 128 节点、5 层深度、每对象 32 个键、每数组 3 个样本的固定预算限制；超限显式报告省略数量或深度限制。
- [x] 非 JSON 与截断响应分别标记结构不可用原因；不将部分 JSON 伪装成完整结构。
- [x] 新增单元测试覆盖敏感响应值不泄露、嵌套路径/类型提取、数组采样、无效 JSON、深度与节点预算。
- [ ] 本次仅进行源码级静态审查；未执行本地构建或本地测试。待 API 能力阶段收敛后统一运行 GitHub Actions，并依据实际 Job 结果更新验证状态。


## 2026-12-16 追加研发记录：API JSON 元数据确定性与路径消歧

- [x] JSON 顶层字段清单先按原始键名排序，再固定截取前 100 项，避免 Go map 迭代顺序导致不同执行产生不稳定的字段样本。
- [x] 将顶层键数量限制前移到截取阶段，避免先收集并保存全部字段再裁剪。
- [x] JSON 结构路径对普通标识符使用点号，对包含点、斜杠、空格等特殊字符的键使用 JSON 字符串括号表示，避免字段路径歧义。
- [x] 新增确定性排序/100 项边界和特殊字段名路径回归测试。
- [x] 更新 API Safe Endpoint Probe Skill，向 API Specialist 解释路径格式和顶层字段采样规则。
- [ ] 仅完成源码静态审查；本地构建/测试按要求未运行，等待下一次统一 GitHub Actions 四 Job 验证。


## 2026-12-16 追加研发记录：AI Planner 可执行 Capability / Tool 清单

- [x] 扩展 Planning Capability 描述，将当前活动 Tool key、Tool category 和活动 Tool version 与 Capability 一并提供给 AI Planner。
- [x] Capability 与多个 Tool 映射时，按活动版本创建时间及 Tool key 确定性选择一个当前实现，避免 SQL DISTINCT 产生重复 Capability 或不稳定映射。
- [x] Planner 指令明确：Capability 清单是可执行实现库存，不代表任意命令权限；应按 Task 域和目标选择能力，不混用无关领域能力。
- [x] 新增纯逻辑测试，验证 Planner 模型上下文确实收到 Capability 对应 Tool 信息及领域选择指导。
- [ ] 等待 PostgreSQL 18 / Go / Web / Python Actions 验证；本地构建和测试按要求未执行。


## 2026-12-16 追加研发记录：父子 Agent 委派结果与 Evidence 回传

- [x] 委派等待期间，如果父 Agent 请求的委派 ID 不再出现在权威父级委派列表中，立即返回状态错误，避免 Worker 无界轮询直至 Task 超时。
- [x] 从已完成子 Agent 的持久化委派摘要中提取 Evidence ID；不复制、不信任摘要中的 Evidence 内容。
- [x] 父 Agent 在正常委派完成后，从 Evidence Store 按项目重新读取子 Agent Evidence，并加入后续 Planner/Analysis 可见的 Evidence 上下文。
- [x] 恢复执行时同时处理仍在运行和已提前完成的子 Agent；即使没有待等待的子 Agent，也会恢复已完成委派的 Evidence。
- [x] 增加缺失委派 ID、Evidence ID 去重及异常摘要结构回归测试。
- [x] 修复 Planner system prompt 对 Capability / Tool 实现库存及领域选择原则的指导缺失；此前 Run #1548/#1549 暴露的测试失败已在后续提交中修正。
- [ ] 以最新分支 HEAD 的 GitHub Actions 为准，确认 Go、Python、PostgreSQL 18 和 Web/真实 API Browser E2E 完整矩阵；本地构建/测试未执行。

## 2026-12-16 追加研发记录：Agent 协作交付、委派恢复与结果归并

- Agent inbox 消息仅在当前决策轮的计划处理、Capability 执行和委派结果收集完成后 ACK；无动作决策在计划消息发送后 ACK，避免计划执行前确认导致消息丢失。
- 多个 Agent lineage inbox 部分读取失败时，对此前已领取的消息执行 NACK，释放租约并进入有界退避重投递，不再等待五分钟租约自然过期。
- 子 Agent 非 COMPLETED 终态保留真实 FAILED/CANCELLED/BLOCKED/REJECTED 状态，不再统一压缩成 BLOCKED。
- 子 Agent 失败/取消时仍将其持久化 Evidence ID 放入父 Agent 结果；父 Agent 只通过 Evidence Store 重新读取证据，不信任委派摘要中的 Evidence 内容。
- 委派等待失败时保留 unresolved delegation IDs，不再无条件从父 Agent checkpoint 清除；恢复执行时继续读取这些委派状态。
- Agent Planner 系统指导明确要求结合 related Agent、inbox 消息、子 Agent 终态和部分 Evidence 做新一轮 AI 决策；委派完成本身不等于父 Task 完成。
- 新增失败委派保留状态与部分 Evidence ID 的单元测试；消息 ACK 顺序、部分 inbox NACK、委派 checkpoint 状态和 Planner 指导已完成源码静态回读。
- 本批没有本地构建或测试；等待本阶段最新 GitHub Actions 完整验证并按结果修复。

## 2026-12-16 追加研发记录：未决委派恢复、父任务重试与取消扇出边界

- [x] 修复父 Agent 恢复路径：等待已有子 Agent 结果失败时，不再继续进入 Planner/Analysis 并可能将仍有未决委派的父 Task 标记为 COMPLETED。
- [x] 修复正常执行路径：新委派结果收集失败时，先保留未决 delegation IDs 与当前 Evidence/Tool 结果 checkpoint，再走现有有界 Task Retry Budget；重试耗尽时按既有失败语义终止，不伪装成完成。
- [x] 将 `AGENT_DELEGATION_WAIT_FAILED` 纳入瞬时委派状态读取/收集失败的可重试错误码，并扩展 retryable failure code 单元测试；父 Agent 下一次执行会从前一 Agent Run 的 checkpoint 和权威委派状态恢复。
- [x] 将父取消后的子委派取消操作改为整个扇出共享一个 5 秒独立 deadline，避免 N 个子 Agent 导致 N×5 秒的关停延迟。
- [x] 对已进入终态/不可再取消的委派抑制预期性 `ErrAgentMessageUnavailable` 错误日志噪音。
- [x] 完成变更源码静态回读，确认恢复失败与实时等待失败均在 checkpoint 后阻止父 Task 完成；未执行本地构建或测试（按研发要求）。
- [ ] 最新代码提交 `12c65f9` 的 GitHub Actions 正在运行；待本阶段代码收敛后统一核验 Go、Python、PostgreSQL 18 与 Web/真实 API Browser E2E 全部 Job。

## 2026-12-16 追加研发记录：委派完成不变量与消息幂等契约

- [x] 在 PostgreSQL Task 完成事务中增加最终一致性防线：沿 Agent Run 恢复 lineage 检查所有子委派，只有 COMPLETED/FAILED/BLOCKED/CANCELLED/REJECTED 等终态才允许父 Task 完成；仍有 PROPOSED/ACCEPTED/QUEUED/RUNNING 子委派时拒绝完成。
- [x] 新增 `ErrAgentDelegationPending` 明确错误语义；PG18 Runtime 集成测试验证父 Agent 存在 ACCEPTED 子委派时 CompleteTask 被拒绝，且父 Task 状态保持 RUNNING。
- [x] 修复默认 Agent 消息幂等键与数据库 same-payload 契约不一致的问题：幂等键覆盖发送方、接收方、delegation ID、消息类型、Schema、正文和 trust classification；不同委派或消息契约不会互相冲突。
- [x] 新增消息幂等键稳定性、跨委派、跨 Schema 和跨 trust classification 回归用例。
- [x] 静态回读新增 SQL、事务检查顺序、测试断言和消息幂等调用点；未执行本地构建或测试。
- [ ] 当前最新代码提交 `166d6e5` 尚待 GitHub Actions 对 Go、Python、PostgreSQL 18、Web/真实 API Browser E2E 的完整验证；中间提交触发的旧 Workflow 被并发 push 取消，不代表失败。

## 2026-12-16 追加研发记录：委派结果后的 AI 复盘与部分交付判断

- [x] 对在最后一个常规决策轮才返回的子 Agent 结果，预留独立的 post-delegation review 模型调用；该轮重新读取专家结果、Evidence、coverage、related Agent 和 inbox 上下文，让 AI 重新判断任务是否完成。
- [x] 模型预算允许时，为委派结果复盘额外预留一个模型调用；决策轮上限按 max_model_calls 为复盘与最终 Evidence Analysis 留出预算，不超出既定模型调用上限。
- [x] 复盘轮只允许 AI 给出最终判断与消息协作，不执行超出 action-round budget 的新 Capability/委派；若 AI 判断仍需工作，明确标记 PARTIAL 和剩余工作，不伪造执行。
- [x] 区分“专家执行结果”和“可用专家交付”：FAILED/BLOCKED/CANCELLED 等终态仍触发 AI 复盘；只有 COMPLETED 或携带部分 Evidence 的委派结果才替代父 Agent 的直接 Capability 执行要求。
- [x] 不再把任何子 Agent 非成功状态机械地加入父级 blocked 列表并强制 PARTIAL；保留子 Agent 原始状态、失败原因和部分 Evidence，由父 AI 结合证据与覆盖判断是否仍满足 Task 目标。
- [x] 增加专家终态识别、部分 Evidence 可用性、模型调用预算预留和失败原因保留测试。
- [x] 若 PostgreSQL 完成事务检测到仍有未决子委派，Worker 将该不变量冲突映射到委派恢复重试路径，而非普通持久化失败。
- [ ] 最新代码提交 `2a4f125` 后的 GitHub Actions 尚待完整结果；未执行本地构建或测试。

## 2026-12-16 追加研发记录：子 Agent 失败/取消时的部分 Evidence 回传

- [x] 修复子 Agent 因运行错误进入 FAILED 时，委派结果摘要此前只保存错误信息、丢失已持久化 Evidence ID 的问题。
- [x] 修复父级取消委派树时，CANCELLED 结果摘要此前未包含子 Task 已收集 Evidence ID 的问题。
- [x] 将 CompleteAgentDelegation 的终态摘要也统一补充 Evidence Store 中该 child Task 的 Evidence ID。
- [x] 三条结果归并路径均按 child Task 从 PostgreSQL Evidence 表读取已持久化 Evidence ID，按 collected_at/id 确定性排序并限制最多 100 条；父 Agent 仍必须通过 Evidence Store 读取真实 Evidence 内容。
- [x] 扩展 PostgreSQL Runtime 集成测试：在取消子 Agent 前写入部分 Evidence，断言 CANCELLED 委派结果保留该 Evidence ID。
- [ ] 最新提交 `a4bf4b8` 的 GitHub Actions 尚待执行完整验证；未执行本地构建或测试。

## 2026-12-16 追加研发记录：Agent Inbox 长决策轮租约续期

- [x] 修复 Agent 消息 300 秒处理租约与最长 900 秒 Task 执行窗口不匹配的问题；长时间 Planner、Capability 或子 Agent 等待期间，消息可能在原接收者仍执行时被其他 Worker 重复领取。
- [x] 新增带 worker owner、lease generation 和 expires_at fencing 的 `ExtendAgentMessageLease`，只允许当前有效租约持有者续期。
- [x] Agent 决策轮领取 inbox 后启动后台续期，每分钟续期一次；在消息 ACK、NACK、决策轮结束或 Task 退出时停止续期。
- [x] 委派等待失败时先 NACK 当前 inbox 消息并停止续期，使其按既有退避策略重投递，不必等待完整租约自然过期。
- [x] PostgreSQL Runtime 集成测试增加有效租约续期与旧 generation 无法续期的断言。
- [ ] 最新提交 `f14fa40` 的 GitHub Actions 尚待统一完整验证；未执行本地构建或测试。

## 2026-12-16 追加研发记录：Runtime 终态失败时清理整个 Agent 委派树

- [x] 修复父 Runtime Run 因 Task Retry Budget 耗尽而 FAILED 时，只取消 Agent Runs/Tasks，却未同步终结 agent_delegations，导致子委派仍显示 ACCEPTED/RUNNING 的问题。
- [x] 在 Runtime 失败事务中，将所有非终态委派统一置为 CANCELLED，保留每个 child Task 最多 100 条已持久化 Evidence ID；已完成/失败等原有终态不被覆盖。
- [x] 同一事务将该 Runtime Run 中仍处于 PENDING/PROCESSING 的 Agent Inbox 消息置为 EXPIRED，清理 lease owner/expiry，避免终态 Runtime 继续投递消息。
- [x] 扩展 PG18 Runtime 集成测试：构造有子委派和部分 Evidence 的父任务，在瞬时失败重试耗尽后断言子委派 CANCELLED 且 Evidence ID 保留。
- [ ] 最新代码提交 `e61e3ee` 后的 GitHub Actions 尚待统一完整验证；未执行本地构建或测试。

## 2026-12-16 追加研发记录：Task 终态与动态委派并发一致性

- [x] 将父 Agent Task 完成与失败事务统一改为按 Agent Run、Task、Runtime Run 的固定顺序加锁，并在加锁后重新验证 Task Lease。
- [x] 该锁顺序与 ProposeAgentDelegation 一致，避免 CompleteTask 检查无未决委派后，另一个并发请求又成功创建子委派；也避免 FailTask 与子委派提案并发改变父任务状态。
- [x] PostgreSQL 完成事务仍在锁内检查恢复 lineage 中所有非终态子委派；只有所有子委派进入终态后才允许完成。
- [x] 区分瞬时委派读取失败与父执行上下文已取消：前者按 Task Retry Budget 重试，后者使用非重试错误码终结，避免取消操作反而重新排队父 Task。
- [x] 新增取消错误码非重试断言；未执行本地构建或测试。
- [ ] 最新提交 `231cc38` 后的 GitHub Actions 尚待本阶段统一验证。

## 2026-12-16 追加研发记录：完成子 Agent 的完整 Evidence 清单

- [x] 修复 child Task 成功完成时，委派 result_summary 只包含最终模型输出 Evidence IDs、可能遗漏此前已持久化 Evidence 的问题。
- [x] CompleteTask 在同一事务内按 child Task 查询最多 100 条 Evidence ID，与最终输出 Evidence IDs 去重合并后写入委派结果；父 Agent 仍通过 Evidence Store 读取内容。
- [x] 集成测试夹具改用 Evidence Service 创建真实文件与元数据，并使用受支持的 TOOL_OUTPUT source type，且绑定到 child Task 所属 Engagement。
- [x] CI 对前一版测试夹具指出 source type 不受支持；已修正，不放宽 Evidence 来源或 Engagement 校验。
- [ ] 最新提交 `5abbcb1` 后的 GitHub Actions 尚待完整验证；未执行本地构建或测试。

## 2026-12-16 追加研发记录：Inbox 未处理消息与 Task 完成的事务闭环

- [x] 修复父 Agent 在最后一次 inbox 拉取后、Task 完成前收到新消息时，仍可能完成 Task 并遗留 PENDING 消息的问题。
- [x] CompleteTask 在锁定 Agent Run/Task/Runtime Run 后，沿 resume lineage 检查 Inbox；当前 Worker 已处理的有效 PROCESSING 消息在完成事务内原子 ACK，仍有 PENDING/PROCESSING 消息则拒绝完成并走有界重试。
- [x] SendAgentMessage 不再允许向 COMPLETED/FAILED/CANCELLED/QUARANTINED/TIMED_OUT Agent Run 发送消息；CompleteTask 的行锁与消息发送的 FOR SHARE 锁形成并发顺序保证。
- [x] 增加 ErrAgentInboxPending 和 retry policy；PG18 集成测试覆盖“有待处理消息时禁止完成、领取并 ACK 后继续”及“向终态 Agent Run 发送消息被拒绝”。
- [ ] 最新提交 `b96d2eb` 后的 GitHub Actions 尚待完整验证。

## 2026-12-16 追加研发记录：递归委派树的全层级等待与归并

- [x] 修复父 Agent 只等待直接子委派、未纳入孙级/更深层动态专家委派的问题。
- [x] ListAgentDelegationsForParent 现在按 parent_delegation_id 递归返回完整有界委派树；递归深度统一使用 maxAgentDelegationDepth。
- [x] waitForAgentDelegations 动态扩展 wanted 集合，持续发现执行期间新创建的后代委派，并按稳定顺序等待、归并所有层级的终态和 Evidence。
- [x] CompleteTask 的数据库完成约束递归检查整棵委派树，防止中间 Agent 已失败/完成但其后代仍运行时，祖先 Task 提前完成。
- [x] 中间 Agent 失败时，将其尚未接受的 PROPOSED 专家委派终结为 CANCELLED；已接受的后代继续执行并由祖先等待，避免丢弃仍可交付的工作。
- [x] 增加纯逻辑嵌套树展开测试和 PostgreSQL 18 多层级委派树查询断言。
- [ ] 最新提交 `442fdc4` 后的 GitHub Actions 尚待完整验证。

## 2026-12-16 追加研发记录：嵌套委派归属、失败收敛与取消竞态补强

- [x] ProposeAgentDelegation 从当前 Agent Task 的 child_task_id 反查父委派，并沿 Agent Run resume lineage 识别祖先委派；防止恢复后的动态专家创建脱离委派树的孤儿节点。
- [x] ListAgentDelegationsForParent、waitForAgentDelegations 和 CompleteTask 统一按有界递归树发现、等待和校验嵌套委派，而非只看直接子 Agent。
- [x] 中间 Agent 失败时终结其未接受的 PROPOSED 子委派，过期失败 Agent Run lineage 的待处理消息；已接受的后代继续执行并纳入祖先等待与 Evidence 归并。
- [x] 父 Agent 取消时，完成初始委派树取消后重新读取权威树并执行有界补偿扫描，清理并发取消窗口中刚提交的嵌套委派；重复取消不再因根节点已 CANCELLED 而提前跳过后代清理。
- [x] Planner 提示明确区分非阻塞消息协作与需要执行/返回结果的工作委派；后者必须走可等待、可归并的 delegation_requests。
- [ ] 最新提交 `c7e553e` 后的 GitHub Actions 尚待完整验证。

## 2026-12-16 追加研发记录：嵌套结果上下文与子 Agent Inbox 恢复

- [x] 将 ParentDelegationID、ParentAgentRunID、ChildAgentRunID、ChildTaskID 和 AgentRole 一并写入结构化 prior_tool_results，让 Planner 能理解嵌套专家结果的真实层级。
- [x] Planner 明确使用父子委派关系解释专家结果；消息用于非阻塞观察/进度/证据引用，要求其他 Agent 执行工作时必须使用可等待的 delegation。
- [x] AGENT_INBOX_PENDING 对 child Agent Task 使用其自身 Retry Budget 有界重试；其他 child Agent 失败仍交由父 AI 动态重规划，避免无差别自动重试。
- [x] 增加父取消后发现并清理晚提交嵌套委派的单元测试。
- [x] GitHub Actions Run #1577（commit `1042ff4`）Go checks、Python protocol tests、PostgreSQL 18 migration/integrity tests、Web/真实 API Browser E2E 全部通过。
- [ ] commit `2063187` 之后的新提交等待下一轮完整 Actions 验证。

## 2026-12-16 追加研发记录：最终层级结果与 Inbox/取消边界

- [x] 结构化 Agent 工具结果包含父委派 ID、父/子 Agent Run ID、子 Task ID 和 Agent Role；成功与失败结果均保留相同层级元数据。
- [x] 父 AI 可区分根专家、子专家和更深层后代的结果，避免将整棵专家树误判为同级 Agent。
- [x] 子 Agent Task 因完成前 Inbox 竞态而无法 ACK 时，按该子 Task 自身 Retry Budget 有界重试；普通子 Agent 失败仍交由父 AI 重规划，不引入无条件自动重试。
- [x] 父取消后的二次递归扫描新增 late-descendant 单元测试，验证取消窗口中刚提交的嵌套委派会被补偿清理。
- [ ] 最新提交 `2063187` 之后的 Actions 尚待统一验证；上一完整成功基线为 Run #1577（Go、Python、PostgreSQL 18、Web/真实 API Browser E2E 全部通过）。
## 2026-12-16 追加研发记录：Inbox ACK 代际栅栏与父任务完成边界

- [x] 移除 CompleteTask 阶段按 worker_id 批量 ACK Inbox 的行为；完成事务只检查未处理消息，消息必须先由决策循环通过带 lease_generation 的 AcknowledgeAgentMessage 显式确认。
- [x] 修复同一 worker_id 下旧消息代际可能误确认新投递的问题，避免任务完成时绕过租约代际 fencing。
- [x] 扩展 PostgreSQL Runtime 集成测试：模拟同一 worker ID 下消息 lease_generation 前进，验证父 Agent Task 不能通过完成事务误 ACK 新代际，并验证消息重新领取后可按新代际确认。
- [ ] 本次提交后的 GitHub Actions 尚待验证；未执行本地构建或测试，仅进行源码静态检查。
## 2026-12-16 追加研发记录：委派子 Agent 恢复身份指针（最终语义）

- [x] child_agent_run_id 作为委派当前执行指针，在 Task 重试时只允许沿同一 child Task 的直接 resumes_agent_run_id 链向前推进；Project、Runtime、Task 和父委派关系不可改变。
- [x] 新增迁移 `000046_allow_agent_delegation_resume_pointer`：放宽原 immutable ancestry trigger 的唯一例外为直接恢复关系，任意无关 Agent Run 重挂仍被数据库拒绝。
- [x] related_agent_runs 保留历史执行链；Planner 同时读取当前 child_agent_run_id 和历史 resume lineage。
- [x] PostgreSQL 集成测试验证子 Agent Inbox 重试后委派指针指向新 Agent Run，并拒绝指向无关 Agent Run。
- [ ] 新迁移及当前提交后的 GitHub Actions 尚待验证；未执行本地构建或测试。
## 2026-12-16 追加研发记录：委派取消树的递归边界

- [x] 为取消委派子树的递归查询增加最大委派深度边界，并使用去重 UNION，避免异常层级/循环数据导致取消事务无限递归。
- [x] 递归仍按持久化 delegation.depth 展开，保留从指定根委派向下取消活动后代的既有语义。
- [x] 静态回读确认 CTE 深度参数与 maxAgentDelegationDepth 绑定，递归仅继续遍历未超过最大深度的父节点。
- [ ] 本次提交后的 GitHub Actions 尚待验证；未执行本地构建或测试。
## 2026-12-16 追加研发记录：委派子 Agent 身份恢复集成覆盖

- [x] 扩展 PostgreSQL Runtime 集成场景：父 Task 暂停时，子 Agent 因 Inbox claim race 按自身 Retry Budget 重试。
- [x] 验证重试后的新 Agent Run 通过 resumes_agent_run_id 关联旧执行，并同步更新 agent_delegations.child_agent_run_id 指向当前执行身份。
- [x] 保留父 Task 的独立重试与后续 Runtime 失败清理流程，覆盖父子重试交错时的委派身份一致性。
- [ ] 本次提交后的 GitHub Actions 尚待验证；未执行本地构建或测试。
## 2026-12-16 追加研发记录：Task 退出时释放 Inbox 租约

- [x] 修复 Agent Task lease 比 Inbox 五分钟 lease 更短时，Worker 中断后遗留 PROCESSING 消息长期占用收件箱、导致恢复 Agent 消耗 Retry Budget 等待重投递的问题。
- [x] 为决策循环增加有界独立 cleanup context；Task 任意早退时释放仍由当前 Worker 持有的 Inbox 消息，正常 ACK 成功后不重复 NACK。
- [x] 对 ACK 部分成功的情况保留待清理集合；已 ACK 或 lease generation 已变化的消息按预期视为不可用，不再产生误导性清理告警。
- [x] 静态回读确认接收时登记 lease、三条正常 ACK 路径清除已确认 lease、委派等待失败显式 NACK，以及 defer 在所有 early return 上执行。
- [ ] 本次提交后的 GitHub Actions 尚待验证；未执行本地构建或测试。
## 2026-12-16 追加研发记录：Inbox NACK 清理超时保护

- [x] 将模型失败、Planner JSON 无效、计划校验拒绝和委派等待失败等显式 NACK 从无 deadline 的 context.Background 改为独立 5 秒清理上下文。
- [x] 与 Task 退出 defer 的有界 NACK 清理保持一致，避免消息存储短暂不可用时阻塞 Agent Worker 关闭或重试。
- [x] 静态回读确认所有显式 NACK 调用均走有界 helper，helper 只在独立用户操作之外执行消息租约释放。
- [ ] 本次提交后的 GitHub Actions 尚待验证；未执行本地构建或测试。
## 2026-12-16 追加研发记录：动态重规划结果上下文完整性

- [x] Planner 输入拆分为有界通用 prior_tool_results 与完整 delegation_outcomes；不再因通用结果截断到最近 12 条而丢失较早专家的 FAILED/COMPLETED 终态、层级和部分 Evidence 引用。
- [x] 对每轮 specialist delegation fan-out 设置明确上限 8，避免单轮无限创建专家任务；后续仍由 AI 在下一轮依据新证据动态决定是否继续委派。
- [x] 新增测试覆盖 14 条专家结果在通用结果截断时仍全部保留，以及单轮超额委派被拒绝。
- [ ] 本次提交后的 GitHub Actions 尚待验证；未执行本地构建或测试。
## 2026-12-16 追加研发记录：Inbox lease 与 Task lease 的故障恢复窗口

- [x] 将 Inbox 初始租约及续租期限从 300 秒收敛到 30 秒，避免 Worker 进程硬退出后，恢复中的 Agent Task 长时间等待旧消息租约自然过期。
- [x] 将消息租约续租周期调整为 10 秒，并继续使用 owner + generation fencing；正常长时间 Planner/Tool 工作由独立续租协程维持租约。
- [x] 静态回读确认 Receive 与 Extend 使用一致的 30 秒期限，续租周期小于租约期限，任务退出时仍有独立 NACK 清理。
- [ ] 本次提交后的 GitHub Actions 尚待验证；未执行本地构建或测试。
## 2026-12-16 追加研发记录：专家终态与任务输出质量分离

- [x] 委派终态 COMPLETED 只表示专家执行已结束；在 result_summary 中另存 task_output_status，保留子 Task 的 COMPLETED/PARTIAL/BLOCKED 质量状态。
- [x] Planner 指令明确区分 delegation status 与 task_output_status，允许父 AI 在专家执行结束但输出 PARTIAL/BLOCKED 时继续判断补充工作。
- [x] 新增单元测试验证 COMPLETED 委派仍保留 PARTIAL 子任务输出状态。
- [ ] 本次提交后的 GitHub Actions 尚待验证；未执行本地构建或测试。


## 2026-12-16 Memory 管理与生命周期后续

- [x] Project Memory 浏览、候选审核、版本历史、归档/失效的 Go Service、PostgreSQL Repository、HTTP API 和 React 管理界面已接通。
- [x] 项目读取权限与管理权限分别验证；READ/UPDATE/ARCHIVE/INVALIDATE 行为进入 Memory Access Log；候选判断不升级为 Finding 或 Evidence。
- [x] 真实浏览器 E2E 已加入 PostgreSQL Seed Candidate，覆盖审批、拒绝、归档、版本历史与 CSRF 绕过拒绝。
- [x] 项目级 Memory relationship edges、关系原因/操作者/状态审计、同项目复合外键、关系 UI 与读取/写入审计已接入；最新 SHA Actions 待验证。
- [x] Skill ZIP 资源包导入、不可变资源文件存储、清单、项目绑定/Agent Profile allowlist 和 Planner 按需读取已接入；导入脚本不自动执行。
- [x] 项目 Memory 有效期设置/清除：`PATCH /api/v1/projects/{projectID}/memory/{memoryID}/expiration`，要求管理权限与原因；更新 Memory、不可变版本快照和 UPDATE 审计在同一事务提交。
- [x] Agent 项目 Memory 检索过滤 `valid_until <= NOW()` 的记录；管理界面显示、设置和清除有效期。
- [ ] 后续补到期状态物化/清理、Memory summaries、冲突/重复记忆合并、全局 Memory 和完整的历史版本管理。
- [ ] Skill 资源安全审核、脚本隔离执行和引用内容来源可视化仍待完成。


## 项目 Memory 关系生命周期后续

- [x] 项目内关系边 CRUD/移除状态、原因、操作者与变更时间。
- [x] 同项目双端复合外键、权限校验、端点行锁和读写审计。
- [x] 管理 UI、浏览器 E2E、PostgreSQL 18 schema isolation 集成覆盖。
- [ ] 增加关系冲突提示和候选关系人工审核；不能由 LLM 推断直接覆盖用户已确认的关系。
- [ ] 补齐 Memory 到期状态物化/衰减、重复候选检测、合并建议与完整图查询/检索策略。
- [ ] 运行并修复最新 HEAD 的 GitHub Actions，之后继续其它前后端主链路开发。
