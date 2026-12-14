# 鬼車 V1.0 已知问题与阻塞

| 编号 | 问题 | 影响 | 状态 | 处理计划 |
|---|---|---|---|---|
| GQ-KNOWN-001 | Workspace / Project / Engagement 的完整浏览器操作链仍未 E2E | 无法确认用户能在真实部署中完成项目全生命周期 | OPEN | 使用真实 PostgreSQL 与浏览器完成创建、修改、暂停、删除和隔离测试 |
| GQ-KNOWN-002 | 认证 API 已实现但浏览器登录全链路尚未验收 | 不能宣称登录模块 VERIFIED | OPEN | 完成 CAPTCHA、Argon2id 登录、Session 恢复、CSRF 登出和速率限制 E2E |
| GQ-KNOWN-003 | 三栏 AI 指挥中心、事件流及 SSE 续传仍需完整联调 | 无法确认用户指令、Agent 事件、证据和产物实时可见 | OPEN | 完成真实 API/SSE 浏览器 E2E |
| GQ-KNOWN-004 | 六大领域主动能力尚不完整 | 不能宣称 Web/API/云/APP/小程序/LLM 全部达到实战主动测试能力 | OPEN | 按领域完成已注册 Capability、Tool、授权策略、Evidence 与 Coverage 验收 |
| GQ-KNOWN-005 | 当前只有一个受限 Kali TCP Top-100 指纹能力 | 不等于通用 Kali 工具链或可按需安装任意 Tool | OPEN | 实现受控 Tool Manager、工具来源校验、版本锁定、Environment Revision 和更多固定工具适配器 |
| GQ-KNOWN-006 | Agent-to-Agent Delegation / Messaging / Handoff / Checkpoint / Recovery 尚未实现 | 动态专业化 Profile 与独立 Agent Run 已有，但 spec 11 第 8–13 章的协作通信、委派关系、循环检测、暂停/恢复仍未闭环 | OPEN | 实现父子/Peer Execution 关系、消息信任分层与幂等、大小限制、循环/深度检测、并发/预算、取消、Checkpoint、Recovery 和孤儿回收 |
| GQ-KNOWN-007 | Docker/Kali 真实主机部署尚未完成独立验收 | GitHub CI 不能代替真实 Docker Engine 与 Kali 镜像执行 | OPEN | 在隔离自有靶场执行并保存镜像摘要、容器配置、工具输出和清理证据 |
| GQ-KNOWN-008 | 动态预算映射和原子模型调用预留刚加入当前 HEAD | Profile 限额能否在 PG18 并发条件下完整执行尚待本轮 CI/压力测试 | PENDING | 复验模型/工具次数、执行时长、输出大小和并发竞争 |
| GQ-KNOWN-009 | Draft PR #7 尚未合并；PR 当前 HEAD 的完整流水线仍需最终确认 | 不可发布或宣称 V1.0 完成 | OPEN | 完成本轮 CI、安全审查与真实环境 E2E，再评审是否合并 |
| GQ-KNOWN-010 | 代理、直连与容器出站观测的真实 E2E 未完成 | 容器网络连通不等于测试授权；也不能宣称所有脚本内部流量都已强制授权 | OPEN | 完成代理脱敏、网络路径审计和明确能力边界验证 |
