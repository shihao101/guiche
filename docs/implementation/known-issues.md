# 鬼車 V1.0 已知问题与阻塞

| 编号 | 问题 | 影响 | 状态 | 处理计划 |
|---|---|---|---|---|
| GQ-KNOWN-001 | Workspace / Project 等业务 Repository 和 API 尚未实现 | 业务工作台无法创建和管理项目 | OPEN | 先完成用户与 Workspace/Project 关系查询，再实现项目 API 与资源归属隔离 |
| GQ-KNOWN-002 | 认证 HTTP 路由已写入，完整闭环尚待实测 | 尚不能宣称浏览器登录已验收 | OPEN | 通过 PostgreSQL 18 集成测试、登录成功/失败、Session 恢复、CSRF 和浏览器 E2E |
| GQ-KNOWN-003 | Web UI 仅为纵向布局骨架 | 不能执行真实项目和 Agent 操作 | OPEN | 真实 API / SSE 联调 |
| GQ-KNOWN-004 | npm package-lock.json 尚未提交 | 前端依赖可复现安装仍未完成 | OPEN | Node 26 工作流通过后提交 lockfile |
| GQ-KNOWN-005 | 当前研发分支尚无绿色 CI 验收结论 | Go / Web / Python / PG18 尚未确认 | OPEN | 已将 work/v1.0-foundation 加入 push CI；读取 Actions jobs/logs 并修复 |
| GQ-KNOWN-006 | Docker Manager 与 Tool Gateway 尚未实现 | 不开放真实工具执行 | OPEN | P10-P12 安全门禁完整验收 |
| GQ-KNOWN-007 | go.sum 尚未提交 | Go 依赖校验文件缺失 | OPEN | Go 1.27.5 工作流通过后提交 go.sum |
| GQ-KNOWN-008 | Migration 尚未在 PostgreSQL 18 真实执行 | DDL 当前只完成静态编写 | OPEN | PostgreSQL 18 integration workflow 通过后再标记 VERIFIED |
| GQ-KNOWN-009 | 当前容器只有 Go 1.23 / Node 22，无 Docker / psql | 无法在该容器本地完成目标版本全栈构建与数据库验证 | BLOCKED | 使用已配置的 Actions Go 1.27.5 / Node 26 / PostgreSQL 18 环境 |
