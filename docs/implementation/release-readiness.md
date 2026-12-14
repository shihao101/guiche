# 鬼車 V1.0 发布就绪检查

**当前结论：NOT READY**

## 核心运行与工程
- [ ] Go API 可构建并通过单元测试、竞态测试、静态检查。
- [ ] React + TypeScript 可安装、类型检查和生产构建。
- [ ] Python Executor 协议测试通过。
- [ ] PostgreSQL 18 从空库执行全部 Migration。
- [ ] 服务使用真实依赖健康检查，不以静态状态冒充就绪。

## 产品与业务
- [ ] 用户名 + 密码（最低 8 位）+ 图形验证码登录。
- [ ] Workspace / Project / Engagement / Task 全生命周期可真实操作。
- [ ] 六大领域均有领域能力、覆盖矩阵、证据和报告验收。
- [ ] Orchestrator 能根据真实模型响应动态规划和调整任务。
- [ ] 固定基础 Agent 与动态专业 Agent 能真实运行并持久化状态。
- [ ] Skill / Knowledge / Memory 真实加载、检索、版本和隔离。
- [ ] 人工指令控制台只由 HUMAN_MESSAGE 启动 Command Turn。

## 安全
- [ ] Policy Engine 四种决策通过正向、负向和绕过测试。
- [ ] Tool Gateway 是唯一受控执行入口。
- [ ] API / Worker 不持有 Docker Socket。
- [ ] R2 规则、审批、回滚副本验证和审计完整。
- [ ] DoS、暴力破解、破坏性操作、OT/ICS 主动控制不可绕过。

## 交付和发布
- [ ] SSE / WebSocket 断线恢复、事件排序和 Outbox 一致性通过测试。
- [ ] Evidence 哈希和不可变性通过测试。
- [ ] LLM 漏洞判断不将工具结果直接提升为 CONFIRMED。
- [ ] 报告 Markdown / HTML / PDF / DOCX 生成与一致性验证通过。
- [ ] 安装、升级、服务重启、项目删除和运维 E2E 通过。
- [ ] 所有 P0/P1 任务均为 VERIFIED。
- [ ] 真实模型、真实数据库、真实 Docker/Kali 执行链路有单独的验证证据。

未完成项不得通过隐藏页面、Mock 数据或修改验收标准来绕过。
