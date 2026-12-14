# 鬼車（Guiche）

鬼車是通用型、实战型 AI 自主渗透测试智能体。AI 负责理解目标、规划测试、选择能力、组织 Agent 和分析证据；Go Runtime 负责执行状态、并发、预算、生命周期和安全控制；所有实际工具执行必须经过 Policy Engine 与 Tool Gateway。

> 当前状态：V1.0 从零工程基线建设中。仓库目前以 23 份正式规范为研发依据；尚未宣称具备完整渗透测试能力。

## 技术基线
- Go：核心服务、Orchestrator、Agent Runtime、Policy Engine、Worker。
- Python：受控的专业执行器与扩展分析能力。
- React + TypeScript：Web UI。
- PostgreSQL：权威结构化业务状态。
- Docker Engine + 固定 Digest 的 Kali 镜像：隔离工具执行环境。
- SSE + WebSocket：实时交互与事件通信。

## 仓库结构
- cmd：可执行程序入口。
- internal：内部业务模块和平台基础设施。
- configs：非敏感配置示例。
- migrations：数据库迁移。
- python：Python 执行器。
- web：React + TypeScript 前端。
- skills：内置 Skill。
- deployments：部署定义与脚本。
- tests：集成、安全、契约与 E2E 测试。
- docs/specifications：23 份正式项目规范。
- docs/implementation：研发台账、设计决策和验收证据索引。

## 本地开发
要求 Go 1.27.5（以发布清单锁定的 Toolchain 为准）。

运行 make check 和 make build。

数据库结构通过独立命令显式升级（不会在 API 进程启动时静默修改数据库）：

```bash
GQ_DATABASE_URL='postgres://...' make migrate
```

Migration Runner 使用 advisory lock、逐版本事务、SHA-256 校验和历史表；已应用迁移的内容发生变化会直接拒绝。

当前启动入口提供基础健康检查：
- GET /health/live：进程存活检查。
- GET /health/ready：依赖就绪检查。
- GET /version：构建版本信息。

在 PostgreSQL、认证、Policy 和核心依赖接通前，服务不会宣称业务就绪。

## 安全边界
- 任何目标测试都必须具有明确授权范围。
- 工具执行只能通过 Policy Engine 和 Tool Gateway。
- 禁止将 Docker Socket 暴露给普通 API 或 Worker。
- 默认拒绝破坏性、不可逆、DoS、暴力破解和 OT/ICS 主动控制行为。
- 真实测试仅针对明确授权的资产和隔离环境。
- 不提交 API Key、密码、Token、私钥或其他 Secret。

## 研发状态
查看 docs/implementation/ 中的实施状态、任务台账、依赖图、已知问题和测试证据索引。只有具备真实实现和可复核测试证据的任务才能标记为 VERIFIED。
