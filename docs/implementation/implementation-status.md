# 鬼車 V1.0 实施状态

最后更新：2026-12-14
研发分支：`work/v1.0-foundation`
当前结论：**核心工程与 CI 基线已通过；完整 V1.0 业务验收仍未完成。**

## 阶段状态

| 阶段 | 内容 | 当前状态 | 已验证边界 |
|---|---|---|---|
| P0 | 项目工程基线 | CI_VERIFIED / IN_PROGRESS | Go、Python、Web、PG18 工作流均通过；发布工程仍待验收 |
| P1 | 基础设施和服务启动 | IN_PROGRESS | API、Worker、Executor 入口和健康检查已建立；生产运维验收未完成 |
| P2 | 领域模型与 PostgreSQL 18 | CI_VERIFIED / IN_PROGRESS | 当前 27 组 Migration 在 PG18 CI 空库成功执行；完整业务数据模型仍需逐域验收 |
| P3 | 身份认证与访问控制 | IN_PROGRESS | Argon2id、8 位密码、图形验证码、Session/CSRF 路由和 PG 集成测试已存在；浏览器 E2E 待做 |
| P4 | Workspace、Project、Engagement | IN_PROGRESS | 服务、Repository、API 和生命周期集成测试已存在；完整 UI 流程待 E2E |
| P5 | 授权与资产基础 | IN_PROGRESS | 授权上下文、目标范围和资产模块已接入；全部目标类型规范化与边界测试待补 |
| P6 | Model Gateway | IN_PROGRESS | Provider/Model 管理、凭据加密、模型发现/测试/选择和适配器代码已存在；真实外部 Provider 联调未验证 |
| P7 | AI Orchestrator | IN_PROGRESS | LLM 规划、计划校验、Plan/Task 持久化和 Worker 调度代码已存在；动态重规划与长期运行验收未完成 |
| P8 | Agent Runtime | IN_PROGRESS | 固定 Agent Profile、Agent Task Worker、模型计划/执行/分析和独立 Finding Judge 已接入；多轮自主执行完整验收未完成 |
| P9 | Skill 与 Knowledge | PARTIAL / CI_VERIFIED | 7 个内置 Skill 已有严格 Front Matter、Registry、Agent Profile 白名单和任务 Capability 匹配，并注入规划/分析上下文；动态导入、审批、版本与启停待验收 |
| P10 | Policy Engine | IN_PROGRESS | Go 确定性拒绝优先策略和 R0/R1/R2/R3 风险边界已建立；全量绕过与安全回归测试待完成 |
| P11 | Scheduler 与 Tool Gateway | IN_PROGRESS | Gateway 对授权、项目/用户状态、能力映射、预算、策略、执行和 Evidence 进行门禁；全量能力映射和决策审计待验收 |
| P12 | Docker、Kali 与 Executor | PARTIAL / CI_VERIFIED | 专用 Go Executor + Unix Socket + 固定单主机 TCP Top-100 指纹能力已接通；真实 Docker Daemon/Kali 镜像尚未运行验证 |
| P13 | 六大领域能力 | PARTIAL | 已有 Web 被动元数据与一个受控主动 TCP 指纹能力；API、Cloud、APP、小程序、LLM 以静态制品审查为主，不能视为完整实战能力 |
| P14 | Evidence、Finding、Coverage、Report | IN_PROGRESS | Evidence 哈希/完整性、Coverage、候选 Finding 与独立 LLM Judge 已有实现；生产级报告文件生成与交付闭环待完成 |
| P15 | Web UI 联调与发布验收 | IN_PROGRESS | 中文 React/TypeScript 工作台、项目/证据/发现/覆盖视图及 API 已建立，CI 构建通过；浏览器全流程与实时事件验收待做 |

## 已完成并有自动化验证证据的事项

- 已核实 `docs/specifications/` 中编号连续的 23 份正式方案；保留 `main` 规范基线，研发提交位于独立分支。
- Go API、Orchestrator Worker、Agent Worker、专用 Executor 命令入口及 React/TypeScript/Python 工程均可由 CI 检查。
- PostgreSQL 18 CI 空库成功执行当前全部 27 组 Migration，并通过现有认证、项目、模型与 Runtime 集成测试。
- 认证基础包括 Argon2id、最低 8 位密码策略、一次性图形验证码、服务端 Session、CSRF 与验证码限速；尚未完成浏览器 E2E。
- Model Gateway 已具备 Provider/Model 管理、凭据加密、模型发现、Provider 测试、模型能力选择与适配器调用代码；测试环境使用确定性模型/Stub，不代表已使用用户的真实 API Key。
- Orchestrator 生成结构化计划，Go 代码校验任务 Agent Profile、Capability 和授权 Target；Agent Worker 通过 Tool Gateway 请求工具执行。
- Finding 不由工具输出直接确认为漏洞：Agent 只能提交候选项；独立 Finding Judge 读取完整性有效的 Evidence 后由 LLM 作出 CONFIRMED / REJECTED / NEEDS_REVIEW 判断。
- Skill Runtime：7 个内置 Skill 文档通过严格 Front Matter 校验，Agent Profile `allowed_skills` 是唯一加载白名单；只加载当前 Task 已声明 Capability 对应的 Skill，并在规划/分析提示词中作为不可信流程指导传入，不能授权、增加 Capability 或覆盖 Policy。
- Tool Gateway 保存工具输出 Evidence 并记录哈希；策略采用确定性 Go 门禁，不将 LLM 输出当成授权。
- 新增专用 `guiche-executor` 进程。Worker 只连接受权限保护的 Unix Socket；Docker Socket 只由专用 Go Docker Manager 进程访问，不挂载给 Agent、Python Executor 或 Kali 容器。
- 新增一个固定参数、单一授权主机的 TCP Top-100 Nmap Service Fingerprint 能力。目标来自有效授权 Scope；忽略模型传入的命令/目标参数；不开放通用 Shell、漏洞利用脚本、UDP、口令攻击或 DoS。
- API/Worker 不直接打开 Docker Engine Socket；Executor 通过固定结构请求调用 Manager，Unix Socket 使用受限路径和文件权限。
- 当前 CI #666 全部通过：Go checks、Python protocol tests、PostgreSQL 18 migration/integrity tests、Web checks。该运行包含 Skill Registry、Agent Prompt 信任边界测试、PG18 七个 Agent Profile 的 Skill 白名单断言。证据索引记录了运行链接和提交 SHA。

## 尚未达到 V1.0 的关键事项

1. 六大领域必须从当前静态审查/单个 Web 主动能力，扩展为逐领域、可复现、受授权控制、证据闭环的能力矩阵。
2. 实际 Kali 镜像须由构建流程生成、扫描、固定 Digest，并在真实 Docker Daemon 上测试容器网络、代理、隔离、资源上限、停止和清理。
3. 真实模型 Provider 需配置后测试结构化规划、工具调用决策、重规划、独立 Finding Judge 与预算路由。
4. Agent Runtime 需补齐覆盖缺口驱动的多轮规划、停止条件、动态专家 Agent 生命周期、并发调度与恢复验收。
5. Skill 导入/审核/版本/激活、Knowledge 信任与检索、Memory 生命周期需按第 17 份方案完整验收。
6. 统一活动时间线需完成 Outbox 发布、SSE 断线恢复、顺序/游标和 UI 实时联调。
7. Report/Artifact 需完成快照一致性与 Markdown/HTML/PDF/DOCX 等实际文件生成、哈希和下载流程。
8. 完成真实浏览器 E2E、项目删除、安装/升级/故障恢复和整体安全加固。
9. 当前会话没有连接用户本地 Docker/Kali/网络环境，因此不记录任何本地真实目标测试为通过。真实目标测试由用户在其本地、对明确授权的目标执行。

## 验收原则

- `IMPLEMENTED` 表示代码存在；`CI_VERIFIED` 只表示表中列出的自动化工作流通过；二者均不自动等于完整模块 `VERIFIED`。
- Fake Engine、Stub Model、静态制品审查不得冒充真实 Docker、真实模型、动态实测或全领域覆盖。
- 本文件未将任何完整 P0–P15 阶段标记为最终 `VERIFIED`。完整 V1.0 发布门禁继续由 `release-readiness.md` 控制。
