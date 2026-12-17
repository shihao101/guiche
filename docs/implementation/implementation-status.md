# 鬼車 V1.0 实施状态

最后更新：2026-12-16
当前研发分支：integration/v1.0-consolidated
最近一次功能代码变更：`75846074fd286ae2d8bcb176c4333a21ea2f6872`；回归断言修复：`a5f9f28f5389f5b2dfe919c47ec6c20a4baf1589`。
最近一次完整 Actions 成功基线：父提交 `9f6c71aba0c41b26a37057a00c2b5d8631acb40e` 的 Run #49758588149，Go checks、Python protocol tests、PostgreSQL 18 migration/integrity tests、Web checks and real API browser E2E 四个 Job 全部成功。功能代码提交 `75846074fd286ae2d8bcb176c4333a21ea2f6872` 的 Run #49759690310 在 Go 单元测试中发现回归断言把 UTF-8 字节数误当作字符数；已修正断言，修复提交等待 Actions 复验。以上成功基线不能移用于新 SHA，也不代表真实 Docker/Kali、六领域实战、外部模型或生产部署已验收。
当前结论：**V1.0 NOT READY。** CI 通过仅证明该提交对应自动化检查通过，不代表真实用户环境 Docker/Kali、六领域实战、真实模型、多主机故障恢复或生产部署已验收。

## 阶段状态

| 阶段 | 内容 | 当前状态 | 已验证边界 |
|---|---|---|---|
| P0 | 工程基线与 CI | IN_PROGRESS | 当前研发 HEAD `870a7fa` 的 GitHub Actions Run #49792341940 已触发，尚待 Job 启动与结果；本轮未执行本地构建/测试 |
| P1 | 服务生命周期与部署 | IN_PROGRESS | API、Worker、Executor、迁移入口及 systemd 单元存在；目标 Linux 安装、权限和故障恢复待实机验收 |
| P2 | PostgreSQL 18 | IN_PROGRESS | 当前研发分支包含 61 组版本化 Migration；Migration Runner 与 PostgreSQL 18 完整性测试需以最新 HEAD Actions 验证 |
| P3 | 认证与访问控制 | PARTIAL | Argon2id、一次性图形 CAPTCHA、Session、CSRF 和数据库集成代码存在；浏览器 E2E 未完成 |
| P4 | Workspace / Project / Engagement | PARTIAL | Repository、Service、API 和数据库生命周期基础已存在；完整 UI E2E 未完成 |
| P5 | Authorization / Asset / Scope | PARTIAL | 用户确认授权、精确 Scope 和资产管理已接入；所有资产类型和所有工具入口的完整一致性回归仍需验收 |
| P6 | Model Gateway | PARTIAL | Provider/Model 管理、凭据加密、模型能力路由和调用适配器已存在；真实外部 Provider 端到端验证未完成 |
| P7 | AI Orchestrator | PARTIAL | LLM 计划生成/校验/持久化、历史上下文和 Evidence/Finding/Coverage 输入已接入；Task 批次清空时原子检查 Coverage、消费 REPLAN_COUNT、创建 REPLAN Turn 并重新排队，PG18 E2E 已验证；自动完成仍受限于 Planner 产出的新计划和预算 |
| P8 | Agent Runtime | PARTIAL | 固定基础 Definition、Run 作用域动态 Profile、不可变 Agent Snapshot、有界多轮模型/工具决策和预算已接入；Agent-to-Agent Delegation/Messaging、Checkpoint/Recovery 已有核心实现和 PG18 集成验证；多代恢复压力、长时故障恢复和真实多 Worker 负载仍待验收 |
| P9 | Skill / Knowledge / Memory | PARTIAL | 7 个内置 Skill、用户 Skill ZIP 导入/版本资源持久化/项目绑定/审批与 Profile allowlist、Planner 按需加载已接入；导入脚本不自动执行。Memory 有项目记录/候选审核/版本/有效期/生命周期/关系边及审计；到期状态物化、冲突/重复合并、全局 Memory 与完整图检索仍待完成 |
| P10 | Policy Engine | PARTIAL | 拒绝优先 R0/R1/R2/R3 决策、R1 门禁及 Executor 数据库最后授权核验已接入；全工具面绕过测试仍待完成 |
| P11 | Scheduler / Tool Gateway | PARTIAL | Orchestrator 与 Agent Worker 轮询调度、租约、预算和 Gateway 已接入；项目级 Runtime Run 列表 API 复用项目读取权限并由 PG18 集成测试覆盖；大规模并发、故障恢复和全量 Capability 映射待压力测试 |
| P12 | Docker / Kali / Executor | PARTIAL | 独立 Go Executor、Unix Socket、只读 DB 授权复核、DNS 固定 IPv4 和单一固定 Nmap Profile 已实现；真实 Docker/Kali 部署 E2E 未完成 |
| P13 | 六大领域能力 | PARTIAL | Web/API/Cloud/LLM 已有若干精确授权、无凭据、单请求动态观察能力；APP/小程序仍以静态制品审查为主，六领域完整实战与端到端覆盖均未验收 |
| P14 | Evidence / Finding / Coverage / Report | PARTIAL | Evidence 完整性、候选 Finding、独立 LLM Judge、稳定跨计划 Coverage Key 已接入；报告仅支持 Markdown/HTML；快照、Worker、Artifact 持久化、哈希和受控下载通过 PG18 集成测试；取消/重试和浏览器 E2E 未完成 |
| P15 | 中文 Web 工作台与实时事件 | PARTIAL | React/TypeScript 工作台已将资产、测试运行、Agent 活动、漏洞证据、覆盖和报告入口连接到项目业务模块；测试运行支持指令提交、项目级运行列表及基于活动 SSE 的刷新；右侧面板已替换为功能快捷入口；浏览器全流程 E2E、SSE 断线续传和窄屏实机验收未完成 |

## 主线已整合的关键实现

- PR #11 已将整合分支合入 main；旧 PR #7/#9 已关闭并标记为 superseded，避免将过时的 Profile 实现或重复 Migration 再合并。
- 41 组 PostgreSQL Migration：包括报告 Snapshot / Version / Generation Job / Artifact 关联、内置 Skill allowlist、项目/Run 作用域动态 Agent Profile，以及受限多轮决策预算。
- Planner 可读取历史计划、既有 Task、Coverage、Evidence、Finding 摘要；Task 批次完成后按全局 Coverage 门禁判断是否继续，使用事务行锁避免并发 Task 完成竞态，原子递增 REPLAN_COUNT、写入已提交预算台账、创建 REPLAN Turn 并重新排队；SavePlan 复用该 Turn，避免重复产生 Turn。该路径已由 PG18 集成测试与 LLM Planner 调用验证。
- 动态专业 Agent 从静态基础 Definition 继承 Capability/Skill/Schema/预算，只能收窄；Agent Run 使用不可变 Profile、Capability、Budget 快照。
- Agent 在受限轮次内读取最新 Tool Result/Evidence，再决定下一项已注册 Capability 或停止；模型调用同时受 Task 与 Runtime 预算约束。
- Coverage 采用与 Task UUID 无关的稳定 Key；Agent 输出校验将 Key 绑定到当前 Task 的 Domain、TargetRefs 和 CompletionCriteria，跨计划不会重新生成同一测试维度的身份；当前 PG18 最新主线集成测试已验证多轮 Agent 执行、Tool Evidence、Finding Judge 与执行步骤谱系。
- 独立 Executor 从只读 DB 角色重新验证 Tool Run、Policy Decision、Lease、授权与精确 INCLUDE/EXCLUDE；域名必须解析到唯一 IPv4，解析 IP 也必须明确授权，Nmap 不进行容器内 DNS 解析。
- Executor 和 Worker 的 systemd 配置分开管理环境文件；Executor 专属 Docker 组只通过其 systemd 单元授予，不应把服务账号持久加入宿主 Docker 组。

## 尚未达到 V1.0 的关键缺口

1. 六大领域需有逐领域的实战能力矩阵、可复现测试、Evidence 和 Coverage 验收。
2. 真实 Digest 固定 Kali 镜像、Docker Daemon 网络/代理/资源限制/停止/清理尚未在用户部署环境验证。
3. 真实模型供应商和长流程模型路由、预算、超时/重试/错误回退尚未完成用户环境 E2E。
4. Agent-to-Agent Parent/Child/Peer 委派、消息信任级别、循环检测、深度预算、取消/暂停/Checkpoint/Recovery 已有核心实现；多代恢复、并发压力和长时故障恢复验收仍未完成。
5. 用户 Skill ZIP 导入、版本资源存储、审核、启停和 Agent 按需读取已接入；脚本隔离执行仍未实现。Memory 项目级关系、版本快照和有效期管理已有基础；到期状态物化、冲突/重复合并、全局 Memory 和完整图检索仍未完成。
6. 报告 V1.0 范围仅为 Markdown/HTML；两种格式的生成、快照、哈希和受控下载已由 PG18 集成测试验证；取消/重试和浏览器 E2E 尚未完成。
7. 浏览器登录、三栏工作台、SSE 实时事件、断线续传、窄屏布局和全流程 E2E 尚未完成。
8. 目标 Linux 的安装/升级/服务故障恢复、最终安全审计与真实 Docker/Kali E2E 尚未完成。

## 2026-12-16 最新整合与验证记录

- PR #15 已将 integration/v1.0-consolidated 合入 main；研发分支仍保留并作为后续开发目标，不改用其他开发分支。
- 最新整合提交为 4c284c304c56b43ea202880ab255d0e80581417f；PR head 为 9a55b11a01ff91fb6764ea7b14e5bee395c45864。
- GitHub Actions Run #1540 的 Go、Python、Web（含真实 API 浏览器 E2E）、PostgreSQL 18 四个 Job 全部成功。
- Tool deployment 已有 operation generation fencing；真实 Docker Tool deployment lifecycle 已加入 Go CI；非共享 Tool 的安装、健康检查、升级、卸载与失败路径已有 PostgreSQL 集成场景。CI 通过不替代目标部署环境的真实 Docker/Kali 验收。
- 当前下一阶段仍以六领域可执行能力、工具清单与 Agent 使用指导、Agent 多代故障恢复、真实 Docker/Kali 生命周期、真实模型长流程和浏览器业务闭环为主；系统自身最终安全审计继续留在业务功能之后。

## 验收原则

- `IMPLEMENTED` 表示代码存在；`CI_VERIFIED` 只表示指定 SHA 的指定自动化工作流成功；两者都不等于完整业务模块 `VERIFIED`。
- Fake Engine、Stub Model 和静态制品分析不得冒充真实 Docker、真实模型、动态实测或全领域覆盖。
- 当前任何 P0–P15 阶段都不得仅因整合完成而自动标记最终 `VERIFIED`。


## 2026-12-15 追加研发记录：Agent Resume Recovery 与报告格式范围

- Agent Task 租约过期后创建新的 Agent Run，并通过不可变 `resumes_agent_run_id` 保留前序运行谱系。
- Checkpoint 写入必须携带当前 Task Lease 的 Worker、Token 和 Generation；过期租约不能写入新 Checkpoint。
- 恢复时重新载入 Checkpoint 中的 Evidence 引用和工具状态；Agent Worker 可跨 Resume Lineage 读取消息邮箱、恢复委派结果。
- 增加 PostgreSQL 18 集成验证：租约过期、Agent Run 身份轮换、Checkpoint 恢复、过期租约写入拒绝、消息重新投递和不可变 Checkpoint。
- 报告范围按用户最新要求收敛为 Markdown / HTML；Go、PostgreSQL 约束和 React API 类型统一拒绝 PDF / DOCX。
- 本轮新增的完整多代 Resume Lineage 查询和父子 Agent 消息关联仍需在后续 CI / 集成场景中继续验证。

## 2026-12-15 追加研发记录：Runtime Run 管理与工作台导航

- 新增项目级 `GET /api/v1/projects/{projectID}/runs`，最多返回最近 100 条 Runtime Run；可见性与既有 `GetRun` 一致，限定 Run 所属项目并校验 owner / workspace `project.read` / project member `project.read`。
- PostgreSQL 18 集成测试验证项目所有者能够列出刚创建的 Run，非项目成员无法读取任何 Run；该 API 与前端调用在 CI Run #973 的 Go、Python、Web、PostgreSQL 18 四个 Job 全部通过。
- Web 新增 Runtime Run 管理页：展示状态、目标、创建时间和错误摘要；可选择当前 Engagement 并提交 AI 测试指令，服务端仍负责核验 Engagement 就绪状态、授权和 Scope。
- Runtime Run 列表订阅项目活动 SSE，从当前事件游标之后接收事件；合并并发刷新，避免历史事件重放造成请求风暴或丢失待处理刷新。
- 工作台导航已接入项目空间、资产、测试运行、Agent 活动、漏洞/证据/覆盖和报告模块；工具与能力、系统管理未接入时明确显示未完成状态。
- 右侧工作区由静态占位改为项目、资产、覆盖、测试运行和报告快捷入口。
- CI Run #978（提交 `38c5a91`）的 Go、Python、Web、PostgreSQL 18 四个 Job 全部成功。浏览器端全流程 E2E 仍未完成。

## 2026-12-15 追加研发记录：Runtime 执行图谱可视化

- 新增受项目读取权限保护的 `GET /api/v1/projects/{projectID}/runs/{runID}/execution`，先通过 `GetRun` 完成项目/Run 可见性校验，再读取该 Run 的执行快照。
- Runtime 执行快照包含 Plan Revision、AI 计划摘要、Task 状态/目标/Capability/完成标准、Agent Execution、Agent Execution Steps、最新不可变 Checkpoint，以及 Parent/Child Delegation 关系。
- 查询全部以 `project_id + runtime_run_id` 为边界；Agent Steps 与 Checkpoints 进一步按 Agent Run 和 Project 约束；列表均有上限。
- Web Runtime Run 详情从原先仅显示状态和预算，扩展为计划修订、任务队列、Agent 步骤谱系、Tool Run / Model Invocation 引用、Checkpoint 和动态 Agent 委派视图；项目活动 SSE 触发时刷新已展开详情。
- PostgreSQL 18 集成测试新增真实 Plan → Task → Agent Run → Checkpoint 快照断言，覆盖同时存在“有 Checkpoint”和“尚无 Checkpoint”的 Agent。
- 本次代码已推送到 `integration/v1.0-consolidated`；CI 对最新提交的最终结果待确认。该视图属于真实执行记录可视化，不代表 Docker/Kali、六领域实战或完整 V1.0 已验收。


## 2026-12-15 Runtime 执行可视化扩展（待阶段 CI 验证）

- Runtime Execution Snapshot 已扩展 Tool Run、Task Evidence、Evidence-backed Finding 和 Task-linked Coverage 四类执行产物。
- 工作台可核对工具执行元数据与输出哈希，并从 Finding 追溯支撑 Evidence；原始证据内容仍通过独立授权下载端点访问。
- 新增 PostgreSQL 18 集成断言，覆盖工具执行记录、证据、漏洞判断和覆盖矩阵关联。
- 此项代码已提交，尚未执行本阶段统一 GitHub Actions 验证；不据此宣称 CI_VERIFIED。


## 2026-12-15 Runtime 活动事件与 Outbox 发布进展

- Runtime Task 完成/失败活动事件现在记录 agent_run_id；Tool Run 终态事件在状态更新事务中同步写入 activity_events 和 event_outbox。
- Evidence 元数据保存与活动事件原子提交；Finding Candidate 与 Coverage 更新在 Agent Task 完成事务中发出。
- 前端活动时间线已避免初始 REST 历史回放与 SSE 事件并发覆盖。
- 新增 PostgreSQL Outbox Publisher，使用事务内 pg_notify 和状态更新，支持 SKIP LOCKED 并发领取及过期 PUBLISHING 锁回收；已接入正式 Worker 进程。
- PostgreSQL 18 的 Outbox 通知和锁恢复集成测试已提交，等待最新 HEAD 的 Actions 验证。
- P15 仍为 PARTIAL；浏览器端断线重连和完整工作台 E2E 未完成，不能标记 VERIFIED。


## 2026-12-15 Agent 并发委派预算与 SSE 恢复修复

- Agent Delegation 现在把仍处于 PROPOSED / ACCEPTED / QUEUED / RUNNING 的子委派 max_concurrency 纳入 Parent Task 的剩余额度核算；事务内 Parent Task / Budget 行锁串行化同一父 Agent 的提案。
- PostgreSQL 集成测试覆盖 max_concurrency=1 时第二个并发 Child 提案被拒绝。
- ProjectActivityTimeline 不再在 stream_error 时 close EventSource，避免禁用浏览器 Last-Event-ID 自动重连。
- 新增提交尚未由 GitHub Actions 验证；当前阶段状态保持 IN_PROGRESS。


## 2026-12-15 Agent 委派幂等性修复

- 相同 Parent Agent + 相同 delegation_key 的重试现在在预算扣减前返回已有委派记录，避免幂等重试误报预算耗尽。
- PG18 集成测试新增同一委派重放 ID 稳定性断言；新增代码等待最新 CI。


## 2026-12-15 委派恢复与多代谱系验证进展

- Run #1034 已通过：并发预算预留与第二个 Child 提案拒绝断言通过。
- Run #1037 发现委派幂等查询放置顺序错误；现已移至资源预算检查之前，并补充同 ID 重放断言。
- 增加第二代专家委派测试，验证深度和 Parent Delegation 外键链。
- 上述最新修复和新增多代测试尚未由 Actions 验证。


## 2026-12-15 Agent Retry Budget 语义修复

- 修复委派预算把初次 Task 执行错误计入 Retry 消耗的问题；attempt_count=1 对应已使用 0 次重试，只有 attempt_count>1 才扣减 retry allowance。
- 多代委派测试以 max_retries=0 验证首次 Child Agent 仍可提出受限 Grandchild 委派。
- 等待最新 PostgreSQL 18 Actions。


## 2026-12-15 多代委派集成测试校正

- 上一版多代测试通过 GetAgentTaskContext 激活专用测试动态 Profile 时，被动态 Profile 输入要求校验拒绝；该测试 Profile 是通过 SQL 克隆创建的，不具备动态工厂的完整已验证输入元数据。
- 测试现改为调用同包内的 markAgentRunRunning，保留租约校验和真实 Agent Run 状态迁移；将测试重点限定为深度 2 的委派谱系、父委派关系与预算验证。
- 等待最新 PostgreSQL 18 CI。


## 2026-12-15 Parent / Child / Peer 协作生命周期实现

- 新增委派子树原子取消：从目标委派递归枚举未完成后代，锁定并取消对应 Task / Agent Run，释放并发预算，移除 Task Lease，过期相关消息；终态状态不会被覆盖。
- Parent Agent 在等待子委派期间被取消时，自动对未完成委派执行有界级联清理。
- CompleteAgentDelegation 保留 CANCELLED 终态，不再把取消错误归类为 FAILED。
- PG18 集成测试补充真实并发竞争、邮箱重投/ACK fencing、投递次数耗尽和多代取消清理断言。
- 新增 migration 000032：委派父链和待投递邮箱索引。
- 最新代码尚未通过 Actions 全量验证，状态维持 IN_PROGRESS。


## 2026-12-15 Agent Delegation Controls、Message Backoff 与 Worker Pressure

- 新增单个 Agent Delegation 取消 API：`POST /api/v1/projects/{projectID}/runs/{runID}/delegations/{delegationID}/cancel`；服务端先验证登录会话、CSRF 和用户对项目/Run 的可见性，再调用项目/Run 作用域的事务取消；取消原因必填且长度受限。
- Runtime 工作台在每条活动委派上提供独立取消控制，包含二次确认、取消原因、执行中状态和取消后快照刷新；已完成/失败/拒绝/取消的委派不显示取消按钮。
- Agent mailbox 新增显式 NACK：校验 message、receiver、worker、lease generation，避免旧 Worker 操作新租约；重试延迟按尝试次数指数增长（5 秒起，最多 15 分钟），超过 max_attempts 转入 FAILED。Agent Planner 模型临时失败、输出 JSON 无效或计划校验拒绝时，对已领取消息执行 NACK。
- PostgreSQL 集成测试新增 NACK 后退避窗口内不重投、退避后新代次重投，以及 12 个并发 Worker 竞争领取 24 条消息的无重复/无丢失断言。
- CI Run #1077（提交 `4cd8b9d3428e94e88932cb212a9964ddf924316f`）Go、Python、Web、PostgreSQL 18 四个 Job 全部通过；包含 Go format/Vet/unit/build、Web typecheck/build 和 PG18 migration/integrity tests。
- 当前压力测试覆盖单个 PostgreSQL 集成场景中的 12 Worker / 24 mailbox message 并发竞争，不代表多主机部署、长时负载、故障注入或生产容量测试；浏览器端 E2E 仍待完成。


## 2026-12-15 Multi-instance Worker Lifecycle、Browser E2E 与 Capability Catalog

- Migration 000033 新增 `worker_instances`，记录 Worker 类型、hostname、PID、生命周期状态、心跳租约、重启次数与最后错误。
- `RunSupervisedWorker` 已接入 Orchestrator、Agent、Report、Activity Outbox 四类 Worker；支持异常退出/panic 恢复、指数退避、心跳租约丢失失败、优雅停止。
- Worker 管理 API `GET /api/v1/admin/workers` 使用现有平台模型管理权限；系统管理页面展示真实数据库实例状态，10 秒刷新。
- Tool Capability Catalog 新增 `GET /api/v1/admin/capabilities`，从 Capability / Tool / Tool Version / Mapping 表读取目录；工具与能力页面提供搜索和 Handler 状态。
- PostgreSQL 集成测试覆盖多主机模拟 Worker 注册、租约过期与恢复、重启计数、STOPPED 状态，以及 API Schema Review 的 Capability → Tool Version → 内置 Handler 映射。
- Playwright Chromium E2E 覆盖登录、CAPTCHA 刷新、工作台导航、主题切换、Capability 搜索、Worker HEALTHY / STALE 展示和退出登录。
- Run #1079（`1f91f18c961a573d0904b5bd15d4ec5fb70d59a7`）四项全部通过：Go checks、Python protocol tests、Web checks（包含浏览器 E2E）、PostgreSQL 18 migration and integrity tests。
- 后续提交新增 Capability Catalog SQL 集成断言并修正 LATERAL 查询的版本字段引用；该修复提交为 `b24e1391e4ad1b3cae3b43da8ea5c54fd00ec3df`，等待最新 HEAD 全量 CI。
- 验收边界：Playwright 当前 mock API；真实 API + DB + 浏览器登录授权链尚未端到端验收。多主机长时负载、进程强杀、网络分区和数据库故障转移测试仍待完成。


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

## 2026-12-15 Tool deployment operation fencing（待 CI 验证）

- Tool Install / Upgrade / Healthcheck / Uninstall now use a monotonic database operation generation.
- Stale operation reconciliation increments the generation before releasing the lifecycle row for a new operation; delayed Executor completions are fenced and cannot overwrite a newer deployment state or append a misleading terminal event.
- Added Migration 000040, API conflict response for superseded operations, and PostgreSQL 18 integration coverage for stale install recovery followed by a replacement install.
- Latest branch Actions Run #1329 is in progress; until all four jobs pass, this change remains IMPLEMENTED / CI_PENDING rather than CI_VERIFIED.


## 2026-12-15 Cloud configuration review expansion（待 CI 验证）

- Static Cloud review now recognizes public GCP-style identities, broad privileged role assignments (including AWS role ARN strings), Kubernetes wildcard verbs / cluster-admin bindings, privileged containers and host-network settings.
- Added deterministic synthetic regression fixtures; these are static observations only and do not query cloud control planes or assert exploitability.
- Latest code commits are queued behind the active Actions run; status remains IMPLEMENTED / CI_PENDING until the corresponding HEAD jobs finish.


## 2026-12-15 Runtime collaboration UI coverage update（待 CI 验证）

- Runtime browser regression fixture now represents a completed Parent/Child delegation and a linked, acknowledged Agent Message, and checks sender/receiver, ACK state/time, attempts, trust classification and delegation relationship in the workspace.
- This is a deterministic UI presentation fixture. Existing PostgreSQL 18 integration tests exercise real delegation acceptance, sibling Agent discovery, peer message delivery and acknowledgement; a single DB-backed real multi-Agent browser E2E remains outstanding.


## 2026-12-15 Azure cloud review extension（待 CI 验证）

- Static cloud review now recognizes Azure built-in Owner, Contributor and User Access Administrator role-definition IDs in addition to AWS privileged role names/ARNs, GCP public principals and Kubernetes privileged settings.
- Added a synthetic Azure Owner assignment regression fixture. This is static configuration detection, not cloud control-plane validation.


## 2026-12-15 DB-backed multi-Agent browser E2E expansion (CI pending)

- Added the API_EVIDENCE_REVIEWER built-in Agent profile with only the bounded API schema review capability; it is eligible under the API parent profile's existing allowlist and does not grant additional target scope.
- The real browser E2E deterministic loopback model now asks the API parent to delegate an independent review, executes the child through the PostgreSQL-backed Agent queue, sends an Evidence-reference-only RESULT_READY message, and verifies parent mailbox acknowledgement.
- Playwright assertions cover the persisted delegation, child Agent Run, message delivery and ACK state in the same real API + PostgreSQL + Worker Run.
- All test targets are synthetic; no live network target is contacted. Latest branch HEAD still requires the complete GitHub Actions matrix before this change is CI_VERIFIED.


## 2026-12-15 Multi-Agent E2E eligibility and browser locator correction

- GitHub Actions confirmed PostgreSQL 18 migration/integrity and Go checks pass on the previous E2E iteration; Web E2E exposed two concrete failures.
- The live API Worker log showed the API reviewer was excluded by the intended capability-subset filter: the child profile requested extra Evidence/Coverage capabilities while the parent Task's immutable capability snapshot for this fixture only grants `api.schema_review`.
- Migration 000041 and the deterministic model now limit the child profile and delegation to `api.schema_review` only. This is least privilege and matches the exact Task allowlist; it does not grant broader parent or child access.
- The deterministic model now emits the profile eligibility context on a failed lookup, making future E2E failures diagnosable from the uploaded loopback model log.
- The Runtime UI regression fixture contained two delegation cards; Playwright assertions now address the first expected card explicitly rather than applying strict single-element assertions to a multi-element locator.
- These fixes are pushed; the latest Actions run is queued/running separately. No local build or test was run. CI status remains pending until the complete latest-HEAD matrix passes.

## 2026-12-15 Web HTTPS/TLS posture evidence expansion（待阶段 CI 验证）

- Web 被动元数据能力现在从同一条已授权 HTTPS 响应中提取协商 TLS 协议、Cipher Suite、叶证书主体/签发者、有效期、签名算法、公钥算法/位数和受限数量的 SAN 元数据。
- 对 TLS 1.0/1.1、未报告已验证证书链、过期/尚未生效证书、SHA-1/MD5 签名和弱 RSA/EC 公钥生成独立观察项；这些仍是单次连接的证据观察，不直接判定漏洞。
- 不导出证书原始字节、私钥或完整证书链；不增加新的目标请求、不跟随重定向，也不扩展授权目标范围。
- 新增 TLS 协议、证书过期、弱签名和弱密钥的合成单元测试。按要求未运行本地构建或测试；等待最新 HEAD 的统一 GitHub Actions 验证。

## 2026-12-15 Kali TCP profile expansion

- Kali TCP fingerprinting now exposes two reviewed AI-selectable profiles: `tcp-top100` (default) and `tcp-top1000` (broader TCP port coverage with a longer fixed host timeout). The Agent can select only the profile identifier; executable, flags, target, port expression, retry count and timeout remain Go-controlled.
- Unknown profile values and arbitrary command/flag strings are rejected before Executor invocation. The exact authorized single-host target and existing DNS pinning / excluded-scope checks remain unchanged.
- Added static unit coverage for profile-to-argv mapping, handler enum validation and Manager propagation/result metadata. Local build/tests were not run by request; latest branch Actions must verify the pushed HEAD.

## 2026-12-15 Web TCP fingerprint Skill integration（Migration 000042）

- 新增 source-controlled 内置 Skill `web-tcp-service-fingerprint`，只在 WEB Specialist 已获准 `web.tcp_service_fingerprint` 时注入模型上下文。
- 指引明确 `tcp-top100` 默认、`tcp-top1000` 按预算/覆盖需要选择；仅传固定 profile 标识，不允许模型提供 Nmap flags、端口表达式、脚本或命令。
- 保留单一已授权目标、DNS 单 IPv4 pinning、INCLUDE/EXCLUDE 校验、固定重试/超时/资源限制。Skill 是指导文本，不授予授权，不代替 Policy Engine。
- Migration 000042 仅向 WEB_SECURITY_SPECIALIST 的 allowed_skills 幂等添加该 Skill；down migration 仅移除此条目并保留其他 Skills。
- 更新内置 Skill 数量、Migration 数量和 PostgreSQL 集成断言；未运行本地构建/测试，等待最新 HEAD Actions。

## 2026-12-15 Mobile package XML metadata expansion

- Android APK 中可解析的 XML AndroidManifest.xml 现在提取 debuggable、usesCleartextTraffic、无组件级 permission 的 exported 组件，以及敏感权限声明观察项。
- Android network_security_config.xml 增加 cleartextTrafficPermitted 与 user CA trust 配置观察项。
- iOS IPA 中 XML Info.plist 增加 App Transport Security 的 NSAllowsArbitraryLoads / NSAllowsArbitraryLoadsInWebContent 观察项。
- 仅读取小型元数据归档成员并设置 1 MiB 单成员读取上限；二进制 Android XML/二进制 plist 仍明确标记为不支持解码，不做动态执行或设备测试。
- 新增 Android/iOS 合成 ZIP 测试；Actions 曾报告一个 Skill 文案断言不匹配，已按实际指导文本修正，等待新 HEAD 统一验证。

## 2026-12-15 Multi-Agent Coverage ownership persistence fix

- 根因：Delegated child Task 是父 Task 的专业执行单元，不会在 Plan persistence 阶段创建独立 Engagement Coverage item；但子 Agent Analysis 曾接收 coverage_test_cases 并尝试提交 CoverageUpdate，导致 `coverage_items` 查询失败并回滚整个 child Task 完成事务。
- 修复：将 `parent_task_id` 加入 Agent Task context 与分析模型输入；child Agent 不再接收父级 Coverage case（仅收到空列表），系统提示明确 Coverage 由 parent planned Task 唯一持有；child 输出非空 CoverageUpdate 在 Agent 输出校验和 PostgreSQL 持久化边界双重拒绝。
- E2E deterministic Ollama fixture 对 delegated child 返回空 coverage_updates，parent 仍接收真实 coverage_test_cases 并负责最终状态更新。
- 新增父/子 Task Coverage ownership 单元测试；保留 Finding/Evidence/模型调用/工具执行结果的子 Agent 独立持久化路径。
- 之前的真实 API E2E 已复现该事务失败；此修复尚待最新 HEAD 的 Go、PostgreSQL 18、Browser E2E 验证。

## 2026-12-15 Engagement Finding deduplication and parent/child evidence merge（Migration 000043）

- 真实 API E2E 已越过子 Agent Coverage 持久化故障，随后暴露父/子 Agent 对同一候选漏洞分别创建 Finding，导致 UI 出现重复 Finding 卡片。
- 新增 Migration 000043：为 Finding 增加不可变指纹，按 Engagement + Domain + Category + 规范化标题 + 排序后的目标集合生成；历史重复记录的 Evidence 关系先合并到最早 canonical Finding，重复记录保留为 DUPLICATE 并记录原状态/原 reasoning/duplicate_of 以供审计和回滚。
- Runtime 通过 PostgreSQL 唯一索引进行并发安全的 upsert；重复候选合并 Evidence 关系，不创建第二条 Engagement Finding。父/子 Agent 仍分别保留 Task 输出、Agent Run 和证据来源。
- 真实 API Browser E2E 增加断言：父/子 Agent 产出同一候选后，Engagement Finding 卡片必须恰好一条，并且关联 Evidence 可展开。
- PostgreSQL 18 集成断言增加 fingerprint NOT NULL 列和唯一索引检查；迁移清单与 Runner 计数更新至 43。
- 之前 run #49586949821 的 Web 失败是当时 E2E 文件重复声明 locator（修复前提交）；该重复声明已移除。最新 HEAD Actions 尚待运行。

## 2026-12-15 API / Mini-program / LLM static review depth expansion

- API schema审查新增 Swagger 2 `securityDefinitions` 兼容，并检查 API Key 放入 query、HTTP Basic、OAuth implicit/password grant、未定义的 security scheme 引用，以及 HTTP server URL/scheme。均输出结构化观察项，由 LLM 结合证据判断，不直接定性为漏洞。
- Mini-program 审查现在同时读取 ZIP 内 app.json、project.config.json、project.private.config.json，合并私有设置覆盖关系，正确识别 `setting.urlCheck=false`、debug、隔离上下文关闭、requiredPrivateInfos 和 permission 声明；每个 JSON 成员限 1 MiB，并明确生产域名白名单需从平台控制台另行验证。
- LLM 配置审查的 wildcard 识别扩展到部分通配符（如 `filesystem.read_*`），不再只识别精确 `*`。
- 新增 API Swagger/OpenAPI、Mini-program ZIP 双配置和 LLM 部分 wildcard 合成测试；本轮未执行本地构建/测试，等待最新 Actions。

## 2026-12-16 API YAML / Cloud YAML / Mobile archive bounded parsing

- OpenAPI/Swagger 静态审查已支持 JSON 与 YAML，单文件最大 5 MiB，路径、方法和安全方案按稳定顺序输出，保证相同 Evidence 的模型上下文可复现。
- Cloud 配置分析已支持 JSON 与 YAML stream（最多 100 个文档，最大 5 MiB），新增 Kubernetes roleRef cluster-admin、未认证主体、privileged、allowPrivilegeEscalation、UID 0、hostPath、危险 Linux capabilities、hostNetwork/hostPID/hostIPC 与 ServiceAccount token 自动挂载观察项。
- APK/IPA 静态分析除单项 1 MiB 外，新增最多 16 个匹配元数据文件和 4 MiB 累计解压数据上限；输出读取/跳过项计数及显式限制，避免把未读取内容误认为已完成审查。
- 新增 OpenAPI YAML、Kubernetes 多文档 YAML、结构化根类型/文档数/字节上限和移动 ZIP 累计读取上限测试。尚未本地运行测试，待最新 Actions。

## 2026-12-16 Mini-program source evidence static review

- 小程序 ZIP 审查现在除 app/project 配置外，还会对 `.js`、`.wxml` 和 `.wxss` 源文件做受限静态检查：动态代码执行（eval/new Function）、疑似硬编码凭据、innerHTML/outerHTML sink、debugger 语句、HTTP URL 字面量、WebView 声明和 wx.request 调用。
- 源码检查最多读取 200 个文件、单文件 1 MiB、累计解压数据 5 MiB；超过上限、读取失败的文件计入 skipped，结果明确保持未审查。
- 只返回路径、类别和命中次数；不会把源码片段、用户输入或疑似凭据值输出到 Tool Evidence。最终风险结论仍由 LLM 基于原始 Evidence 与其他证据判断。
- 新增小程序 ZIP 源代码合成测试，要求检测七类模式且验证疑似密钥明文不进入分析结果。当前 Actions 曾发现 Cloud Kubernetes subject 识别和 APK 累计读取预算的实现偏差，已修正，最新 HEAD 等待验证。

## 2026-12-16 LLM application configuration review depth expansion

- LLM 配置审查现在支持单文档 JSON/YAML（最大 5 MiB），并对 tools/functions/toolDefinitions 递归检查高影响能力面：shell/命令执行、Python/代码解释器、文件写入、数据库/SQL、HTTP 请求、浏览器和计算机控制等。
- 新增 system/developer prompt 信任边界观察项，检查提示是否明确把检索文档、工具结果和用户提供内容视为不可信数据；工具能力命中只是配置级观察，不直接定性为漏洞。
- 输出的 Prompt 摘录在进入模型上下文前脱敏 API Key、secret/password/token/client secret、Bearer token、URL query 凭据及 PEM 私钥块；同时标记 `UNTRUSTED_CONFIGURATION_DATA`，不将上传 Prompt 作为系统指令。
- 新增 YAML 工具声明、工具高影响能力、缺少信任边界、HTTP Endpoint 和提示中凭据脱敏回归测试。之前的 Go 失败来自旧提交仍在使用双重转义的脱敏正则；已修正并在最新 HEAD 排队验证。

## 2026-12-16 LLM configuration redaction verification and Cloud IAM action review

- LLM JSON/YAML configuration增强及凭据脱敏正则已在 Actions run `49674401240` 验证通过：Go、Python、PostgreSQL 18 和真实 API/browser E2E 四项均成功。
- Cloud 静态审查扩展 AWS/GCP/Azure 高影响 IAM Action 观察：PassRole、身份策略附加/修改、Access Key/Login Profile 创建、Role Assume、GCP Service Account/IAM Policy 修改、Azure Role Assignment/Definition 修改；另识别 Secrets Manager/SSM/KMS secret read/decrypt 与 S3/GCS/Azure Blob write/policy 更新。
- 这些仅是权限动作观察项，必须结合 Effect、Resource、Condition、身份信任关系和实际授权路径分析，不直接视作可利用漏洞。新增合成策略回归测试；最新云动作变更等待统一 Actions。

## 2026-12-16 Web well-known passive resource review（Migration 000045）

- 新增 `web.well_known_resource_review` 固定路径被动观察能力，并注册到 Web Specialist：每次只允许选择 `security.txt`、`robots.txt`、`sitemap.xml` 之一，对同一精确授权 IP/DOMAIN/SUBDOMAIN 发送一次 HTTPS GET。
- 请求目标路径由 Go 枚举固定构造，拒绝自定义路径、URL/API_ENDPOINT target、查询参数、凭据和目标扩展；不跟随重定向、不爬取、不访问清单中的 URL。
- 读取上限 128 KiB；只保留 HTTP 状态、选定头、SHA-256 和结构计数；不回传 contact、robots 路径或 sitemap URL。`security.txt` 字段名还做 ASCII allowlist 清理，防止污染模型上下文。
- 新增 Migration 000045、可回退 SQL、Web Skill、Tool Registry handler、Skill allowlist 与 PostgreSQL 注册集成断言；Go 合成测试覆盖固定路径、禁止重定向和数据值脱敏。
- 最近阶段 Actions：Run `49674980677` 对应 Cloud IAM/LLM 阶段四项全绿；Run `49675542827` 的 Go/Python 已通过，PostgreSQL 18 与 browser E2E 当时仍在运行。后续新 HEAD 尚待验证。

## 2026-12-16 API Safe Endpoint Probe 与 Android Manifest 语义审查

- 新增 API Safe Endpoint Probe：Capability `api.safe_endpoint_probe`，固定为单个 Task 授权的 `API_ENDPOINT:https://...` 执行一次无凭据 GET；不携带 Cookie/Token/查询参数/Body，不跟随重定向，不发现路由、不执行状态变更方法。
- 响应仅保留状态码、选定安全响应头、有限 JSON 顶层键名、TLS/HTTP 被动观察和响应体 SHA-256；不保存原始响应值，256 KiB 截断边界明确记录。
- Handler 已注册到 Builtin Tool Registry；Migration 000044 注册 Tool / Tool Version / Capability Mapping，并为 API_SECURITY_SPECIALIST 绑定对应 Skill 和能力。
- 新增 API Safe Endpoint Probe Skill，明确该能力是独立动态观察，与静态 OpenAPI/Swagger 审查分离；LLM 负责结合 Schema、Evidence 和运行观察进行漏洞判断，不把 2xx 自动判定为越权。
- 新增 Go 单元测试覆盖精确 HTTPS 目标格式、单请求、响应值不落盘、禁止参数扩权、禁止跟随重定向；PG18 集成测试断言 Migration 注册、Profile allowlist 和 Tool Mapping。
- Android APK 静态审查新增 Binary XML Manifest 解码，读取 package、minSdk/targetSdk、exported 组件、权限声明和 debuggable 标志；不依赖仅能读取明文 XML 的不完整实现。
- GitHub Actions Run #49677196651 的 Go、Python、PostgreSQL 18 均成功；Web E2E 在 API 启动阶段失败，日志证实为新增 androidbinary v1.0.6 缺少 go.sum 记录。已从公开 Go 生态仓库交叉核对并补入模块及 go.mod checksum，修复提交 `977bb8d3ae996bf2617179acd39c998040b66120`；该提交的 Run #49681101191 尚在运行。
- 本轮遵循要求未在本地构建或运行测试；以 GitHub Actions 最新 HEAD 结果作为后续验收依据。

## 2026-12-16 补充：移动 Manifest 元数据与 Tool Gateway 跨类型排除

- Android Manifest 审查现在同时输出包名、版本 Code/Name、minSdk/targetSdk、debuggable、明文流量开关、组件类型计数、导出组件数量和权限声明数量；对 XML 与 Binary XML 使用同一语义提取路径，并限制解码后的 Manifest 不超过 1 MiB。
- API 动态探测响应进一步限制 JSON key 名长度、Content-Type 长度和响应体采样长度；响应体截断时哈希范围标记为 captured_prefix，且不将截断 JSON 误报为可解析对象。
- API Safe Endpoint Probe 明确受当前公共网络出站 HTTP Transport 限制：仅 public-routable HTTPS host 可用；private/loopback/link-local 需要后续独立的 scope-aware isolated executor，本能力不会尝试访问。
- Tool Gateway 授权排除逻辑补齐 DOMAIN/SUBDOMAIN 与 URL/API_ENDPOINT 的跨类型重叠判断、URL path 前缀重叠判断，以及 IP/CIDR 网络重叠判断，避免精确 API Endpoint 被父域 EXCLUDE Scope 漏掉。
- 新增 Tool Gateway 跨类型 Scope 单元测试，覆盖 DOMAIN 排除 API_ENDPOINT、URL 路径、CIDR/IP 和排除后不再保留授权引用。
- 最新代码提交等待 Actions；本轮未执行本地构建/测试。


## 2026-12-16 追加研发记录：AI-led Capability Selection 与动态预算语义校正

- Planner 与 Go 计划校验不再强制每个领域 Task 包含预设的被动审查 Capability；AI 可根据目标、当前证据、风险和预期信息增益选择任意已注册且可执行的授权 Capability。
- 计划校验继续验证 Capability 已启用、存在活动 Tool Version、基础 Agent Profile 具备相应能力，并逐项校验精确授权 TargetRefs；本次修改没有放宽 Scope 或 Policy Engine。
- 移除计划 Task 数、每个 Task 的 Capability 数、Completion Criteria 数和 TargetRefs 数的固定代码上限；保留非空、唯一性、字段格式、依赖无环及精确授权范围校验。
- 动态 Agent 资源预算不再被基础 Profile 的历史默认值限制；未配置或为 0 表示无该项配置上限，显式正数 Operator 预算仍为权威上限，Runtime 与 Parent 剩余预算继续独立执行。
- 新增 AI Capability Selection 单元测试、动态 Agent 预算策略单元测试，以及 PostgreSQL 18 集成场景：API Task 可只选择已注册的 R1 API Safe Endpoint Probe，而不附带 API Schema Review 被动基线。
- Planner 提示词与预算校验规则已同步；本阶段代码已推送到 integration/v1.0-consolidated。该阶段最新提交尚未取得对应 GitHub Actions 成功结果，不能标记 CI_VERIFIED。


## 2026-12-16 Runtime unlimited-budget semantics, retry recovery, and user Run cancellation

- 统一 Runtime 零值预算语义：未配置或为 0 表示不限，正数才是显式上限。Run 预算计数器缺省时写入规范零值，不再使用 `MaxInt64` 伪装无限额度；Task 模型调用预留与 Coverage `REPLAN_COUNT` 消费均识别 `max_amount=0`。
- 修复 Task Worker Lease 过期接管：`max_retries=0` 不再阻止其他 Worker 重新领取过期 Task；显式正数仍按配置重试次数限制。
- Agent 委派对未配置父级预算使用零值无限剩余额度；删除固定 40 个可委派 Agent Definition 的 SQL 截断，AI 能看到全部满足领域、能力和授权约束的专家定义。
- 真实 API E2E 的协作夹具不再把 `API_SECURITY_SPECIALIST` 写死为唯一父角色，而是根据 API 领域和实际可委派角色目录触发独立专家委派；确保测试覆盖 AI 可选择不同合格 Agent Profile 的路径。
- 新增用户主动取消整个 Runtime Run 的后端事务、HTTP API 与工作台操作：取消原因必填并校验 CSRF；原子停止未完成 Task、Agent、后代 Delegation 与消息，释放运行租约和未结算预留，完成 Manual Console Turn，写入 Activity 与系统审计；已完成 Evidence/Finding 保留。
- 新增 Run 取消 API 的 CSRF、成功响应与终态冲突测试，以及 PostgreSQL 18 queued Run 取消、审计持久化和重复取消测试。
- PostgreSQL Runtime 集成测试的预算耗尽场景现在显式配置 Run 级上限，不再把未配置预算误当成隐式限额；配置值留在测试夹具，不进入生产默认预算。
- 目标分支已推送。最新 HEAD 的 GitHub Actions Run 尚处于 pending；未执行本地构建或测试，不能标记 CI_VERIFIED。


## 2026-12-16 Run-wide cancellation and CI fixture alignment

- Run-wide cancellation现在要求 Run Owner 或 `assessment.execute` 权限；不把只读 `project.read` 用户提升为可中止测试任务的主体。授权检查与 Run 行锁在同一 PostgreSQL 事务内执行。
- 取消操作会统一终止未完成 Task / Agent / Delegation / Agent Message，并进一步将运行中的 Tool Run 标记为 `CANCELLED`、将活动 LLM Invocation 标记为 `CANCELLED`、关闭未完成 Agent Execution Step、撤销待处理 Approval；同时释放 Run/Task Lease 和未结算 Runtime Budget Reservation。
- 对整个 Run 取消时使用可空 UUID 过滤器，避免空 Task ID 被 PostgreSQL 误解析为 UUID；Task 失败触发的 Runtime 级取消仍排除已经终态失败的 Task。
- Run 取消的前端工作台操作、CSRF API、`assessment.execute` 服务端校验、Activity 事件和系统审计已接通；PG18 集成测试覆盖排队 Run 和持有活动 Task/Agent Lease 的 Run。
- 真实 API E2E 协作模拟器已将 Domain/Role 元数据归一化，不依赖 API 专家父 Agent 的固定 Profile 名称；仍要求实际 eligible Agent Role 列表包含独立 API Evidence Reviewer。
- PostgreSQL 集成测试中 Message Delivery Retry Exhaustion 现在显式设置 `max_attempts=1`；Agent 执行主链路测试显式配置足够的 Task/Run 测试预算，生产环境默认预算保持不设上限。
- 最新代码已推送；最新 HEAD 对应 Actions 尚待验证。未执行本地构建或测试，不得标记 CI_VERIFIED。


## 2026-12-16 Migration 000057：移除全部内置 Agent Profile 隐式预算

- 审查发现 Migration 000056 的内置 Profile 名单遗漏了 `SUPERVISOR`、`PLANNER_SPECIALIST` 和后续新增的 `API_EVIDENCE_REVIEWER`，这些 Profile 仍可能把历史 `budget_defaults` 作为隐式 Task 上限。
- 新增 Migration 000057：对所有全局、非动态的内置 Agent Profile 将全部规范预算键归零；Profile 只描述角色与能力，不再施加资源上限。实际预算只能来自 Operator/Runtime/Task 的显式配置，零值表示不限。
- 新增 down migration，恢复 000056 后仍保留正数历史值的 Supervisor、Planner Specialist 与 API Evidence Reviewer 原始默认值；不回滚 000056 已清零的领域专家 Profile。
- Migration Runner 预期数量更新为 57；PostgreSQL 18 Migration 集成测试新增断言，所有全局静态内置 Profile 的规范预算键均不得包含正数隐式上限。
- 最新代码已推送；最新 HEAD 对应 Actions 尚待验证。未执行本地构建或测试。

- 补充修复 Evidence 上下文读取：`AgentTaskWorker` 默认 `EvidenceLimit=0` 表示不限，但 Engagement Evidence Repository 原先使用 `LIMIT 0` 返回空列表；现改为 `LIMIT NULLIF(limit,0)`，与 Task Evidence、Knowledge、Memory 和 Agent Message 的零值语义一致。PostgreSQL Runtime 集成测试新增断言，零值会加载全部 Engagement Evidence。

## 2026-12-16 追加：零值不限、Agent Profile 身份与 E2E 模型契约

- 新增 Migration 000058，将历史 `AGENT_COUNT` / `CONCURRENCY` 计数器中的 `MaxInt64` 无限哨兵归一化为 `0`；Runtime 新计数器也以零值初始化，并在 `max_amount=0` 时按不限处理。集成测试验证未配置的 Agent 数量与并发上限均为零。
- 资源预算进一步收敛为 Operator-only：基础 Profile 默认值和模型自行提议的正数不再创建资源上限；只有显式正数 Operator 配置才生效。委派子 Agent 继承父 Task 的完整剩余额度，父级未配置则子级保持零/不限。测试覆盖模型提议不能缩小或制造预算上限。
- 修正 Agent 决策上下文：`decision_round_limit=0` 表示不限，不再错误地把第一轮标记为 `post_delegation_review`；Agent Decision 与 Evidence Analyst 请求均显式携带实际 `agent_profile_name`，避免静态子 Agent 被误识别为父 Agent。
- 更新 Ollama E2E Mock：兼容只有一个消息的合法请求，并按结构化 Agent Profile / 请求字段识别 Planner、Agent Decision 与 Evidence Analyst；允许零起始决策轮次。
- Model Gateway Provider HTTP 错误现在包含经过脱敏和长度限制的响应摘要，便于定位模型供应商错误而不直接暴露常见凭据。
- 当前 HEAD 的 Go、Web E2E 与 PostgreSQL 18 验证仍以最新 Actions 结果为准；未执行本地构建或测试。

- PostgreSQL Runtime 集成测试同步更新：无 Operator 配置的 Planner Task 必须保持 `max_tool_calls=0`、`max_model_calls=0`；显式配置父 Task 预算时，委派子 Task 继承完整剩余额度，不再采用模型自行提议的更小正数作为隐式上限。

- 动态 Agent 集成断言已同步调整：Planner 模型提出的 `budget_defaults` 不再形成隐式上限；未配置 Operator 预算时，动态 Agent 的 ExecutionLimits 与 AgentBudget 均保持零/不限，同时保留 Profile、Skills、授权范围和恢复检查点。
- E2E Mock 进一步覆盖工具调用被阻断后的动态处理：Agent 不会无限重复同一阻断调用，而是把阻断原因和已有 Evidence 交给父 Agent，允许父 Agent重新规划；测试日志记录 Profile、决策轮次、能力调用结果与 Evidence 引用。

- E2E Mock 对阻断结果采用有界响应：子 Agent 将阻断原因和已有 Evidence 引用回传父 Agent，不重复执行同一阻断调用；Evidence Analyst 可在无新 Tool Evidence 时审查已有 Evidence，但不会凭空生成 Evidence 引用。结构化消息保持 `agent_message_v1` 契约。

- Tool Gateway 预算语义已同步：`task_budgets.max_tool_calls=0`、`runtime_budget_counters.TOOL_CALLS.max_amount=0` 均表示不限；预留与提交阶段都允许零值不限，显式正数上限仍由数据库原子条件执行。PostgreSQL Runtime 集成场景现在将 Tool Calls 与 Agent Concurrency 同时恢复为零值不限，并要求 `api.schema_review` Tool Run 成功完成。


## 2026-12-16 LLM Endpoint Probe response metadata bounds

- LLM Endpoint Probe 的响应头与 Content-Type 原先直接写入 Evidence 输出，未统一使用响应元数据长度限制。
- 现对允许输出的响应头值应用 `safeExcerpt(..., 1024)`，并对独立 `content_type` 字段应用 256 字符上限（截断时附加一个省略标记）；响应体仍只保留哈希、大小和 JSON 顶层键名，不保存原始响应值。
- 扩展合成回归测试，使用超长 Server 与 Content-Type 响应头，断言输出字段保持在各自字符上限内，且正确容纳截断标记。
- 本轮只进行源码静态检查并通过 GitHub API 推送；未在本地构建或运行测试。该提交的 Actions 结果须在阶段统一验证时确认。

- 首轮 Actions 的 Go 单元测试指出 `safeExcerpt` 会在达到字符上限时额外附加 Unicode 省略标记；已将回归断言修正为按 Unicode 字符计数，避免把 UTF-8 字节长度误判为超限。该修复尚待后续 Actions 验证。


## 2026-12-16 API response JSON shape resource bounds

- [x] Bound structural JSON evidence independently of response byte limits: maximum 256 nodes, nesting depth 12, 64 object keys per object and 32 sampled array items.
- [x] Record omitted key/item/node counts while preserving deterministic key ordering and excluding all scalar values.
- [x] Bound top-level JSON key inventory to the same 64-key limit.
- [x] Add synthetic regression coverage for large arrays, wide objects, deeply nested JSON and scalar-value non-retention.
- [ ] Latest GitHub Actions verification pending; no local build or tests were run.


## 2026-12-16 API response metadata design correction

- GitHub Actions Run #49762104316 exposed that the existing API probe contract explicitly tests no fixed ceilings for JSON shape depth/node count and top-level key inventory, and preserves every array item in the parsed response.
- Reverted the attempted fixed 256-node / depth-12 / 64-key / 32-item truncation. These hard-coded structural ceilings conflict with the existing dynamic-budget design and are not retained.
- API response capture continues to use the Tool Gateway's configured per-tool MaxOutputBytes; when the operator configures no output ceiling, the handler does not invent an additional fixed structural ceiling.
- A future bounded-shape implementation must consume an explicit operator/runtime-configured metadata budget, with zero retaining the documented unlimited semantics, and must preserve the full-shape behavior when no such budget is configured.
- The follow-up CI run after this correction remains pending.


## 2026-12-16 追加研发：Project Memory 管理与生命周期

- [x] 为项目工作台新增“记忆管理”：选择项目后读取 Project/Run/Task/Turn Memory 与候选记忆；服务端以 `project_id` 限定数据，Global Memory 不进入项目管理响应。
- [x] 新增项目 Memory 查询及 Candidate 查询 API；读取记录和 Candidate 时向 `memory_access_logs` 写入用户 READ 审计。
- [x] 新增候选记忆批准/拒绝 API：人工决策分别把记录状态转为 ACTIVE / INVALIDATED，追加不可变 `memory_versions` 版本并写入 UPDATE 审计；操作要求项目管理权限与 CSRF。
- [x] 新增 Memory 版本历史 API 与 UI；读取历史版本也写 READ 审计。
- [x] 新增 ACTIVE Memory 的 ARCHIVED / INVALIDATED 状态操作：必须填写原因；服务端在事务中锁定记录、更新状态和版本、追加版本快照，并写入 ARCHIVE / INVALIDATE 审计。
- [x] 新增 Go 服务层权限/项目范围/读取审计测试；CI 专用 E2E Seed 在专用项目创建审批与拒绝两个真实 PostgreSQL Memory Candidate，浏览器验证项目隔离、CSRF 拒绝、批准、拒绝、版本历史与归档。
- [ ] 最新提交 `db5b2e5` 的 GitHub Actions 正在排队；前一提交 `9b03df8` 的 Go 与 PostgreSQL 18 Job 已通过，Web E2E 暴露 Playwright `page.evaluate` 多参数调用错误，已改为传递单个对象参数，等待新 SHA 重新验证。
- [x] 项目 Memory 有效期设置/清除 API、管理 UI、变更原因、权限校验、不可变版本快照和事务审计已接入；Agent 检索排除已到期记录。
- [ ] Memory 整体仍为 PARTIAL：到期状态物化/清理、全局/跨项目 Memory 管理、摘要与压缩、冲突消解、长期保留策略和完整生命周期浏览器验收尚未全部实现。


## 2026-12-16 追加研发：项目 Memory 关系生命周期

- [x] 新增项目级 Memory 关系边，支持 RELATED_TO、SUPERSEDES、CONTRADICTS、DERIVED_FROM、DUPLICATES。
- [x] 关系创建、移除/重新启用必须填写原因；变更人、变更原因、时间和状态保留在关系记录中。
- [x] 服务端校验项目管理权限、禁止自关联，并在事务中锁定两个 ACTIVE 端点。
- [x] 数据库使用复合外键强制关系两端与 project_id 属于同一项目，不能只依赖应用层检查。
- [x] 关系创建/状态变更与两端 Memory 的 WRITE/UPDATE access log 在同一事务提交；读取关系记录时审计源与端点的 READ。
- [x] 管理界面支持关系类型、原因、查看和移除；浏览器 E2E 覆盖创建、移除与历史状态保留。
- [x] PostgreSQL 18 集成测试覆盖同项目关系成功、跨项目端点被复合外键拒绝。
- [ ] 最新 Go / PostgreSQL 18 / Web browser E2E Actions 仍以最新 HEAD 的工作流结果为准；未执行本地构建或测试。
- [ ] 该功能仅是项目级显式知识关系管理，不代表完整 Memory 自动冲突发现、时效衰减、合并建议和图检索能力已完成。


## 2026-12-16 追加研发记录：iOS Privacy Manifest 静态审查

- `mobile.app_structure_review` 现在会在 IPA/APK ZIP 归档中识别 `PrivacyInfo.xcprivacy`，解析 iOS Privacy Manifest，并输出 tracking 声明、tracking domain 数量、collected data type 数量和 accessed API category 数量。
- 对声明 tracking 但没有 tracking domain 的配置增加独立观察项；不输出域名或数据类型原始值，避免把清单内容误当作运行时事实。
- 增加自生成 IPA 测试样本，覆盖二进制 plist 的 Privacy Manifest 解析和统计字段。
- Mobile Skill 已同步该能力提示；仍然只是静态包分析，不代表 iOS 设备运行、动态行为、签名链或网络通信已经验收。
- 本阶段代码已推送；最新 HEAD 的 GitHub Actions 尚待统一验证。P13 仍为 PARTIAL，V1.0 保持 NOT READY。


## 2026-12-16 追加研发记录：测试活动领域默认范围

- 新建 Engagement 时，前端默认勾选六个评估领域，避免仅因 UI 默认值而遗漏 APP、小程序、云或 LLM 评估范围。
- 领域勾选仅表示本次评估纳入哪些领域，不定义执行顺序或固定扫描流程；表单明确提示 AI 根据目标、证据和不确定性自主选择能力与工具。
- 用户仍可按实际授权范围取消不适用领域；授权 Scope 和 Policy Engine 继续决定可执行边界。
- 该项是前端默认值与交互提示调整，尚待本阶段浏览器回归验证；不代表六领域实战能力已经完整。

### AI Planner R2 能力可见性与策略审批边界修正

- Planner 的可执行 Capability 目录和计划校验已从仅允许 `READ_ONLY/R0`、`CONTROLLED_ACTIVE/R1` 扩展为同时允许匹配的 `STATE_CHANGE/R2` 能力。
- R2 仅进入 AI 的候选能力目录，不代表自动授权或自动执行；运行时 Policy Engine 仍要求精确操作 allowlist、单次操作审批、请求与目标指纹匹配、审批有效期及已验证回滚快照。
- R3、未知风险等级及 effect/risk 不匹配仍不能进入 V1.0 可执行规划目录；拒绝服务、凭证攻击和破坏性/不可逆操作的既有拒绝规则不变。
- 新增/更新规划能力分类与 Planner 提示词测试，覆盖 R2 可规划但必须经过策略审批的语义。
- 本项完成代码静态自检并推送；未执行本地构建或测试，GitHub Actions 尚在运行，不能视为 CI 已通过。

### Finding 去重归并与 Evidence 引用规范化

- 修复同一 Engagement 内相同 Finding 指纹发生冲突时仅更新时间、不归并后续独立 LLM 裁决状态的问题。后续有效裁决现在可以将候选/待复核/已拒绝记录推进到新的裁决状态；既有 CONFIRMED、DUPLICATE、ACCEPTED_RISK 记录不会被未裁决候选覆盖或降级。
- Finding Candidate 与 Finding Judge 的 Evidence ID 在持久化前统一去除首尾空白，并拒绝空值和规范化后的重复 ID；证据校验、判断引用和关系表写入使用同一规范 ID。
- 增加 Evidence 引用规范化单元测试，覆盖空白、重复和空列表。
- 已对 PostgreSQL upsert 的状态迁移 CASE、证据 ID 规范化顺序及关系写入引用进行静态检查；未执行本地构建或测试。GitHub Actions 尚未完成。


## 2026-12-16 Agent 委派恢复结果归并修复

- 父 Agent Checkpoint 中若已存在某个委派的旧结果，恢复流程现在会以数据库最新委派状态原位替换旧快照，而不是因 Delegation ID 重复而跳过更新。
- 覆盖失败/运行中结果转为完成、失败结果携带最新部分 Evidence、Evidence 引用去重，以及相同终态重复回放保持幂等。
- 该修复避免子 Agent 恢复成功后，父 Agent 仍基于陈旧失败结果进行证据分析和动态重规划。

- 委派结果中的 Evidence ID 统一去除首尾空白、过滤空值并去重，避免非规范引用导致父 Agent 读取证据失败；同时兼容 JSON 解码后的数组和内部字符串数组。
- 本次仅进行 GitHub 源码静态检查；未执行本地构建或测试，最新提交的 GitHub Actions 结果以实际运行状态为准。

## 2026-12-16 Agent 委派深度策略一致性修复

- 委派树数据库读取不再使用 Repository 默认预算中的固定 AGENT_DEPTH 截断；读取完整、无循环的持久化委派谱系。
- 实际等待/执行范围仍由当前 Runtime Run 的 BudgetPolicy 在 Agent Worker 展开树时统一执行深度约束，避免数据库默认值与单次 Run 动态策略冲突。
- 递归 CTE 增加路径环检测，防止异常父子关系造成无限递归；父取消清理仍能读取并取消完整后代树。
- 不新增预算硬编码；零深度继续表示未配置深度上限。

- 委派等待循环复用 Agent Worker 配置的 PollInterval，不再单独使用固定 250ms 轮询间隔；轮询节奏属于运行配置，不作为任务预算或执行轮数上限。


## 2026-12-16 Agent 消息重试退避溢出边界修复

- NACK 指数退避现在先将指数限制在可计算范围，再执行幂运算并应用 900 秒延迟上限，避免极大投递次数导致 PostgreSQL `power()` 中间结果溢出。
- 保持既有语义：`max_attempts=0` 表示不限制投递次数；正数仍由持久化策略限制；租约所有者与 generation 继续阻止旧 Worker 修改新一轮投递。
- 本项仅做 GitHub 源码静态检查，未执行本地构建或测试；等待阶段性 Actions 统一验证。


## 2026-12-16 Agent 委派取消树完整性修复

- `CancelAgentDelegation` 不再用 Repository 默认 `AGENT_DEPTH` 截断后代查询；取消事务会锁定并处理完整的持久化后代委派树，与当前 Run 的动态深度策略保持一致。
- 递归 CTE 使用路径数组防止异常委派环导致无限递归；按深度逆序处理节点，先关闭更深层的活动委派和 Task。
- 该修复只移除错误的数据库读取截断，不放宽创建/执行阶段的当前 Run 授权、预算或策略边界。


## 2026-12-16 Runtime 工作台消息时间线去重

- 移除 Runtime Run 详情中重复渲染的第二份 Agent 消息协作时间线，保留信息更完整的主区块（发送/接收 Agent、消息类型与状态、Correlation、委派关联、投递次数、ACK 时间、错误摘要、Schema、结构化内容及信任分类）。
- 项目活动时间线与 Runtime 详情仍各自承担不同职责：前者提供跨 Run 项目事件流，后者展示单次 Run 的详细协作消息，不互相替代。
- 当前仓库未发现独立 Web 组件测试文件；本次仅进行 GitHub 源码静态检查，未执行本地构建或测试。


## 2026-12-16 Agent Console 列表查询分页边界修复

- 修复 PostgreSQL Agent Console 的 Conversation、Message、Turn 列表方法接收 `limit` 却未应用到 SQL 的问题；三个查询现按最新记录排序后在数据库侧限制返回行数。
- 增加 Repository 层列表限制归一化：非正数使用调用方默认值，过大值按对应列表 API 的最大值收敛，避免绕过 HTTP 参数解析直接调用 Repository 时无界读取。
- Message 与 Turn 查询仍先取最新 N 条，再反转为前端所需的时间正序；不会因分页限制而返回最旧记录。
- 新增 `normalizeAgentConsoleListLimit` 单元测试，覆盖默认值、负值、正常值、上限和异常参数组合。未执行本地构建或测试。


## Agent Console message idempotency and Turn recovery

- Human-message requests now restore the original persisted message and Control Turn when the same non-empty `Idempotency-Key` is retried with identical content. The conversation row lock serializes concurrent requests, and migration `000062` adds a partial unique index as a database-level duplicate guard.
- Reusing one key with different instruction content returns a dedicated HTTP 409 conflict instead of silently accepting a different command.
- Idempotent retries preserve the persisted Control Turn status rather than regressing an in-progress or terminal Turn to `PLANNING`. If the original Runtime start failed before a Run existed, the retry returns the durable failed Turn; a new key is required to create a new attempt.
- Added PostgreSQL integration coverage for same-key/same-content replay, stable Message/Turn/Runtime Run identity, and same-key/different-content rejection. This coverage is committed but has not been executed locally, per the requested workflow.
- The Web composer now retains the same idempotency key after a failed submission attempt when the conversation and instruction text are unchanged; changing either creates a fresh key. This makes the backend retry guarantee reachable from the actual UI instead of generating a new key on every click.
- Start-failure compensation now marks a Control Turn failed only when no Runtime Run was committed for that Turn. A post-commit read/response error can no longer overwrite an already-created active Run with a false terminal failure; the integration test covers this late-error boundary.


## Agent Console lifecycle consistency: event replay and cancellation

- The repository already had a conversation-wide event sequence implementation in migration `000023_add_conversation_event_sequence`; no replacement schema migration is needed. Added PostgreSQL integration coverage that inserts events for two different Control Turns in one conversation and verifies the shared cursor advances monotonically.
- Manual Console terminal finalization now treats an already-terminal Control Turn as authoritative. Duplicate Runtime completion callbacks no longer append another Assistant response or duplicate terminal event.
- Runtime-wide cancellation now advances all associated non-terminal Control Agent Dispatch records to `CANCELLED` in the same transaction as Agent/Task/delegation cancellation. The Console no longer leaves queued or running dispatch cards behind after the parent Run is cancelled.
- Parent-driven specialist delegation cancellation now also closes associated Control Agent Dispatch records and, for Manual Console Runs, appends an `AGENT_DELEGATION_CANCELLED` event to the Control Turn stream in the same transaction. This keeps the visible dispatch tree and replayable event stream aligned with the authoritative child Agent/Task state.
- Agent Console Dispatch listing now enriches persisted Dispatch rows from their authoritative Agent Run and Agent Delegation records. Delegated Agent rows retain their parent Agent Run ID, Delegation ID, and depth even when a Control Dispatch row already exists; the fallback Delegation row remains only for proposals without a materialized Agent Run. This restores the actual dynamic parent/child structure instead of rendering delegated specialists as unrelated root Agents. Added PostgreSQL integration coverage that creates a synthetic parent Agent, child Agent, Delegation and child Dispatch, then verifies the API returns exactly one child Dispatch with the correct parent ID, Delegation ID and depth.
- Added PostgreSQL integration coverage for monotonic conversation event sequence allocation, Runtime-wide Dispatch cancellation, and delegated Dispatch/Control Turn event cancellation. These tests have been committed but not executed locally, as requested.

## 2026-12-16 Agent Console Conversation-wide event cursor consistency

- Added Migration 000063 with a monotonic `conversation_sequence_no` for every event in a Conversation; existing events are backfilled deterministically and protected by a per-Conversation unique index.
- Human-message receipt, Runtime event append, and start-failure events now persist both the per-Turn `sequence_no` and Conversation-wide replay cursor.
- Conversation-wide cursor allocation is serialized with a transaction-scoped advisory lock, preventing concurrent events from different Turns from receiving the same cursor; replay continues to use the Conversation-wide cursor.
- This is a source-level implementation update only. No local build, test, or GitHub Actions result is claimed; the migration and event lifecycle remain pending the next unified Actions validation.
- Replayed cancellation of an already-CANCELLED delegation now returns without rewriting descendants or publishing duplicate Runtime / Console cancellation events; the existing PG integration scenario asserts exactly one Control Turn cancellation event after repeated requests.

## 2026-12-16 Agent Console WAITING_FOR_USER lifecycle consistency

- Corrected the active-Turn gate: `WAITING_FOR_USER` is a nonterminal state and now blocks a second human instruction until the current Turn resumes or terminates.
- Updated the Agent Console UI active-state set so waiting-for-user Turns remain visible as active and the composer cannot submit a conflicting second Turn.
- Added Migration 000064 to rebuild the active-Turn lookup index with `WAITING_FOR_USER` included.
- Extended the PostgreSQL integration scenario to transition a Turn into `WAITING_FOR_USER` and assert that a second message is rejected with `ErrTurnActive`.
- Source-level static inspection only; no local build/tests or Actions success is claimed.


## 2026-12-16 Agent Console Runtime/Turn lifecycle reconciliation

- Agent Console Turn 查询现在以关联 Runtime Run 的权威状态计算对外生命周期状态：CREATED/QUEUED → QUEUED、INITIALIZING → DISPATCHING、WAITING_APPROVAL → WAITING_FOR_APPROVAL、WAITING_USER → WAITING_FOR_USER、PAUSED/CANCELLING 保持可见，SUCCEEDED/FAILED/BUDGET_EXHAUSTED/CANCELLED 映射为对应终态。
- 该映射用于 ListTurns/GetTurn 的统一扫描路径，避免 Runtime 已暂停、等待审批/用户或已结束，而 Console 仍展示旧 Turn 状态。
- 新消息活动 Turn 防重入检查除检查 Control Turn 状态外，也检查关联 Runtime Run 的全部非终态状态，避免 Runtime 活跃但 Control Turn 状态滞后时创建并行指令。
- 新增状态映射单元测试，覆盖排队、初始化、规划、运行、等待审批、等待用户、暂停、取消中、成功、失败、预算耗尽、取消及未知状态回退。
- 本轮仅进行 GitHub 源码静态检查并推送；未在本地构建或执行测试，Actions 结果留待阶段统一验证。


### Agent Console SSE 重连快照恢复与事件批量刷新

- EventSource 首次连接及自动重连成功时，重新读取消息、Turn 和当前 Agent Dispatch 持久化快照，弥补断线期间没有新 SSE 事件但 Runtime 状态已经变化的显示滞后。
- 历史事件回放期间不再为每条事件立即发起一组消息/Turn/Dispatch 查询；采用短窗口合并刷新，避免一批历史事件触发大量重复 API 请求。
- Conversation 切换或 SSE Effect 清理时关闭连接并清理待执行刷新，避免旧会话的延迟刷新覆盖当前会话状态。
- 仅进行源码静态检查；未在本地构建或运行测试。

- PostgreSQL 18 集成场景新增反向不一致回归：人为将 Control Turn 标记为 FAILED、保持关联 Runtime Run 为 QUEUED，验证读取仍显示 QUEUED，且第二条人工指令仍被 ErrTurnActive 拒绝；随后恢复合成 Turn 状态。


## 2026-12-16 Agent Console 过期 Agent Attempt Dispatch 终态修复

- Task 租约过期并创建新的 Agent Run 恢复尝试时，同一事务将旧 Agent Run 对应的 Console Dispatch 从活动状态关闭为 FAILED，避免旧尝试永久显示 RUNNING。
- Dispatch 列表读取兼容历史不一致记录：若关联 Agent Run 的权威状态为 TIMED_OUT，则 API 状态投影为 TIMED_OUT，即使旧 Dispatch 行尚未同步；前端已有“超时”状态标签。
- PostgreSQL 18 集成回归构造 Agent Run=TIMED_OUT、Dispatch=RUNNING 的旧数据组合，验证列表返回 TIMED_OUT，同时保留父 Agent、Delegation ID 与深度关系。
- 本轮仅做源码静态检查并推送；未在本地构建或执行测试。


## Agent Console Agent Attempt 恢复谱系可视化

- Agent Dispatch API 新增 `resumes_agent_execution_id`，从权威 `agent_runs.resumes_agent_run_id` 读取本次执行恢复自哪个旧 Agent Attempt；委派回退行没有实际 Agent Run 时返回空值。
- Agent Console 的 Agent 树现在同时展示父 Agent / Delegation 深度和恢复来源，区分动态专家委派关系与同一 Task 的重试/检查点恢复关系。
- PostgreSQL 18 集成场景构造已超时的前次 Agent Run 与指向它的恢复 Agent Run，验证 Dispatch 同时保留父 Agent、Delegation ID、深度及恢复来源。
- 本轮仅进行源码静态检查；未在本地构建或运行测试。

- Dispatch 状态展示进一步改为优先投影 Agent Run 的权威生命周期：WAITING_APPROVAL、WAITING_MODEL、WAITING_TOOL、PAUSED 及 COMPLETED/FAILED/CANCELLED/TIMED_OUT/QUARANTINED 不再被旧 Dispatch 状态覆盖；前端补齐等待模型、等待工具和隔离状态中文标签。


## Agent Console Retry / Resume / Delegation Failure 事件闭环

- Manual Console Task 因可重试错误安排下一次 Attempt 时，同一事务向 Control Turn 事件流追加 `AGENT_TASK_RETRY_SCHEDULED`，包含旧 Agent Run、Task、错误码与实际 Retry 状态信息。
- 过期租约触发 Agent Run 恢复并创建新 Attempt 时，同一事务追加 `AGENT_ATTEMPT_RESUMED`，关联前后 Agent Run ID 与 Lease Generation；事件与新 Dispatch 创建一起提交。
- 专家子 Agent 失败但父 Agent 仍可继续重规划时，追加 `AGENT_DELEGATION_FAILED`，使失败和部分结果进入人工控制台事件流，而不只存在于项目级 Runtime 事件。
- Agent Console 时间线新增上述事件的中文说明；所有事件只在 Manual Console Turn 存在时追加，不影响普通 Runtime Run。
- 本轮仅做源码静态检查并推送；未在本地构建或执行测试。

- Agent Task 成功持久化 Evidence、LLM Finding Judge 结果和 Coverage 更新后，现在在同一事务向 Manual Console 追加 `AGENT_EVIDENCE_AND_FINDINGS_PERSISTED`，包含 Evidence 数、Finding 数、Coverage 更新数及 Agent 输出状态；避免人工控制台只看到 Agent 完成，却看不到证据与裁决数据已落库。


## Agent Console AI Plan Revision 可见性

- SavePlan 现在同时读取 Manual Console 的 source Control Turn，在 Runtime Plan Revision 提交事务中保存当前计划摘要（修订号、计划标题、目标、推理摘要、任务数、Coverage Goals、待澄清问题和完成条件）。
- 同一事务向 Control Turn 事件流追加 `PLAN_REVISION_CREATED`，使初始规划和后续动态重规划都进入人工控制台的统一事件时间线。
- Agent Console 实时工作区展示当前计划摘要、覆盖目标和待澄清问题；页面刷新后从持久化 Turn 恢复，不依赖前端临时状态。
- 本轮仅进行源码静态检查；未在本地构建或运行测试。


## Runtime Run Cancellation 请求幂等恢复

- CancelRun 在锁定并授权检查后，若 Run 已由先前请求成功取消，则直接返回原始 CANCELLED Runtime Run，不再重复取消 Agent/Task、写入第二条取消事件或追加重复审计记录。
- 更新 PostgreSQL 集成回归：模拟客户端重复提交取消请求，验证第二次返回原始 USER_CANCELLED 终态，且取消审计记录仍严格只有一条。
- 本轮仅进行源码静态检查；未在本地构建或执行测试。

- 活动 Turn 防重入判定现在以关联 Runtime Run 为优先事实源：Runtime 活跃时即使 Turn 行错误显示终态也必须阻止新指令；Runtime 已终态时，即使 Turn 行滞后显示 RUNNING 也不应永久阻塞下一轮。若 Turn 尚未创建 Runtime Run，则仍按 Control Turn 自身非终态判断。
- PostgreSQL 18 集成回归同时覆盖两种反向状态不一致：active Runtime + stale terminal Turn 被阻止；terminal Runtime + stale active Turn 允许创建新的人工指令和 Runtime Run。

- SSE 服务端的 `stream_error` 使用命名事件，前端此前只监听默认 `message`，会漏掉回放失败原因；现在显式监听并展示回放错误，同时保持 reconnecting 状态，清理时移除监听器。


## Agent Console Runtime Run 关联查询索引

- 新增 Migration 000065，为 `runtime_runs.source_control_turn_id` 建立部分索引，覆盖 Turn 状态投影、GetTurn/ListTurns 联表和新消息活动 Run 防重入检查。
- 索引仅包含 Manual Console 来源关联记录，不改变普通 Runtime Run 数据模型；提供对应 down migration。

- Runtime 活跃判定按明确终态集合取反，而不是依赖固定活动状态 allowlist；新增但尚未分类的 Runtime 状态在 Console 中保守视为 RUNNING/活动，避免未来扩展状态时意外允许并行指令。

- Agent Console 事件时间线现在对计划修订、Evidence/Finding 持久化、Task Retry、Agent Attempt 恢复和专家委派失败显示结构化摘要（修订/任务数、证据/漏洞/覆盖数量、尝试次数、恢复来源和错误信息），不再只有事件名称与时间。

- 顶层 Agent 的不可重试失败现在也会在同一事务先写入 `AGENT_TASK_FAILED`（Task、Agent Run、错误码和摘要），再完成 Control Turn 的 `TURN_FAILED` 终态；不再只显示整轮失败而缺少具体失败 Agent 线索。

- 事件摘要进一步覆盖 AI 动态重规划次数与剩余 Coverage、Agent 分派角色/领域、Agent 启动与完成统计、委派树取消范围，便于从统一时间线还原一次 Turn 的实际执行过程。

- GitHub Actions Go 全量测试首次暴露 Migration Runner 测试仍硬编码 61 条迁移；当前分支已包含 000062–000065，实际嵌入迁移数为 65。已同步更新 `TestLoadEmbeddedMigrations` 期望值为 65；其余 Go 包在该次运行中通过。


## Migration 000063 与历史 Conversation Cursor Schema 兼容性修复

- Actions PostgreSQL 18 / API E2E 发现 `000023_add_conversation_event_sequence` 已创建 `control_turn_events.conversation_sequence_no`，后续 000063 再次无条件 ADD COLUMN，导致数据库迁移失败。
- 000063 up 现使用 `ADD COLUMN IF NOT EXISTS`，仅为缺失游标补值并避开已有序号，约束与唯一索引均检测现存对象后再创建。
- 000063 down 不再删除由 000023 创建并被运行时代码依赖的列，只回滚本迁移增加的约束/索引，避免降级破坏旧版 Conversation cursor。
- 已从 Actions 日志确认 Go checks 与 Python protocol tests 通过；PostgreSQL migration 和依赖真实数据库迁移的 Web E2E 失败根因均为上述重复列，修复已推送，等待新一轮 Actions 验证。


## Agent Console 取消执行的可审计工作摘要

- 人工控制台发起 Runtime Run 取消时，在取消事务中先统计正在运行/待处理的 Agent Run、Task、Delegation、Agent Message、Tool Run 和 Approval，再级联停止工作。
- 同一事务向 Control Turn 时间线写入 `AGENT_WORK_CANCELLED`，携带各类取消数量和原因，随后才写入最终 `TURN_CANCELLED`；普通非 Console Runtime Run 不增加 Control Turn 事件。
- 更新 PostgreSQL 集成回归：将活动 Runtime Run 关联到真实 Control Turn，触发取消后验证 Agent Dispatch/Task/Agent 状态、租约清理、工作摘要事件和最终 Turn 事件。

- 后续 Actions 暴露迁移集成测试仍将已应用迁移数量硬编码为 61；新增迁移后测试会误报失败。现改为通过 `Load(migrations.Files)` 获取当前嵌入迁移集，并断言数据库记录数与实际迁移集长度一致，保留重复执行幂等性与 `IsCurrent` 校验。
- Web TypeScript 检查暴露 Agent Console 提交状态将 UUID key 过早宽化为普通 string；已将 pending submission key 类型收窄为 `Crypto.randomUUID()` 返回类型，保持 API 幂等键类型一致。

- 根 Agent 不可重试失败触发 Runtime Run 整体中止时，现在也会在级联取消剩余 Agent/Task/Delegation/Message/Tool/Approval 前统计工作量，并向 Manual Console 写入 `AGENT_WORK_CANCELLED`，随后记录具体 `AGENT_TASK_FAILED` 与 `TURN_FAILED`；主动取消和失败传播两条终止路径的工作清理均可审计。


## Manual Console 并发启动幂等性

- StartManualConsoleRun 在并发请求中可能同时观察到尚无 Runtime Run；其中一个请求锁定 Control Turn 并完成 QUEUED Run 创建，另一个请求随后发现 Turn 已不再是 RECEIVED。此前后者会误报授权状态丢失，即使原请求已成功提交。
- 现在遇到该状态变化时会重新按 `source_control_turn_id` 查询并锁定已提交 Runtime Run，返回原 Run；仅当重查仍无 Run 时才返回授权错误。
- PostgreSQL 集成回归并发启动同一 HUMAN_MESSAGE Control Turn 两次，验证两次返回相同 Runtime Run ID，且数据库中该 Turn 只关联一条 Runtime Run。

- CompleteTask 的未完成委派屏障不再用 Runtime 默认 `AGENT_DEPTH` 对递归查询截断；委派深度已在提议/接受时依据当前策略验证并写入关系，父 Agent 完成前必须检查整棵实际持久化子委派树。递归 CTE 增加 path 环检测，防止异常关系形成循环。

- Web E2E 发现 Memory 关系测试使用非精确 `getByText("SUPERSEDES")`，同时命中说明文本、关系标签和来源摘要，Playwright strict mode 拒绝。现改为精确匹配 `SUPERSEDES · 有效`，保留对实际已建立关系标签的验证。


## Agent 协作消息、检查点与委派终态事件闭环

- Manual Console 来源的 Agent 间结构化消息在成功持久化后，同时写入 Runtime 事件和 Control Turn 事件，包含消息类型、发送/接收 Agent Run 与 Delegation 关联。
- Agent 恢复检查点保存后同时写入 Control Turn 时间线，展示检查点编号、类型、Agent Run 和状态哈希引用。
- 专家委派拒绝现在以事务方式更新状态并发布 `AGENT_DELEGATION_REJECTED`；显式委派终态接口以事务方式发布 Completed/Failed/Cancelled 结果；子 Agent Task 正常完成时也会在完成事务内追加 `AGENT_DELEGATION_COMPLETED`，包含父子 Task、角色、Finding/Coverage 数量和摘要。
- Console 时间线增加协作消息、检查点和委派提议/接受/拒绝/完成的结构化详情。

- 下一轮浏览器 E2E 继续暴露同一 Memory 关系测试的第二个非精确文本定位：`已移除` 同时匹配状态提示和关系记录。现改为精确断言 `SUPERSEDES · 已移除`，避免 strict mode 歧义。


## Runtime Run 与 Manual Console Turn 状态同步闭环

- 修复 `TransitionRun` 只更新 `runtime_runs` 并写 Runtime Event、却不推进来源 Control Turn 的生命周期缺口。Manual Console Run 进入 QUEUED/INITIALIZING/PLANNING/RUNNING/WAITING_APPROVAL/WAITING_USER/PAUSED/CANCELLING 时，现在在同一事务中更新 Control Turn 状态并追加 `RUNTIME_RUN_STATUS_CHANGED` 对话事件。
- Planner 等路径通过 `TransitionRun` 直接结束 Run 时，现在也会在同一事务内最终化 Control Turn，保存 Assistant 终态回复并写入 TURN_COMPLETED/TURN_FAILED/TURN_CANCELLED；BUDGET_EXHAUSTED 映射为 FAILED。已有 run-completion 和取消路径的终态幂等保护保持有效。
- 新增状态映射单元回归，覆盖所有当前 RunStatus，包括终态走单独最终化路径，避免未来增加状态时悄悄落入错误的活动状态。


## 2026-12-16 Tool execution budget semantics: passive Web request

- Removed the passive Web metadata handler's private 9-second timeout. It now obeys the execution context supplied by Tool Gateway, so only the operator-configured Tool/Run deadline can constrain request duration; an unconfigured deadline is not silently replaced by a code-level ceiling.
- Added a cancellation regression using a blocking HTTPS test server: caller cancellation must terminate the in-flight request and propagate `context.Canceled`.
- This is a source-level change and test addition; no local test/build was run. It does not imply the six-domain live capability set is complete.


## 2026-12-17 Tool Manager configurable resource budgets

- Removed source-code upper and lower ceilings for Tool Manifest health-check duration, memory, CPU, PID and output budgets. The manifest is trusted deployment configuration; resource values are accepted when non-negative, with zero meaning no explicit per-tool ceiling, and the health-check deadline must be explicitly positive.
- Digest-pinned images, source-controlled manifests, shell-free health-check argv validation, isolated `Network: none` health-check containers, non-root execution, and shared-runtime uninstall protection remain enforced.
- Added static regression coverage for large operator-selected budgets and zero/unbounded optional resource settings. No local build or tests were run.

## 2026-12-17 Built-in Agent workload defaults

- Added Migration 000066 to clear seeded model-call, tool-call, decision-round, duration and output-byte ceilings from the eight built-in global Agent Profiles. Omitted or zero Operator budgets therefore remain unlimited; authorization Scope and Policy Engine decisions continue to govern permitted testing.
- Existing project-specific/operator-configured budgets are not overwritten. The down migration restores the previous global built-in profile defaults only for isolated rollback.
- Added static regression coverage asserting that seeded defaults do not create Agent decision-round or tool-call limits when no Operator ceiling is configured.
- No local build or tests were run; this change requires PostgreSQL 18 Actions validation on the new commit SHA.

## 2026-12-17 Project Test Identity and authenticated domain probes

- Added project-scoped Test Identity service, PostgreSQL repository, audit events and HTTP API for listing, creating and disabling credentials. Secret material is encrypted with the existing AES-256-GCM credential cipher using the identity UUID as associated data; public API projections never return plaintext or ciphertext.
- Added authenticated read-only HTTPS endpoint probes for API, Mobile App backend, Mini Program backend and Cloud API domains. Agents pass only a Test Identity ID; the execution service checks active Project / Engagement ownership and credential type, decrypts inside the API process, binds the credential to one exact HTTPS Origin, blocks redirects and does not include the secret in tool output.
- Registered the three new domain capability/tool mappings and exposed them to the corresponding expert Agent Profiles. They remain dynamic capabilities selected by the AI and do not create mandatory domain workflows.
- Added the Test Identity Manager to the Project Workspace with CSRF-protected API calls, encrypted-save flow, engagement scoping and operator disable controls.
- Migration 000067 changes omitted Tool duration/output ceilings to zero/unlimited and changes the duration schema to accept zero. Explicit deployment-level GQ_TOOL_MAX_DURATION_SECONDS / GQ_TOOL_MAX_OUTPUT_BYTES settings may still impose global ceilings.
- Added static regression coverage for encrypted credential round-trip, origin validation, no credential leakage, current-project/Engagement resolver arguments and cross-origin request blocking. No local builds or tests were run; Actions validation is pending on the current branch.

## 2026-12-17 Kali TCP/UDP execution profiles

- Expanded the source-controlled Kali Tool manifest and immutable deployment allowlist to include TCP and UDP Nmap service fingerprint profiles over the same digest-pinned shared image. Install and health checks validate the shared image; per-tool uninstall remains blocked because the image is shared.
- The executor constructs one of two fixed Nmap argv profiles from the registered Tool + Capability pair. TCP uses connect scanning without added Linux capabilities; UDP receives only NET_RAW while all other capabilities remain dropped. No executable, raw argv, shell or NSE script passthrough was introduced.
- Added the UDP web.udp_service_fingerprint capability and Tool mapping. Migration 000069 classifies it R1 / CONTROLLED_ACTIVE because it observes service responses and does not change target state; it is not an R2 write operation and does not require a fictitious rollback snapshot.
- The privileged Docker-boundary authorizer now binds the persisted Tool Run to the exact Tool Key, Capability Key, effect/risk class, Task and Agent capability snapshots, lease generation, active Engagement authorization and exact authorized host/IP scope.
- TCP and UDP port expressions are transport-aware (T: is accepted only for TCP, U: only for UDP); arbitrary command strings remain rejected. Tests cover mismatched Tool/Capability pairs, UDP command construction and transport metadata.
- The repository now contains migration sequence entries through 000069. No local build or test was run. GitHub Actions have not yet validated the current HEAD.


## 2026-12-17 Authenticated LLM runtime interaction

- Added `llm.interaction_probe`, a live OpenAI-compatible chat-completions interaction selected by the AI for one exact HTTPS `LLM_ENDPOINT` already present in the active Task scope.
- The handler resolves only a current Project + Engagement Test Identity, requires exact HTTPS Origin equality, disables redirects, sends only the explicitly authored system/user test prompts and optional model parameters, and never exposes the credential in output.
- Captures the bounded provider response as evidence for subsequent LLM analysis; optional function definitions and tool_choice allow the AI to inspect model tool-call decisions without executing returned calls. It does not decide prompt injection, data leakage, tool abuse or vulnerability status. The model's response is not promoted to a finding by the tool.
- Response evidence is SHA-256 fingerprinted before storage and redacts echoed Bearer/Basic credential material before the body is returned to the Agent.
- Registered the capability and mapping, exposed it to the LLM Security Specialist, and added static tests for request semantics, identity scope, origin mismatch, credential non-disclosure and parameter rejection. No local build or tests were run.
- Migration sequence now extends through 000070.


- Closed the runtime composition gap: the Agent Worker now constructs the same encrypted Test Identity vault and passes it into `NewBuiltinRegistryWithOptions`, so APP, Mini Program, Cloud API and LLM handlers can resolve credentials during actual Agent Tool execution, not only when the API process starts.


## 2026-12-17 Optional LLM interaction Skill

- Added `llm-authenticated-interaction-probe` as concise optional guidance for deciding when a synthetic authenticated model interaction or function-call simulation adds information. It explicitly avoids a fixed sequence and forbids using real user secrets or unrelated production data in prompts.
- The Skill tells the Agent to inspect returned tool calls as model output only; the capability never executes them. LLM remains responsible for evidence correlation, follow-up planning and final vulnerability judgment.
- Enabled the Skill on the LLM Security Specialist and advanced the migration sequence through 000071.
