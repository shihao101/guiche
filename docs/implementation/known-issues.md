# 鬼車 V1.0 已知问题与阻塞

| 编号 | 问题 | 影响 | 状态 | 处理计划 |
|---|---|---|---|---|
| GQ-KNOWN-001 | 当前 API 尚未接入 PostgreSQL | 业务 API 不可用；readiness 保持 503 | OPEN | P2 完成真实连接池、迁移和健康检查 |
| GQ-KNOWN-002 | 账号认证与图形验证码尚未实现 | 暂不能对外提供登录 | OPEN | P3 实现 Argon2id、CAPTCHA、Session、CSRF |
| GQ-KNOWN-003 | Web UI 仅为纵向布局骨架 | 不能执行真实项目和 Agent 操作 | OPEN | P15 完成真实 API / SSE 联调 |
| GQ-KNOWN-004 | npm lockfile 尚未生成 | 前端依赖的可复现安装仍需完善 | OPEN | 在可执行 Node 环境生成并提交 package-lock.json |
| GQ-KNOWN-005 | Go / Web CI 尚待确认运行结果 | 本轮代码未获自动化验收 | OPEN | 检查 GitHub Actions 并修复失败项 |
| GQ-KNOWN-006 | Docker Manager 与 Tool Gateway 尚未实现 | 不开放任何工具执行 | OPEN | P10-P12 通过安全门禁后再开放 |
