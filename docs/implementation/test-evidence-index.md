# 鬼車 V1.0 测试证据索引

本文件只记录实际执行过的测试与可复核证据。源代码文件存在不代表测试已经通过。

| 证据编号 | 模块 | 命令 / 工作流 | 状态 | 证据 |
|---|---|---|---|---|
| GQ-EVID-P00-001 | Go 工程基线 | GitHub Actions Guiche CI | PENDING | 等待读取工作流结果 |
| GQ-EVID-P00-002 | Python 执行器协议 | python -m unittest discover -s tests | NOT_RUN | 尚未在受控环境执行 |
| GQ-EVID-P00-003 | Web UI | npm run typecheck / npm run build | PENDING | 等待工作流结果 |

## 规则
- PASSED 只能在获得真实执行结果后使用。
- FAILED 必须保留日志和复现方式。
- BLOCKED 必须说明缺少的依赖或环境。
- Mock / Stub 测试必须明确标注，不得替代真实集成测试。
