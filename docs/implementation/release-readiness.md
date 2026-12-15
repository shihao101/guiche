# 鬼車 V1.0 发布就绪检查

**当前结论：NOT READY**

Agent 协作控制阶段提交 `4cd8b9d3428e94e88932cb212a9964ddf924316f` 已由 Run #1077 全部通过。Worker 生命周期、Worker Registry、系统管理页和第一轮 Playwright Chromium UI E2E 所在提交 `1f91f18c961a573d0904b5bd15d4ec5fb70d59a7` 已由 Run #1079 的 Go、Python、Web、PostgreSQL 18 四个 Job 全部通过。后续 Capability Catalog 查询修复与 PG18 数据库映射断言已在 Run #1126（提交 `2d2c79cfdc0e08df3f8085af0ed838ceb0d44355`）验证通过；Go、Python、Web（含 Playwright Chromium UI E2E）、PostgreSQL 18 四个 Job 全部成功。之后仅有实施状态/发布门禁文档更新，最新文档 HEAD 的 Actions 仍会单独执行。Playwright 当前通过 route mock 验证前端流程，不等于真实 API + PostgreSQL + 授权数据的端到端系统验收。六大领域完整实战能力、真实 Docker/Kali、真实模型、多主机长时压力/故障注入和最终系统安全加固仍未全部通过，因此不能发布为完整 V1.0。

## 核心运行与工程

- [x] Go checks：格式化、Vet、Race 单测与构建通过研发分支 Run #1126。
- [x] React + TypeScript：类型检查、生产构建和 Playwright Chromium UI E2E 通过研发分支 Run #1126。
- [x] Python Executor 请求协议测试通过研发分支 Run #1126。
- [x] PostgreSQL 18：34 组 Migration、Runtime 多轮 Agent、Worker Registry 生命周期、Capability Catalog 映射与报告生成/交付集成测试在独立 Schema 通过研发分支 Run #1126。
- [ ] 用户目标 Linux 环境的服务安装、启动、重启、日志、健康检查和故障恢复通过验收。
- [ ] 真实 Docker Daemon 与正式 Digest Kali 镜像通过启动、执行、超时、停止、清理与资源隔离测试。

## 产品与业务

- [x] Playwright Chromium UI E2E：登录表单、图形验证码失败刷新、登录后导航、主题切换、Capability 目录搜索、Worker 状态展示和退出登录（API 使用 mock），Run #1079。\n- [x] 浏览器通过真实 API + PostgreSQL 18 + 持久化管理员用户完成登录、Skill 导入/启停/版本回滚、Agent Profile Skill 白名单、Tool 启停、Worker 查询和登出 E2E；Run #1204。
- [ ] Workspace / Project / Engagement / Authorization / Asset / Task 从 UI 到数据库的全生命周期通过 E2E。
- [ ] 六大领域（Web、API、Cloud、APP、小程序、LLM）分别具备实测能力、覆盖矩阵、证据和报告验收；当前仅有局部能力，不能打勾。
- [ ] Orchestrator 使用真实模型完成动态计划、任务依赖、执行反馈、有界多轮决策、Agent 单 Task 内的 Evidence-driven 多轮决策和停止条件；Run 级全局 Coverage 自动触发新 Plan 尚未完成。
- [ ] 固定基础 Agent 与动态专业 Agent 能根据任务创建/调度/终止，状态持久化并可恢复。
- [x] 内置 Skill Registry 的 Front Matter、Profile allowlist、Domain/Capability 过滤与 Prompt 不可信上下文测试通过 CI #666。
- [x] 用户 SKILL.md 导入、严格解析、不可变版本、启停、Agent Profile allowlist、Capability/domain 校验及 Agent Worker 每 Task 动态刷新通过 PostgreSQL 18 集成测试与真实 API 浏览器 E2E；Run #1204。\n- [ ] ZIP 导入、人工审核/审批、项目级 Skill Binding、版本审计留痕和隔离执行继续待完成。
- [ ] Knowledge 信任等级、检索来源审计和 Memory 生命周期通过项目隔离测试。
- [ ] 人工指令控制台仅允许 HUMAN_MESSAGE 创建控制轮次，并在 UI 中支持持续对话、暂停/继续/取消。

## 安全与授权

- [ ] Policy Engine 四种决策、R0–R3 风险分级和拒绝优先策略通过完整正向/负向/绕过测试。
- [ ] Tool Gateway 是所有工具执行的唯一强制入口，越权目标、过期授权、排除资产、预算超限均失败关闭。
- [ ] API、Worker、Python Executor、Agent 和 Kali 容器不持有/挂载 Docker Socket；独立 Go Executor 的 UDS 权限与运行账户通过目标 Linux 部署核验。
- [ ] R2 单项审批、执行前指纹绑定、回滚副本验证和不可抵赖审计完整。
- [ ] DoS、暴力破解、破坏性数据库语句/文件覆盖、未授权目标和 OT/ICS 主动控制不可绕过。
- [ ] 凭据加密、Session/CSRF、CORS、路径与文件上传、容器/Unix Socket 权限、依赖供应链完成最终安全审计。

## AI 判断、证据和交付

- [ ] Finding Judge 使用真实模型，对完整性有效且来源可追溯的 Evidence 独立判断；工具输出不能直接成为 CONFIRMED。
- [x] Run 级 Orchestrator 在全部 Task 结束后自动评估 Coverage 缺口、扣减 REPLAN_COUNT、重新入队并生成新 Plan；PG18 集成测试验证预算台账、BLOCKED 不盲重试和 REPLAN Turn 复用。仍需在真实 Provider/目标环境验证整体停止条件。
- [ ] Evidence 哈希、完整性、来源、项目隔离、不可变性与文件落盘一致性通过测试。
- [ ] Coverage 状态必须由真实执行与 Evidence 支撑，未执行项保持 NOT_TESTED/BLOCKED。
- [x] Report Snapshot、Markdown/HTML 实际生成、哈希、项目权限和下载通过 PG18 集成测试；[Run #815](https://github.com/shihao101/guiche/actions/runs/49429326192)。
- [ ] PDF/DOCX、AI 辅助报告叙述、取消/重试和浏览器报告 E2E 完成。
- [ ] SSE/事件 Outbox 顺序、去重、游标、断线恢复与 UI 时间线实时渲染通过测试。

## 交付门禁

- [ ] 安装、升级、迁移回滚边界、项目删除、运行中断、进程重启和数据清理 E2E 通过。
- [ ] 所有 P0–P15 任务按第 05/22 份方案逐项提供当前 HEAD 的可复核证据并达到 VERIFIED。
- [ ] 真实模型、真实数据库、真实 Docker/Kali 的证据分开记录；Stub/Mock 仅作为单元测试。
- [ ] 用户完成本地授权测试资产的真实测试并确认结果。

未完成项不得通过隐藏页面、Mock 数据、扩大授权或修改验收标准来绕过。真实目标验证由用户在自己的本地授权环境执行。


## 2026-12-15 活动事件与 Outbox 发布

- Runtime Task、Tool Run、Evidence、Finding Candidate、Coverage 已补充项目活动事件及关联引用；Tool Run/Evidence 事件与各自的持久化状态在事务内提交。
- PostgreSQL Outbox Publisher 已实现并接入 guiche-worker，使用 PostgreSQL NOTIFY 作为发布通道，支持并发安全领取和过期锁恢复。
- [ ] 最新 Outbox PostgreSQL 18 集成测试（通知订阅、payload、PUBLISHED 状态、过期锁恢复）通过 CI。
- [ ] 浏览器 SSE 断线续传、实时事件渲染和全流程 E2E 通过。
- 发布就绪状态仍为 NOT READY。


## 2026-12-15 Agent 调度预算与 SSE 续传

- 已修复委派并发额度未累计扣减的问题，并新增 PG18 预算拒绝断言。
- 已修复前端 stream_error 处理导致 EventSource 无法自动续传的问题。
- [ ] 最新 HEAD Actions 验证和浏览器断线重连 E2E。
- 发布就绪状态仍为 NOT READY。


## 2026-12-15 Agent Delegation 幂等性

- [x] 同一委派请求幂等重放复用已有 Delegation 和原预算预留。
- [ ] 最新 HEAD CI 验证。
- 发布状态仍为 NOT READY。


## 2026-12-15 多代 Agent Delegation

- 并发预算累计扣减已在 Run #1034 验证通过。
- 委派幂等重试顺序修复、多代 depth=2 谱系集成测试已提交，等待最新 PostgreSQL 18 Actions。
- 发布状态仍为 NOT READY。


## 2026-12-15 Retry Budget

- [x] 修复初次执行不消耗 Retry Budget 的计数规则。
- [ ] 多代 Agent 委派 PostgreSQL 18 测试通过。
- 发布状态仍为 NOT READY。


## 2026-12-15 多代委派测试修复

- 多代委派测试改为使用真实租约激活生命周期入口，避免把不完整的测试动态 Profile 元数据当成被测对象。
- [ ] 最新 PostgreSQL 18 Actions 验证。
- 发布状态仍为 NOT READY。


## 2026-12-15 Agent Collaboration Acceptance

- [x] Parent / Child 多代委派谱系实现与 depth=2 持久化断言。
- [x] 并发委派提案竞争最后一个 Child concurrency 额度的 PG18 集成测试。
- [x] 邮箱并发领取唯一获胜者、租约过期重投、ACK 代次 fencing、最大投递次数失败终态。
- [x] Parent 取消级联清理全部未完成后代、Task Lease、Agent concurrency reservation 和关联消息。
- [x] 最新 HEAD Actions 全部通过：Run #1077，Go / Python / Web / PostgreSQL 18 四个 Job 成功。
- [x] PostgreSQL 集成场景 12 Worker 并发领取 24 条消息，无重复领取或消息丢失；显式 NACK 指数退避与代次 fencing 通过 PG18 测试。\n- [ ] 多主机/多实例长时压力与故障注入测试、浏览器 Web E2E。
- 发布状态仍为 NOT READY。


## 2026-12-15 单个委派控制与消息退避阶段验收

- [x] 单个专家委派独立取消 API（项目/Run 可见性校验、CSRF、取消原因校验、幂等/终态冲突处理）。
- [x] Runtime 工作台逐条委派取消操作、确认和原因录入、取消后详情刷新。
- [x] Agent Message 显式 NACK、lease owner + generation fencing、指数退避（5 秒起、上限 15 分钟）、最大投递次数终态。
- [x] 12 Worker / 24 Message PostgreSQL 并发邮箱领取测试，确认无重复领取与无消息丢失。
- [x] Run #1077：Go、Python、Web、PostgreSQL 18 全部通过。
- [ ] 浏览器端真实交互 E2E、跨主机多实例长时压力测试、故障注入仍未完成。
- 发布状态仍为 NOT READY。


## 2026-12-15 Worker 生命周期与业务管理模块阶段

- [x] Migration 000033 Worker Registry：主机/PID、类型、状态、心跳租约、重启计数、错误记录。
- [x] 四类 Worker（Orchestrator / Agent / Report / Activity Outbox）接入 Supervisor、异常重启退避、panic 恢复、心跳丢失失败和优雅停止。
- [x] PG18 多实例登记、租约过期 STALE 识别、心跳恢复、RESTARTING 计数和 STOPPED 状态测试。
- [x] Worker Registry 管理 API 与系统管理 UI；10 秒自动刷新。
- [x] Capability Catalog API / UI：持久化能力、工具版本、效果/风险、映射和 Handler 注册状态；支持搜索。
- [x] Run #1079：Go、Python、Web（含 Playwright Chromium UI E2E）、PostgreSQL 18 四个 Job 成功。
- [x] Capability Catalog SQL 查询修复及 PG18 集成断言（提交 b24e139）由 Run #1126 全量 Actions 验证。
- [ ] 多主机长时间压力、真实进程强杀、网络分区、PostgreSQL failover 和自动恢复验收。
- [ ] 浏览器真实 API / DB / 用户授权端到端验收；当前 Playwright API 使用 mock。
- 发布状态仍为 NOT READY；最终系统安全加固继续留在最后阶段。


## 2026-12-15 新增阶段状态：Worker Fault Injection / Real API E2E / Skill & Tool Admin

- PostgreSQL Migration：34 组。
- Worker：多主机租约失效、替换进程和 PostgreSQL-backed Supervisor crash/restart 集成测试已加入。
- Browser E2E：新增真实 Go API + PostgreSQL 18 登录、Skill 导入/启停、Tool / Capability 查询和登出流程；Mock 测试仅作为补充。
- Skill Admin：全局导入、严格解析、不可变内容版本、SHA-256、默认禁用、启用/停用已实现。
- Tool Admin：Tool 启停、Tool Version 状态切换和同一 Tool 活动版本互斥已实现。
- 尚未完成：Kali 镜像拉取/签名/安装/运行时健康与回滚；项目级 Skill Binding、Skill 审核与热加载；真实物理主机 kill -9 / 网络分区 / PostgreSQL Failover；六领域完整实战能力；最终安全加固。
- V1.0 总体验收状态仍为 NOT READY，不能将本阶段功能等同于完整产品验收。

### Skill Runtime 最终接线说明
- ACTIVE 的用户 Skill Version 已由 Agent Worker 每个 Task 前刷新加载；Profile allowlist 绑定和 Capability/domain 交叉校验已实现。
- Skill disable/upgrade/rollback 会在下一次 Task 前反映到 Runtime；禁用 Skill 只移除指导，不会使 Profile 的 Task 因该 Skill 缺失而失败。
- 仍待补齐 Skill 审核/审批与完整审计留痕、项目级 Skill 绑定，以及 Tool 镜像下载/签名/安装/回滚。

## 2026-12-15 阶段验证结果：Run #1204

- 分支：`integration/v1.0-consolidated`
- 验证提交：`869856c748b903a261c41a618115925ef20566fd`
- [x] Go checks：格式化、Vet、单元测试、构建通过。
- [x] Python Executor 协议测试通过。
- [x] PostgreSQL 18：34 组 Migration、Worker 多主机故障注入、Skill 版本/Runtime/Profile allowlist、Tool Inventory/Version 生命周期集成测试通过。
- [x] Web：TypeScript、生产构建和 3 项 Playwright Chromium E2E 通过；其中 1 项真实 Go API + PostgreSQL 18 浏览器 E2E，2 项前端交互 Mock E2E。
- [x] API 启动时 Go ServeMux 报告路由冲突已修复；当前 19 个 HTTP API Go 文件的 63 个路由模式静态冲突检查无歧义冲突。
- [ ] V1.0 总体验收仍 NOT READY：Tool 镜像拉取/签名/安装/回滚、项目级 Skill Binding、真实主机 kill -9 / 网络分区 / PostgreSQL Failover、六领域完整实战能力、最终安全加固尚未完成。
- Actions：<https://github.com/shihao101/guiche/actions/runs/49489359936>


## 2026-12-15 Tool Version 历史管理

- 已新增 Tool Version 历史读取 API 和前端展开视图；可以查看已登记历史版本的状态、OCI Image 引用/Digest、Effect/Risk，并对历史版本执行激活/停用/退役。
- 新增 PostgreSQL 18 版本历史读取断言与真实 Go API 浏览器 E2E 展开断言。
- 此功能仍只管理数据库中的 Tool 元数据与版本状态；并未声称完成 OCI 镜像拉取、签名验证、Kali 节点安装、运行态探测或自动回滚。
- V1.0 总体发布门禁仍为 NOT READY，最终安全加固仍留在最后阶段。


### 多主机故障注入扩展
- 已增加独立 PostgreSQL Pool 故障场景：模拟某 Worker 主机数据库连接池断开、租约过期、旧实例标记 STALE，再通过新连接池和新 Worker ID 恢复；其他主机租约保持独立。
- 本扩展已推送，等待最新 PostgreSQL 18 集成工作流复验；真实物理网络分区和 PostgreSQL Failover 仍不在该测试覆盖范围内。
