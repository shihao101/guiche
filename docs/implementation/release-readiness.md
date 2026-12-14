# 鬼車 V1.0 发布就绪检查

**当前结论：NOT READY**

当前 main 已整合 29 组 Migration、动态 Agent Profile、Run 历史重规划及独立 Kali Executor；最近 Coverage 主线修复正在重新运行 CI，但六大领域实战能力、真实 Docker/Kali、真实模型、完整 Agent 多轮自主闭环、实时事件、报告交付、浏览器 E2E 和最终系统安全加固仍未全部通过。因此不能发布为完整 V1.0。

## 核心运行与工程

- [x] Go checks：格式化、Vet、Race 单测与构建通过 GitHub Actions CI #666。
- [x] React + TypeScript：类型检查和生产构建通过 CI #666。
- [x] Python Executor 请求协议测试通过 CI #666。
- [x] PostgreSQL 18：当前 29 组 Migration 在 CI 空库执行成功；现有认证、项目、模型和 Runtime 集成测试通过 CI #666。
- [ ] 用户目标 Linux 环境的服务安装、启动、重启、日志、健康检查和故障恢复通过验收。
- [ ] 真实 Docker Daemon 与正式 Digest Kali 镜像通过启动、执行、超时、停止、清理与资源隔离测试。

## 产品与业务

- [ ] 用户名 + 密码（最低 8 位）+ 图形验证码的完整浏览器流程通过 E2E。
- [ ] Workspace / Project / Engagement / Authorization / Asset / Task 从 UI 到数据库的全生命周期通过 E2E。
- [ ] 六大领域（Web、API、Cloud、APP、小程序、LLM）分别具备实测能力、覆盖矩阵、证据和报告验收；当前仅有局部能力，不能打勾。
- [ ] Orchestrator 使用真实模型完成动态计划、任务依赖、执行反馈、有界多轮决策、Coverage 驱动的重规划和停止条件。
- [ ] 固定基础 Agent 与动态专业 Agent 能根据任务创建/调度/终止，状态持久化并可恢复。
- [x] 内置 Skill Registry 的 Front Matter、Profile allowlist、Domain/Capability 过滤与 Prompt 不可信上下文测试通过 CI #666。
- [ ] 用户 Skill 的 ZIP 导入、审核、版本、激活/停用、Manifest/输入输出 Schema 和隔离执行通过测试。
- [ ] Knowledge 信任等级、检索来源审计和 Memory 生命周期通过项目隔离测试。
- [ ] 人工指令控制台仅允许 HUMAN_MESSAGE 创建控制轮次，并在 UI 中支持持续对话、暂停/继续/取消。

## 安全与授权

- [ ] Policy Engine 四种决策、R0–R3 风险分级和拒绝优先策略通过完整正向/负向/绕过测试。
- [ ] Tool Gateway 是所有工具执行的唯一强制入口，越权目标、过期授权、排除资产、预算超限均失败关闭。
- [ ] API、Worker、Python Executor、Agent 和 Kali 容器不持有/挂载 Docker Socket；独立 Go Executor 的 UDS 权限与运行账户通过目标 Linux 部署核验。
- [ ] R2 单项审批、执行前指纹绑定、回滚副本验证和不可抵赖审计完整。
- [ ] DoS、暴力破解、破坏性数据库语句/文件覆盖、未授权目标和 OT/ICS 主动控制不可绕过。
- [ ] 凭据加密、Session/CSRF、CORS、路径与文件上传、容器/Unix Socket 权限、依赖供应链完成最终安全审计。

## AI 判断、证据和交付

- [ ] Finding Judge 使用真实模型，对完整性有效且来源可追溯的 Evidence 独立判断；工具输出不能直接成为 CONFIRMED。
- [ ] 多轮 Agent 执行能识别覆盖缺口、根据新 Evidence 修订计划，并在预算/时间/授权边界内停止。
- [ ] Evidence 哈希、完整性、来源、项目隔离、不可变性与文件落盘一致性通过测试。
- [ ] Coverage 状态必须由真实执行与 Evidence 支撑，未执行项保持 NOT_TESTED/BLOCKED。
- [ ] Report Snapshot、模板、Markdown/HTML/PDF/DOCX 实际生成、哈希、权限和下载流程通过验证。
- [ ] SSE/事件 Outbox 顺序、去重、游标、断线恢复与 UI 时间线实时渲染通过测试。

## 交付门禁

- [ ] 安装、升级、迁移回滚边界、项目删除、运行中断、进程重启和数据清理 E2E 通过。
- [ ] 所有 P0–P15 任务按第 05/22 份方案逐项提供当前 HEAD 的可复核证据并达到 VERIFIED。
- [ ] 真实模型、真实数据库、真实 Docker/Kali 的证据分开记录；Stub/Mock 仅作为单元测试。
- [ ] 用户完成本地授权测试资产的真实测试并确认结果。

未完成项不得通过隐藏页面、Mock 数据、扩大授权或修改验收标准来绕过。真实目标验证由用户在自己的本地授权环境执行。
