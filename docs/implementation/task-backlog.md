# 鬼車 V1.0 研发任务台账

当前研发分支：`work/v1.0-dynamic-agent-profile`
交付载体：[Draft PR #7](https://github.com/shihao101/guiche/pull/7)

## 已有基础与当前增量

| 任务编号 | 任务 | 状态 | 验收要点 |
|---|---|---|---|
| GQ-P00-BASE-001 | 仓库结构和 23 份规范基线 | IMPLEMENTED | 已核对仓库树 |
| GQ-P00-BASE-002 | Go / TS / Python 格式与静态检查 | IN_PROGRESS | 提交 `9de4376` 通过；当前 HEAD 复验中 |
| GQ-P00-BASE-003 | Go / Node 依赖和版本锁定 | IN_PROGRESS | CI 已能复现安装；需当前 HEAD 复验 |
| GQ-P00-BASE-004 | Go / Python / Web / PG18 CI | IN_PROGRESS | `9de4376` 四个 job 全绿；当前 HEAD 新流水线未结束 |
| GQ-P01-INFRA-001 | 配置中心和服务启动 | IMPLEMENTED | 需部署环境验收 |
| GQ-P01-INFRA-002 | 日志、Trace、健康检查 | IN_PROGRESS | 部分实现，需要统一 Trace 和 E2E |
| GQ-P02-DATA-001 | PostgreSQL 核心 Schema 与 27 组 Migration | IN_PROGRESS | Up Migration 在 PG18 完整测试通过过；最新代码重跑中 |
| GQ-P02-DATA-002 | Repository / 事务 / 项目数据隔离 | IN_PROGRESS | 需继续补并发和跨租户集成测试 |
| GQ-P03-AUTH-001 | Argon2id 密码策略与图形 CAPTCHA | IMPLEMENTED | 单元测试存在；浏览器 E2E 未验收 |
| GQ-P03-AUTH-002 | Session / CSRF / 登录 API | IN_PROGRESS | 真实 PG18 与浏览器流程需完整验收 |
| GQ-P04-PROJECT-001 | Workspace / Project / Engagement 生命周期 | IN_PROGRESS | 端到端项目流程待验证 |
| GQ-P05-AUTHZ-001 | 授权范围、授权来源、撤销和 Scope 边界 | IN_PROGRESS | 所有执行目标必须由显式授权覆盖 |
| GQ-P05-ASSET-001 | 项目资产 Repository / API / UI | IMPLEMENTED_IN_PR | PR #7 内；需 PG18 和浏览器集成验证 |
| GQ-P06-MODEL-001 | Provider / Model Gateway / Routing | IN_PROGRESS | 真实供应商适配和路由验收 |
| GQ-P07-ORCH-001 | LLM 计划生成、计划校验、任务保存和调度 | IN_PROGRESS | 真实模型计划与执行结果重规划 E2E |
| GQ-P08-AGENT-001 | 固定基础 Agent 与 Agent Run | IN_PROGRESS | 生命周期状态与租约恢复压测 |
| GQ-P08-AGENT-002 | 动态专业化 Agent Profile Factory | IMPLEMENTED_IN_PR | Run 作用域、静态基础角色继承、能力/预算收窄、事务和快照；当前 HEAD CI 复验 |
| GQ-P08-AGENT-003 | Agent Delegation / Messaging / Handoff / Recovery | NOT_STARTED | 按 spec 11 实现 Parent→Child、Child→Parent、Peer Handoff、消息幂等/权限/大小限制、循环检测、深度/预算/并发限制、Checkpoint 与恢复 |
| GQ-P09-CAP-001 | 动态 Capability / Skill / Knowledge 选择 | IN_PROGRESS | 模型只可从已注册能力中选择 |
| GQ-P10-POLICY-001 | Policy Engine R0/R1/R2/R3 拒绝优先评估 | IN_PROGRESS | R2 按单项审批，R3/DoS/凭据攻击/OT-ICS 禁止 |
| GQ-P11-TOOL-001 | Tool Gateway 唯一执行入口 | IN_PROGRESS | Policy、Scope、预算、工具版本、Evidence 真实闭环 |
| GQ-P12-DOCKER-001 | Docker Manager 与隔离 Kali 容器 | IMPLEMENTED_IN_PR | PR #7 内；需真实 Docker 主机 E2E |
| GQ-P12-KALI-001 | 固定 TCP Top-100 Nmap 指纹能力 | IMPLEMENTED_IN_PR | 单主机、精确授权、R1、固定命令；不是通用执行器 |
| GQ-P12-TOOLS-001 | 工具安装、依赖、版本与能力路由 | NOT_STARTED | 需要 Tool Manager / Environment Revision |
| GQ-P13-DOMAIN-001 | Web/API/云/APP/小程序/LLM 六域能力 | IN_PROGRESS | 当前只读/静态基础能力为主；单个 Web R1 能力已接入 |
| GQ-P14-CLOSURE-001 | Evidence / Finding Judge / Coverage / Report | IN_PROGRESS | 必须使用真实 Evidence，不能信任原始工具结论 |
| GQ-P15-UI-001 | 三栏 AI 指挥中心与实时事件流 | IN_PROGRESS | 中文界面、项目工作区、SSE 续传和命令驱动全流程待 E2E |

## V1.0 关键剩余验收

1. 完成当前 HEAD Go / Web / Python / PostgreSQL 18 流水线。
2. 在真实 Docker Engine 与摘要固定 Kali 镜像上执行受控自有靶场测试，并验证容器清理、网络/代理配置和审计。
3. 完成六大领域的实用 Capability、Skill / Tool 映射和 Coverage 目标；不得将静态文件分析标记成完整主动测试。
4. 完成授权、模型、Planner、动态 Agent、Tool Gateway、Evidence、LLM Judge、Coverage、Report、SSE 工作台端到端用例。
5. 完成 spec 11 的 Agent Delegation / Messaging：Parent→Child、Child→Parent、Peer Handoff、消息幂等和信任分层、循环检测、深度/数量/并发/预算限制、取消、Checkpoint/Recovery；不能用独立 Agent Run 冒充 Agent 协作闭环。
6. 所有剩余高风险、失败和未验证事项关闭后，将 PR 从 Draft 变为可发布变更。
