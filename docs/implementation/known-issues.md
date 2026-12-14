# 鬼車 V1.0 已知问题与阻塞

| 编号 | 问题 | 影响 | 状态 | 处理计划 |
|---|---|---|---|---|
| GQ-KNOWN-001 | API 尚未接入 PostgreSQL Repository | 业务 API 不可用；readiness 503 | OPEN | 实现 pgxpool、Repository、真实健康检查 |
| GQ-KNOWN-002 | 认证服务尚未接入 HTTP API，浏览器无法登录 | 暂不能安全登录 | OPEN | 接通 CAPTCHA、登录、Session 恢复、CSRF 和登出路由，并完成真实 PostgreSQL 18 集成测试 |
| GQ-KNOWN-003 | Web UI 仅为纵向布局骨架 | 不能执行真实项目和 Agent 操作 | OPEN | 真实 API / SSE 联调 |
| GQ-KNOWN-004 | npm package-lock.json 尚未生成 | 前端依赖可复现安装仍未完成 | OPEN | 在 Node 26 环境生成并提交 lockfile |
| GQ-KNOWN-005 | 当前研发分支尚无绿色 CI 验收结论 | Go / Web / Python / PG18 尚未确认 | OPEN | 已将 work/v1.0-foundation 加入 push CI；读取 Actions jobs/logs 并修复 |
| GQ-KNOWN-006 | Docker Manager 与 Tool Gateway 尚未实现 | 不开放真实工具执行 | OPEN | P10-P12 安全门禁完整验收 |
| GQ-KNOWN-007 | go.sum 尚未生成 | Go 依赖校验文件缺失 | OPEN | 在 Go 1.27.5 CI 解析依赖后回收并提交 |
| GQ-KNOWN-008 | Migration 尚未在 PostgreSQL 18 真实执行 | DDL 当前只完成静态编写 | OPEN | PostgreSQL 18 integration workflow 通过后再标记 VERIFIED |
| GQ-KNOWN-009 | 当前容器只有 Go 1.23 / Node 22，无 Docker / psql | 无法在该容器本地完成目标版本全栈构建与数据库验证 | BLOCKED | 使用已配置的 Actions Go 1.27.5 / Node 26 / PostgreSQL 18 环境 |
