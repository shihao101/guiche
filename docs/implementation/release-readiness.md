# 鬼車 V1.0 发布就绪检查

**当前结论：NOT READY。** 当前工作在 Draft PR #7 中；不能因 CI 某一版本通过就忽略尚未完成的功能与真实部署验收。

## 工程与数据库
- [ ] 当前 HEAD 的 Go 格式、Vet、Race、单测和构建通过。
- [ ] 当前 HEAD 的 Python 协议测试通过。
- [ ] 当前 HEAD 的 Web 类型检查和生产构建通过。
- [ ] PostgreSQL 18 从空 Schema 应用全部 27 组 Up Migration、重复执行及完整性检查通过。
- [ ] 动态 Profile 创建/幂等/跨项目隔离/任务预算在真实 PostgreSQL 集成测试中通过。
- [ ] Migration rollback 在有动态 Profile 时按保护规则拒绝降级。

## AI 与 Agent Runtime
- [ ] Planner 真实调用模型，理解授权目标、分析上下文并生成可校验计划。
- [ ] R0/R1 计划能力与 Tool Gateway 执行能力一致；R2 逐项授权，DoS/凭据攻击/OT-ICS/破坏性操作始终拒绝。
- [ ] Agent 可按任务动态选择已注册 Skill、Capability 与 Tool。
- [ ] 动态 Agent Profile 具备完整创建、运行、暂停、取消、失败恢复、资源回收和生命周期审计。
- [ ] 按 spec 11 完成 Parent→Child、Child→Parent、Peer Handoff、Agent Message / Delegation Manager、消息信任分层/幂等/大小限制、循环检测、委派深度/数量/并发/预算限制、暂停/取消、Checkpoint/Recovery。
- [ ] Agent 的模型调用、工具调用、时长、并发和输出预算由数据库/执行器强制执行，不只依赖提示词。
- [ ] 自主计划调整能读取新的 Tool Evidence、Coverage 和阻塞项，产生下一版计划。

## 真实执行与安全
- [ ] 真实 Docker Engine / digest-pinned Kali 镜像运行通过。
- [ ] 真实受控靶场验证固定 TCP 指纹能力、授权 Scope、排除 Scope、超时、输出上限和容器清理。
- [ ] 代理/直连、凭据脱敏、网络出站审计通过。
- [ ] 不存在通用 Shell 绕过 Tool Gateway、Policy 或 Scope 的入口。
- [ ] 任意目标未被明确授权时不能执行；资产发现不能自动升级为主动测试授权。
- [ ] R3/UNSUPPORTED/DoS/暴力破解/凭据攻击/OT-ICS 能力不能绕过拒绝规则。

## 六域能力与证据闭环
- [ ] Web、API、云、APP、小程序、LLM 六域各自具备经验证的 Capability、Skill、Tool、Coverage 和 Evidence。
- [ ] 真实工具结果先形成 Evidence，再由 LLM Finding Judge 独立判断；不能相信工具的“漏洞命中”文本。
- [ ] 未测试、已测试无问题、受阻、需人工确认等 Coverage 状态可区分。
- [ ] 覆盖缺口会驱动重规划，不能因为计划创建或工具成功返回就升级 Coverage。
- [ ] 报告 Markdown / HTML / PDF / DOCX 与 Evidence / Finding 状态一致。

## Web 工作台与交付
- [ ] 三栏 AI 指挥中心、人工指令驱动对话、实时 Agent 活动流和右侧项目工作区全部可用。
- [ ] SSE 断线续传、事件序列、Outbox 与产物可见性通过浏览器 E2E。
- [ ] 安装、升级、重启、配置、代理、用户管理、项目删除流程通过部署验收。
- [ ] 当前分支 PR 完成安全审查、CI 和真实环境验收后再合并。
- [ ] 所有 P0/P1 与 V1.0 范围内的关键任务均为 VERIFIED。

不得用 Mock、静态状态、隐藏功能或降低验收标准代替真实实现和真实验证。
