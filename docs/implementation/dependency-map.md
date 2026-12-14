# 鬼車 V1.0 模块依赖关系

P0 工程基线
  ↓
P1 基础设施和服务生命周期
  ↓
P2 Domain / PostgreSQL / Repository / Migration
  ├── P3 身份认证与访问控制
  └── P4 Workspace / Project / Engagement
         ↓
      P5 授权与资产
         ├──────────────┐
         ↓              ↓
      P6 Model       P10 Policy
         ↓              │
      P7 Orchestrator   │
         ↓              │
      P8 Agent Runtime │
         ↓              │
      P9 Skill/Knowledge
         └──────┬───────┘
                ↓
      P11 Scheduler / Tool Gateway
                ↓
      P12 Docker / Kali / Python Executor
                ↓
      P13 六大领域能力
                ↓
      P14 Evidence / Finding / Coverage / Report
                ↓
      P15 Web UI 联调、部署与 E2E

该图是实施依赖视图，不替代各规范中的详细流程。Policy 核心评估和单元测试可以提前实施；在 Policy 与 Tool Gateway 真实门禁通过之前，不开放真实工具执行。
