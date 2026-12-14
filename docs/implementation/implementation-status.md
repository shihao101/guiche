# 鬼車 V1.0 实施状态

当前研发分支：`work/v1.0-dynamic-agent-profile`
当前交付载体：Draft PR [#7](https://github.com/shihao101/guiche/pull/7)
最后更新：2026-12-14

## 总体状态

**当前结论：IN_PROGRESS / NOT READY。** 本分支不是从零空仓库重建，而是在已有 Go / React / Python 代码与 23 份规范之上补齐真实执行和运行时缺口。任何实现代码、Mock 结果或单次 CI 成功都不等于 V1.0 发布完成。

| 阶段 | 内容 | 当前状态 | 说明 |
|---|---|---|---|
| P0 | 工程基线与 CI | IN_PROGRESS | Go、Python、Web、PG18 在提交 `9de4376` 的完整流水线通过；当前 HEAD 的新一轮流水线仍在验证 |
| P1 | 配置、服务生命周期、基础设施 | IN_PROGRESS | 配置和健康检查已存在；Docker/Kali 需要安装部署与运行 E2E |
| P2 | PostgreSQL 18 数据模型 | IN_PROGRESS | 27 组 Up Migration；PG18 完整迁移/完整性测试在 `9de4376` 通过，当前 HEAD 重跑中 |
| P3 | 认证与访问控制 | IN_PROGRESS | Argon2id、图形 CAPTCHA、Session/CSRF API 已实现；浏览器认证 E2E 未验收 |
| P4 | Workspace / Project / Engagement | IN_PROGRESS | 领域模型和部分 API 已有，完整用户操作链仍需验收 |
| P5 | 授权 / 资产 / Scope | IN_PROGRESS | 授权模型与资产 API/UI 已有；授权生命周期、解析边界和跨层一致性仍需 E2E |
| P6 | Model Gateway | IN_PROGRESS | 模型供应商/模型路由基础已实现；需验证真实供应商兼容和失败回退 |
| P7 | AI Orchestrator | IN_PROGRESS | LLM 计划生成、计划校验、计划保存和运行调度基础已实现；持续自主重规划需更多 E2E |
| P8 | Agent Runtime | IN_PROGRESS | 固定 Agent + Run 作用域动态专业化 Profile、租约、快照和预算已接通；Agent 间委派、消息、交接、Checkpoint/Recovery 尚未实现 |
| P9 | Skill / Capability / Knowledge / Memory | IN_PROGRESS | 注册、检索和部分调用链已实现；动态选择、版本、作用域与生命周期需整体验收 |
| P10 | Policy Engine | IN_PROGRESS | 拒绝优先的 R0/R1/R2/R3 策略评估已实现；所有工具入口仍需绕过和集成测试 |
| P11 | Scheduler / Tool Gateway | IN_PROGRESS | Tool Gateway 是内置工具执行入口；任务调度、回收、预算和真实工具闭环需压力测试 |
| P12 | Docker / Kali / Executor | IN_PROGRESS | 已加入 digest-pinned 隔离 Kali 容器和固定 TCP Top-100 Nmap 能力；不是通用 Shell，也不是完整工具目录 |
| P13 | 六大领域能力 | IN_PROGRESS | 六领域当前以基础只读/静态能力为主；只有 Web 增加一个受限 R1 TCP 服务指纹能力，不能宣称六领域实战能力均已完成 |
| P14 | Evidence / Finding / Coverage / Report | IN_PROGRESS | Evidence、LLM Finding Judge、Coverage 和报告上下文存在；全链路业务 E2E 与格式验收未完成 |
| P15 | 中文 Web 工作台与发布验收 | IN_PROGRESS | 资产 UI 等已接入；三栏指挥中心、SSE 事件流和全业务操作仍需完整验收 |

## 本分支已落地的关键增量

- [x] 项目资产 Repository、Service、HTTP API 与前端资产列表/编辑入口。
- [x] Docker Engine 执行管理器和受限 Kali 容器生命周期。
- [x] Kali 镜像摘要固定、容器资源限制、只读根文件系统、能力丢弃和任务后清理。
- [x] 一个固定工具能力：单个明确授权主机的 TCP Top-100 服务指纹；不允许模型传入命令、可执行文件、Nmap flags 或任意参数。
- [x] PostgreSQL 000026 注册 R1 Kali 能力；Planner 计划目录只允许 R0 或成对的 CONTROLLED_ACTIVE/R1，Tool Gateway 执行前仍重新运行 Policy、授权与预算检查。
- [x] 项目/Run 作用域动态 Agent Profile：从全局静态基础 Definition 继承 Schema、Skill、Capability 与预算；能力/预算只可收窄。
- [x] 动态 Profile 与任务在同一事务保存；相同 Run/Task/Proposal 幂等；不能被其他项目或 Run 发现。
- [x] Agent Run 持久化 Profile / Capability / Budget 快照，执行阶段优先使用不可变快照。
- [x] Task 工具调用预算、模型调用预算、执行时长和输出大小开始按 Profile 限制；当前 HEAD 的实现待本轮 CI 最终确认。
- [x] 新增动态 Profile 校验、身份幂等、预算映射和 R0/R1 计划边界单元测试。

## 尚未达到 V1.0 的关键点

- 动态 Agent 已按规范 §1.3 实现“每 Task 专业化 Profile + 独立 Agent Run”，但 spec 11 第 8–9 章的 Parent→Child、Child→Parent、Peer Handoff、Agent Message/Delegation Manager、循环委派检测、委派深度/预算、Agent Checkpoint/Recovery 与孤儿回收仍未实现。
- Kali 目前只有一个固定 Nmap TCP Top-100 Profile；Web/API/云/APP/小程序/LLM 的完整主动测试能力、工具自动安装/版本依赖和真实覆盖矩阵未完成。
- Kali 直连/代理的产品级配置、全链路执行审计、部署安全与真实目标验证仍需独立验收。
- 项目、授权、模型、Orchestrator、Agent、Evidence、Finding Judge、Coverage、Report、SSE UI 尚无一次完整真实环境 E2E 证据。
- PR #7 仍为 Draft，尚未合并到 `main`，不能发布 V1.0。

## 验收原则

未执行的测试保持 NOT_RUN / PENDING；失败的测试必须保留日志和修复提交；只有当前 HEAD 对应的 Go、Python、Web、PostgreSQL 18、真实 Docker/Kali 和完整业务 E2E 全部通过后，才允许讨论 V1.0 VERIFIED。
