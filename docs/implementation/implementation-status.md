# 鬼車 V1.0 实施状态

当前阶段：P0 / P1 工程基线、P2 PostgreSQL 和 P3 认证基础实现并行推进
研发分支：work/v1.0-foundation
最后更新：2026-12-14

## 总体状态

| 阶段 | 内容 | 状态 |
|---|---|---|
| P0 | 项目工程基线 | IN_PROGRESS |
| P1 | 基础设施和服务启动 | IN_PROGRESS |
| P2 | 领域模型与 PostgreSQL 18 持久化 | IN_PROGRESS |
| P3 | 身份认证与访问控制 | IN_PROGRESS |
| P4 | Workspace、Project、Engagement | NOT_STARTED |
| P5 | 授权与资产基础 | NOT_STARTED |
| P6 | Model Gateway | NOT_STARTED |
| P7 | AI Orchestrator | NOT_STARTED |
| P8 | Agent Runtime | NOT_STARTED |
| P9 | Skill 与 Knowledge | NOT_STARTED |
| P10 | Policy Engine | IN_PROGRESS |
| P11 | Scheduler 与 Tool Gateway | NOT_STARTED |
| P12 | Docker、Kali 与 Executor | NOT_STARTED |
| P13 | 六大领域能力 | NOT_STARTED |
| P14 | Evidence、Finding、Coverage、Report | IN_PROGRESS |
| P15 | Web UI 联调与发布验收 | NOT_STARTED |

## 已写入研发分支的实现

- [x] 核实 23 份规范文档编号连续。
- [x] 创建隔离开发分支并保持 main 规范基线不变。
- [x] 建立 Go Module、服务入口、配置校验、HTTP 生命周期和健康端点代码。
- [x] 建立 React + TypeScript 纵向优先中文工作台骨架。
- [x] 建立 Python 严格请求信封协议；未知操作默认拒绝。
- [x] 建立 Go Policy Engine 第一版确定性评估器与单元测试。
- [x] 建立 000001～000013 共 13 组 PostgreSQL Migration 文件。
- [x] 建立嵌入式 Migration Runner、advisory lock、事务与 SHA-256 校验。
- [x] 建立人工对话控制台 Human Message 来源门禁数据库触发器。
- [x] 建立 PostgreSQL 18 CI integration job 和关键约束集成测试。
- [ ] CI 绿色运行结果和 go.sum / package-lock 仍待确认。
- [ ] Migration 尚未在真实 PostgreSQL 18 环境执行确认。
- [x] 建立 Argon2id 密码哈希、8 位最小密码策略、图形验证码生成与一次性校验、服务端 Session Repository。
- [x] 建立首次管理员交互式 CLI 初始化入口；无默认账号密码，明文密码不作为命令行参数。
- [x] 认证 HTTP 路由已接入 API 服务：CAPTCHA/PNG、登录、Session 查询、CSRF 退出；API 启动连接 PostgreSQL 并检查 Schema 版本。
- [x] CAPTCHA PNG 只允许相同客户端绑定读取，并在一次性消费或到期后禁止读取。
- [x] CAPTCHA 创建按 IP + 10 分钟窗口限速，使用 PostgreSQL advisory lock 防止并发绕过。
- [ ] 认证 HTTP 全链路尚待 PostgreSQL 18 集成与浏览器 E2E 验收；Workspace/Project API、Model Gateway、Agent Runtime、Tool Gateway 尚未接通。

## 验收状态

当前没有宣称任何完整业务模块达到 VERIFIED。代码已写入不等于真实测试通过；CI pending、缺少运行环境和真实依赖的任务继续保持待验证状态。
