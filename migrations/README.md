# PostgreSQL 18 Migration 维护规则

V1.0 默认数据库为 PostgreSQL 18。Migration 由 cmd/guiche-migrate 显式执行，不随 API 启动自动执行。

## 当前顺序

| 版本 | 文件前缀 | 内容 |
|---|---|---|
| 000001 | create_system_and_auth | Workspace、用户、Session、一次性 CAPTCHA |
| 000002 | create_projects_and_authorizations | Project、授权、Scope、Engagement、测试身份 |
| 000003 | create_assets_and_tasks | Asset、Task、Dependencies、Budget、Lease |
| 000004 | create_models_and_agents | Model Provider、Model Config、Agent Profile / Run、Usage |
| 000005 | create_skills_and_capabilities | Skill、Skill Version、Capability、Tool Registry |
| 000006 | create_policy_and_execution | Policy Rule / Decision、Approval、Tool Run |
| 000007 | create_coverage_evidence_findings | Coverage、Evidence、Finding、关联和历史 |
| 000008 | create_knowledge_artifacts_events | Knowledge、Artifact、Activity Event、Outbox |
| 000009 | create_operational_records | System Settings / Audit、Project Deletion Job |
| 000010 | create_agent_console | 人工指令对话、Command Turn、Agent Dispatch、附件和事件 |
| 000011 | create_rbac | 平台、Workspace、Project 三层角色与权限 |
| 000012 | create_auth_rate_limits | 登录失败与速率限制审计数据 |
| 000013 | add_captcha_image_storage | 短时验证码图片存储；一次性消费或过期后禁止读取 |
| 000014 | add_project_storage_locations | 固定项目根目录映射和文件系统设备/ inode 身份 |
| 000015 | add_model_invocation_audit | 模型能力快照、LLM 调用与路由审计记录 |
| 000016 | add_runtime_orchestration_and_agent_execution | Runtime Run、Plan Revision、预算账本、Checkpoint 与 Agent Execution 状态 |
| 000017 | enforce_runtime_human_origin | 强制 Runtime Run 只能关联用户命令或受数据库验证的 HUMAN_MESSAGE 控制轮次 |
| 000018 | add_runtime_model_usage_trace | 将模型 Token 用量关联到 Runtime Run、Turn、Task 与 Agent Run |
| 000019 | add_authorization_provenance | 授权来源声明、用户明确确认与撤销信息审计 |
| 000020 | seed_builtin_readonly_tools | 六大测试领域只读内置工具、Capability 映射和版本注册 |
| 000021 | add_task_agent_lease_binding | Task Lease 与 Agent Run 关联，支持过期租约回收和并发预算释放 |
| 000022 | seed_builtin_capabilities_and_agents | 注册六大领域只读 Capability、固定基础 Agent Profile 与权限能力集合 |
| 000023 | add_conversation_event_sequence | 增加 Conversation 全局事件序号，支持 SSE 断线续传与跨 Turn 时间线排序 |
| 000024 | add_knowledge_chunks_and_layered_memory | 增加 Knowledge Chunk、来源审核/引用和 Turn/Run/Task/Project/Global 分层 Memory |
| 000025 | add_finding_judge_model_budget | 独立 LLM Finding Judge 的模型调用、Token 预算与审计追踪 |
| 000026 | add_kali_tcp_fingerprint | 固定 Nmap TCP Top-100 服务指纹能力、Kali Tool 注册与 R1 风险分类 |
| 000027 | enable_builtin_agent_skills | 将各领域内置 Skill allowlist 绑定到固定基础 Agent Profile |
| 000028 | add_project_scoped_dynamic_agent_profiles | 项目/Run 作用域动态 Agent Profile、基础 Definition 继承与幂等创建键 |
| 000029 | enable_bounded_multi_round_agent_decisions | 为固定基础 Agent 设置受控多轮模型/工具/时间预算上限，动态 Profile 只能继承或收窄 |
| 000030 | create_report_generation | 报告快照、生成任务、格式产物和 Worker 租约 |
| 000031 | add_agent_delegation_messaging_checkpoints | Agent 委派、消息邮箱、Checkpoint 与恢复血缘 |
| 000032 | add_agent_collaboration_delivery_indexes | 委派父链与消息投递/重试查询索引 |
| 000033 | add_worker_instance_lifecycle | 多实例 Worker 注册、心跳租约、重启计数和过期实例识别 |
| 000034 | add_managed_skill_content | 持久化用户导入 Skill 的不可变版本内容，支持管理生命周期 |
| 000035 | create_tool_deployments | Tool 镜像部署状态与事件历史 |
| 000036 | extend_tool_deployment_lifecycle | Tool 卸载生命周期 |
| 000037 | extend_tool_healthcheck_lifecycle | Tool 独立健康检查状态与事件 |
| 000038 | project_skill_binding_actor | 项目 Skill 绑定的操作用户审计 |
| 000039 | bounded_task_retry_schedule | Task 暂时性模型错误重试时间 |
| 000040 | add_tool_deployment_operation_fencing | Tool 部署操作代次，防止过期操作覆盖新操作 |
| 000041 | add_api_evidence_reviewer_profile | API Evidence 独立审查动态 Agent Profile，能力受父 Task allowlist 限制 |
| 000042 | add_web_tcp_fingerprint_skill | 将受限 TCP Top-100/Top-1000 扫描策略注入 Web Specialist 内置 Skill 指引 |
| 000043 | add_finding_deduplication_fingerprint | Engagement 范围 Finding 指纹、证据合并与重复记录审计 |
| 000044 | add_api_safe_endpoint_probe | 为 API Specialist 注册单次、精确授权范围的无凭据 HTTPS GET 动态观察能力 |
| 000045 | add_web_well_known_resource_review | 为 Web Specialist 注册 security.txt、robots.txt、sitemap.xml 三种固定路径的一次性 HTTPS 被动检查 |
| 000066 | remove_builtin_agent_workload_ceilings | 清除内置 Agent Profile 隐式工作量预算；未配置表示不限轮次和工具调用 |
| 000067 | add_authenticated_domain_endpoint_probes | 为 API、移动 APP、小程序和云 API 增加 HTTPS Origin 绑定的项目测试身份及认证态只读观察能力；Tool 预算零值表示不设上限 |
| 000068 | add_kali_udp_service_fingerprint | 增加 Nmap UDP 服务指纹固定执行配置及最小 NET_RAW 容器权限 |
| 000069 | classify_udp_fingerprint_as_read_only | 将 UDP 服务指纹归类为受控只读主动观察 R1，避免错误触发 R2 状态变更/回滚要求 |
| 000070 | add_authenticated_llm_interaction_probe | 为 LLM Specialist 增加带项目 Test Identity 的 OpenAI-compatible 单次 Chat Completion 运行时交互能力 |
| 000071 | enable_llm_authenticated_interaction_skill | 将 LLM 认证态交互与函数调用观察作为可选 Skill 指引提供给 LLM Specialist |

## 执行

    GQ_DATABASE_URL='postgres://USER:PASSWORD@HOST:5432/guiche?sslmode=verify-full' make migrate

生产环境应使用受保护的服务环境变量或 Secret 管理器注入数据库连接串；不得提交到 Git、README、日志或错误响应。

## 不可变规则

- 已应用的 *.up.sql 永远不可修改。
- 修改已发布结构必须新增更高版本 Migration。
- Migration 在事务中执行，业务 DDL 和历史记录原子提交。
- Migration Runner 采用 PostgreSQL advisory lock，防止多进程同时升级。
- Runner 保存文件名和 SHA-256；若已应用版本的内容或文件名变化，升级直接失败。
- Down Migration 仅用于隔离开发/测试环境和经批准的回退，不得在生产环境自动运行。
- 生产回退不能替代用户决定的备份策略；项目数据不自动备份。

## 验证

GitHub Actions 的 PostgreSQL 18 integration job 会从空 Schema 应用全部 71 组迁移、重复执行验证幂等，并验证项目路径不可变、授权项目隔离及 HUMAN_MESSAGE 来源约束。

未获得绿色实际测试结果前，Migration 状态保持 TESTING / BLOCKED，不得标记 VERIFIED。
