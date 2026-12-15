# 鬼車 V1.0 测试证据索引

最后更新：2026-12-15
当前研发分支：`integration/v1.0-consolidated`（HEAD `8809205`）；main 基线 `fbf4b97`

本文件只记录实际执行过的测试与可复核证据。源码存在、Mock 成功或 CI 某一 Job 通过，不代表完整产品模块已验收。

| 证据编号 | 模块 | 命令 / 工作流 | 状态 | 证据与边界 |
|---|---|---|---|---|
| GQ-EVID-P00-001 | Go 工程、静态检查、Race 单测和构建 | GitHub Actions Guiche CI | PASSED | [CI](https://github.com/shihao101/guiche/actions/runs/49316714894)；提交 `9322b1c7d2b6a52cbea41c8096c30874d37d5678` |
| GQ-EVID-P00-002 | Python Executor 协议 | GitHub Actions Guiche CI #666 | PASSED | [CI #666](https://github.com/shihao101/guiche/actions/runs/49316714894)；严格请求协议测试，不代表真实目标执行 |
| GQ-EVID-P00-003 | Web 类型检查与生产构建 | GitHub Actions Guiche CI #666 | PASSED | [CI #666](https://github.com/shihao101/guiche/actions/runs/49316714894)；无浏览器 E2E |
| GQ-EVID-P02-001 | PostgreSQL 18 Migration 与既有集成测试 | GitHub Actions Guiche CI #666 | PASSED | [CI #666](https://github.com/shihao101/guiche/actions/runs/49316714894)；历史 CI #666 只验证当时的 27 组 Migration；当前 30 组 Migration 由分支 Run #815 在 PostgreSQL 18 空 Schema 验证 |
| GQ-EVID-P12-001 | Docker Manager 固定工具参数、输入拒绝与容器生命周期 | `go test -race ./internal/dockerexec`（CI #666） | PASSED | 使用 Fake Engine；未连接真实 Docker Daemon |
| GQ-EVID-P12-002 | Kali Tool Gateway 授权范围门禁 | `go test -race ./internal/toolgateway`（CI #666） | PASSED | 测试未授权/多目标/排除范围/模型伪造参数拒绝 |
| GQ-EVID-P12-003 | 专用 Executor Unix Socket 协议 | `go test -race ./internal/dockerexec`（CI #666） | PASSED | 测试 UDS 往返、0660 权限、活动 Socket 不可替换、关闭清理、未知 JSON 字段拒绝 |
| GQ-EVID-P09-001 | 内置 Skill Front Matter/Registry/白名单/领域与 Capability 过滤/Prompt 信任边界 | `go test -race ./internal/skillruntime ./internal/runtime`（CI #666） | PASSED | 7 个内置 Skill；Profile allowlist 生效；未声明 Capability 的 Skill 不注入；Skill 作为不可信 User Context，不得授权或覆盖 Policy |
| GQ-EVID-P09-002 | PostgreSQL Agent Profile Skill allowlist 迁移 | PG18 Runtime integration（CI #666） | PASSED | Migration 000027；断言 7 个领域 Agent Profile 均包含 `evidence-analysis` |
| GQ-EVID-P12-004 | 真实 Docker Daemon + Kali Digest 镜像 | 用户本地环境 | NOT_RUN | 尚未构建并运行正式 Kali 镜像 |
| GQ-EVID-P06-001 | 真实模型 Provider 与模型规划/判断端到端 | 用户配置的 Provider | NOT_RUN | CI 中的确定性 Stub 不代替真实 Provider |
| GQ-EVID-P15-001 | 浏览器登录/工作台/实时活动流 E2E | 用户本地/浏览器测试环境 | NOT_RUN | CI 仅完成 Web 类型检查与构建 |
| GQ-EVID-REAL-001 | 授权真实目标测试 | 用户本地授权环境 | USER_LOCAL_REQUIRED | 本会话未访问任何真实目标，也未执行实际网络扫描 |

## 当前研发分支 CI（提交 `8809205`）

| Job | 状态 | 证据 |
|---|---|---|
| Go checks | PASSED | [Run #815](https://github.com/shihao101/guiche/actions/runs/49429326192) |
| Python protocol tests | PASSED | [Run #815](https://github.com/shihao101/guiche/actions/runs/49429326192) |
| Web checks | PASSED | [Run #815](https://github.com/shihao101/guiche/actions/runs/49429326192) |
| PostgreSQL 18 Migration/integrity/reporting integration | PASSED | 30 migrations; report snapshot/worker/Markdown+HTML Artifact/download/immutability test; [Run #815](https://github.com/shihao101/guiche/actions/runs/49429326192) |

## 最新 main CI（提交 `e7b45ab`）

| Job | 状态 | 证据 |
|---|---|---|
| Go checks | PASSED | [Run #49343727407](https://github.com/shihao101/guiche/actions/runs/49343727407) |
| Python protocol tests | PASSED | [Run #49343727407](https://github.com/shihao101/guiche/actions/runs/49343727407) |
| Web checks | PASSED | [Run #49343727407](https://github.com/shihao101/guiche/actions/runs/49343727407) |
| PostgreSQL 18 Migration/integrity/Runtime integration | PASSED | 29 migrations and bounded multi-round Agent integration assertions (historical main baseline); [Run #49343727407](https://github.com/shihao101/guiche/actions/runs/49343727407) |

## 历史 CI #666 Job 结果

- Go checks：SUCCESS
- Python protocol tests：SUCCESS
- PostgreSQL 18 migration and integrity tests：SUCCESS
- Web checks：SUCCESS

工作流链接：[GitHub Actions run #666](https://github.com/shihao101/guiche/actions/runs/49316714894)

## 规则

- PASSED 只能用于有真实执行记录的测试项，且必须写明使用的依赖和测试边界。
- Fake/Mock/Stub 测试必须明确标注，不得替代真实集成和真实环境测试。
- FAILED 必须保留日志和复现方式；BLOCKED 必须说明缺少的依赖/环境。
- CI 全绿只证明列出的自动化步骤通过，不自动将 P0–P15 的整个阶段标记为 VERIFIED。


| GQ-EVID-P07-REPLAN-001 | Run 级 Coverage 自动重规划 | GitHub Actions Run #787（Go + PostgreSQL 18 集成测试） | PASSED | [CI Run #787](https://github.com/shihao101/guiche/actions/runs/49424270298)；Commit `3b098a096888989b9643aeebdffb080a044a9e4b`。覆盖最后 Task 完成、全局 NOT_TESTED Coverage 触发、BLOCKED 不自动重试、REPLAN_COUNT 预算台账、Run 重新排队、Planner 复用 REPLAN Turn、Plan Revision=2。仅证明 CI 中 PG18 与测试 Model Gateway 流程，不等于用户本地部署或真实 Provider 验收。

| GQ-EVID-P14-001 | 报告 Snapshot / Worker / Markdown+HTML Artifact / 下载 / 不可变性 | `go test -tags integration -count=1 -v ./internal/reporting`（GitHub Actions Run #815） | PASSED | PostgreSQL 18 独立 Schema；真实执行报告生成任务并验证快照、两个格式文件、SHA-256、下载内容和快照 UPDATE 被拒绝；不覆盖 PDF/DOCX、真实模型叙述或浏览器 E2E |
