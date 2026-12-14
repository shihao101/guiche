# 鬼車 V1.0 测试证据索引

本文件只记录已实际执行的检查；源代码存在、工作流排队或 Mock 测试均不等于 VERIFIED。

| 证据编号 | 模块 | 工作流 / 命令 | 状态 | 证据 |
|---|---|---|---|---|
| GQ-EVID-P00-001 | Go / Python / Web / PostgreSQL 18 | GitHub Actions run `49316797320`，提交 `9de43762a84e2657fe491379f7ee6ff693db4e60` | PASSED | [完整流水线](https://github.com/shihao101/guiche/actions/runs/49316797320)；Go、Python、Web、PG18 migration/integrity jobs 均成功 |
| GQ-EVID-P00-002 | 当前 HEAD Go / Python / Web / PostgreSQL 18 | GitHub Actions run `49317125814`，提交 `57c857dd5866a6cb57b2e6bef8248e58375d0798` | PENDING | [当前流水线](https://github.com/shihao101/guiche/actions/runs/49317125814)；Python 已成功，Go job 执行中；Web 与 PG18 job 尚待依赖完成 |
| GQ-EVID-P08-001 | 动态 Agent Profile 校验 | `go test ./internal/runtime`（包含 factory 单元测试） | PASSED_AT_9de | 通过上述 9de 提交的 Go Race/Unit job；当前 HEAD 增加预算实现后需重跑 |
| GQ-EVID-P12-001 | Docker/Kali / Tool Gateway | CI 单元与构建检查 | PASSED_AT_9de | 仅证明 Go 代码检查通过；不代表真实 Docker Engine 或 Kali 靶场 E2E |
| GQ-EVID-P12-002 | Kali TCP Top-100 固定能力 | 真实 Docker Engine + 自有靶场 | NOT_RUN | 尚无真实主机运行证据 |
| GQ-EVID-P15-001 | 浏览器三栏工作台与 SSE 全链路 | 浏览器 E2E | NOT_RUN | 尚无真实浏览器会话证据 |

## 规则

- PASSED 只能指向一个明确提交 SHA 和实际完成的工作流。
- 新提交必须重新验证；旧提交成功不能自动代表当前 HEAD 成功。
- FAILED 必须保留日志和复现方式。
- BLOCKED 必须说明缺少的依赖或环境。
- Mock / Stub 结果必须单独标注，不得替代真实集成测试。
