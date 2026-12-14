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
| GQ-P02-DATA-001 | 核心领域数据库模型 | IMPLEMENTED | 已建 10 组 Migration；待 PG18 执行 |
| GQ-P02-DATA-002 | Repository 接口与实现 | NOT_STARTED | pgx Repository、事务、项目隔离 |
| GQ-P02-DATA-003 | 版本化 Migration Runner | IMPLEMENTED | advisory lock、checksum、单迁移事务；待集成测试 |
| GQ-P02-DATA-004 | 活动事件与 Outbox 存储 | IMPLEMENTED | DDL 已建；待真实 Publisher / API |
| GQ-P02-DATA-005 | 项目不可变路径与删除记录 | IMPLEMENTED | 路径触发器及删除 Job DDL；删除执行流程未接通 |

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
