# 鬼車 V1.0 已知问题与阻塞

最后更新：2026-12-15
当前研发分支：`integration/v1.0-consolidated`（HEAD `8809205`）

| 编号 | 问题 | 影响 | 状态 | 下一步 |
|---|---|---|---|---|
| GQ-KNOWN-001 | 认证流程尚缺真实浏览器 E2E | 无法宣称登录、Session 恢复、CSRF 登出在完整浏览器路径已验收 | OPEN | 对 CAPTCHA、登录成功/失败、限速、Session 续期/失效、CSRF 和退出执行浏览器 E2E |
| GQ-KNOWN-002 | Model Gateway 尚未用用户配置的真实 Provider 完成端到端联调 | 不能验证真实模型路由、响应格式差异、超时/重试和成本/预算 | OPEN | 在用户环境配置 Provider 后执行连通性、模型发现、规划、分析和 Finding Judge 流程 |
| GQ-KNOWN-003 | 六大领域能力尚未达到完整实战覆盖 | 当前 Web 有被动元数据与单主机 TCP 指纹；API/Cloud/APP/小程序/LLM 主要是静态制品审查 | OPEN | 按领域建立能力包、目标适配器、只读/受控主动测试矩阵、Evidence 和边界用例 |
| GQ-KNOWN-004 | 尚未构建和验证正式 Kali Executor 镜像 | 未验证真实 Docker Daemon、Kali 工具版本、Digest、代理、网络与资源限制 | OPEN | 构建固定 Digest 镜像，在隔离自建环境测试启动、执行、超时、停止和清理 |
| GQ-KNOWN-005 | Agent Runtime 仍缺 Agent-to-Agent Delegation/Messaging 与完整生命周期恢复 | Run 级 Coverage gate → REPLAN_COUNT → REPLAN Turn → Planner 新 Plan 已在分支实现，并由 PG18 集成测试通过；Parent/Child/Peer 消息、循环/深度限制、暂停/取消/Checkpoint/Recovery 未完成 | OPEN | 按第 11 份方案补齐 Agent 委派协议、可信消息存储、预算/循环限制和恢复回归测试 |
| GQ-KNOWN-006 | Skill 动态管理生命周期尚未验收 | 内置 Skill Registry 已完成加载、Front Matter 校验、Profile allowlist、Domain/Capability 过滤和 Prompt 安全注入；但用户 Skill 的 ZIP 导入、审核、版本、激活/停用和隔离执行仍未实现 | OPEN | 补齐第 17 份方案的 ZIP 安全校验、Manifest、输入输出 Schema、隔离与生命周期测试 |
| GQ-KNOWN-007 | 统一活动时间线实时闭环尚未验收 | Outbox 发布、SSE 断线恢复、游标续传、顺序和浏览器实时更新尚未形成完整证据 | OPEN | 补齐 Publisher/SSE 集成、断线重连和 UI E2E |
| GQ-KNOWN-008 | 报告格式与智能叙述能力仍未完整 | Markdown/HTML 快照、Worker、Artifact 持久化和受控下载已通过 PG18 集成测试；PDF/DOCX、AI 辅助叙述、取消/重试和浏览器 E2E 尚未完成 | OPEN | 实现 PDF/DOCX、AI 报告叙述、任务取消/重试及报告 UI E2E |
| GQ-KNOWN-009 | Web UI 尚未通过完整浏览器 E2E | CI 类型检查/生产构建通过，不等于工作台真实 API、活动流、操作和窄屏流程全部可用 | OPEN | 使用 PostgreSQL 18、真实模型配置和测试项目执行浏览器端到端验收 |
| GQ-KNOWN-010 | 最终系统安全加固与生产运维验收尚未完成 | 暂不能将当前研发分支视为可直接部署的安全生产版本 | OPEN | 完成威胁建模、安全配置、权限隔离、凭据处理、审计、升级/故障恢复和回归测试 |
| GQ-KNOWN-011 | 用户本地真实 Docker/Kali 和真实目标测试尚未执行 | 当前 CI 只证明 Fake Engine/自建数据及 PG18 工作流通过 | USER_LOCAL_REQUIRED | 由用户在本地准备固定 Digest Kali 镜像和授权测试资产后执行，保存环境和执行证据 |
| GQ-KNOWN-012 | Executor 最后授权校验依赖数据库中的 Policy Decision / Tool Run 记录 | 需要证明普通 Worker 数据库身份不能伪造 `AUTO_ALLOWED` R1 决策或重写执行记录；否则 Worker 失陷时数据库复核仍可能被伪造数据欺骗 | OPEN | 将 Policy Decision/Tool Run 写入权与 Worker 普通业务 DB 身份隔离，或引入独立、不可伪造的签发/验证边界；补充 Worker 失陷模型的 PostgreSQL 权限与绕过测试 |

## 本轮分支已解决的阻塞

- Run 级 Coverage 自动重规划已在分支实现并通过 PG18 集成测试。
- 报告 Markdown/HTML 快照、Worker、Artifact 持久化、下载与不可变快照校验已通过 PG18 集成测试；CI Run #815 四个 Job 全部成功。

## 已解决的旧阻塞

- Go 源码格式、静态检查、Race 单测与构建：CI #666 通过。
- Python 协议测试：CI #666 通过。
- Web TypeScript 类型检查与生产构建：CI #666 通过。
- PostgreSQL 18 当前 30 组 Migration、Skill Profile 白名单、稳定 Coverage、多轮 Agent 决策、执行步骤谱系、Run 级 Coverage 自动重规划和报告交付：分支 CI Run #815 通过。
- Go 依赖校验文件和 Web 锁文件已纳入仓库工作流；本轮不再将其记录为当前阻塞。

## 证据边界

CI #815 使用 GitHub Actions 环境。报告 PG18 集成测试真实执行报告任务、快照、Markdown/HTML 渲染、Artifact 持久化和下载；不覆盖 PDF/DOCX、真实模型报告叙述或浏览器 E2E。Docker Manager 测试仍使用 Fake Engine，不等价于真实 Docker/Kali 执行。PG18 测试是 CI 创建的独立 PostgreSQL 18 服务，不代表用户本地数据库状态。
