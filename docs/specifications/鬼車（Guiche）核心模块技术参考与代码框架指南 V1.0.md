# 鬼車（Guiche）核心模块技术参考与代码框架指南 V1.0

**文档性质：** 核心技术参考与研发指导文档  
**适用项目：** 鬼車（Guiche）通用型 AI 自主渗透测试智能体  
**对应基线：**

- 《鬼車通用型 AI 自主渗透测试智能体总体架构设计 V1.0》

- 《鬼車研发实施方案 V1.2》

- 《鬼車产品需求与 Web UI 详细设计规范 V1.0》

**主要读者：** 后端研发人员、前端研发人员、AI Agent 编程实施人员、架构审核人员。

---

# 第一章 文档目的与使用规则

## 1.1 文档目的

本指南用于解决鬼車项目研发中的三个核心问题：

1. **核心系统如何设计和编码。** 明确 Go 核心服务、AI Orchestrator、Agent Runtime、模型适配、任务调度、安全策略、工具执行、数据存储等模块的职责、接口和代码组织方式。

2. **Agent 如何获得和使用专业能力。** 明确 Agent Skills 的结构、注册、加载、组合、执行边界、版本管理，以及技能与工具、能力、策略之间的关系。

3. **六大测试领域的知识如何组织。** 建立 Web、API、云、移动 APP、小程序、LLM 应用安全六个领域的知识结构，让 AI 能够根据任务选择知识、规划测试、收集证据和判断结果。

本指南不是单纯的代码目录介绍，也不是一套可直接复制后就能运行的完整软件源码。

它提供的是：

- 推荐代码仓库结构；

- 核心模块接口定义；

- 关键数据结构；

- 核心流程参考代码；

- 技能目录和样例；

- 六大领域知识框架；

- 数据库结构参考；

- Docker/Kali 执行架构；

- 前后端接口约定；

- 端到端运行流程；

- 测试与验收要求。

代码示例用于明确模块边界和接口设计。实施时必须补全数据库实现、错误处理、并发控制、日志、测试和安全校验，不能把示例代码中的省略部分当作已完成的生产能力。

## 1.2 三类规则

本指南中的所有技术要求分为三类。

| 类型       | 含义                                     | 实施要求                   |
| ---------- | ---------------------------------------- | -------------------------- |
| 强制约束   | 已经在总体架构、实施方案或产品规范中确定 | 不得擅自修改               |
| 推荐实现   | 本指南提供的建议技术方案                 | 原则上采用，调整时说明理由 |
| 可扩展设计 | 为后续扩展预留的接口和能力               | 第一版不要求全部实现       |

例如：

- Go 自研 Orchestrator 是强制约束。

- PostgreSQL 是权威结构化状态存储是强制约束。

- 先用 PostgreSQL 任务队列，不急于引入 Redis，是推荐实现。

- 后续增加外部 Agent 协议适配器，是可扩展设计。

## 1.3 研发过程中必须始终遵守的原则

**第一，AI 负责决策，不负责突破系统边界。**

AI 可以提出计划、动态创建专业 Agent、请求使用工具、调整测试优先级，但不能直接绕过 Go 层的策略判断、任务预算、授权范围和工具执行网关。

**第二，工具结果不能直接等同于漏洞结论。**

工具只能提供原始响应、检测信号、候选发现和辅助信息。所有最终漏洞结论必须由 LLM 结合证据进行分析判断，并保留对应证据和判断理由。

**第三，技能不等于权限。**

Skill 只能提供工作方法、测试知识、流程指导和输入输出约定。Skill 中写了允许执行某操作，不代表系统真的允许执行该操作。

**第四，任务状态不能只保存在模型上下文中。**

任务、Agent、事件、工具调用、授权决策、证据、漏洞、覆盖情况和输出物必须持久化。模型上下文丢失、模型切换、进程重启，都不应导致任务状态丢失。

**第五，所有执行必须经过统一执行体系。**

Agent、Skill、Capability、Plugin 不允许直接绕开 Tool Gateway 调用宿主机 Shell、Docker 或 Kali 工具。

**第六，不允许使用伪完成掩盖工程缺失。**

接口存在不代表业务已经接通；能够调用模型不代表 Agent 已经具备自主工作能力；能够启动工具不代表任务执行链路已经完整。

---

# 第二章 技术选型与整体代码架构

## 2.1 推荐技术栈基线

| 层次           | 推荐技术                        | 主要职责                                |
| -------------- | ------------------------------- | --------------------------------------- |
| 后端核心       | Go                              | API、Orchestrator、调度、策略、执行控制 |
| Agent 执行辅助 | Python                          | 需要 Python 生态的受控执行能力          |
| 前端           | React + TypeScript              | 管理后台、项目工作台、实时指挥中心      |
| 数据库         | PostgreSQL                      | 权威结构化数据和任务状态                |
| 项目文件       | Linux 宿主机文件系统            | 证据、报告、输出物、附件                |
| 工具环境       | Kali Linux Docker               | 工具安装、隔离和实际执行                |
| 实时通信       | SSE + WebSocket                 | 活动事件、任务状态、交互控制            |
| 模型接入       | 多协议 Adapter                  | OpenAI 兼容、Anthropic、Gemini、Ollama  |
| 容器管理       | Docker Engine API               | 容器生命周期和资源约束                  |
| 日志与链路     | 结构化日志 + OpenTelemetry 接口 | 诊断、追踪、性能观察                    |

Go 工具链建议以 **Go 1.27.5** 作为当前研究时点的基线版本，并通过正式构建环境锁定实际使用版本。Go 官方发布记录显示，该版本于 2026 年 12 月 8 日发布。正式实施时仍应检查安全更新和依赖兼容性。

技术版本管理不得采用“开发环境安装了什么就使用什么”的方式。应有统一的工具链版本文件、依赖锁定和构建检查。

## 2.2 整体运行架构

```
                         Web UI                           |                  HTTP API / SSE / WS                           |                   Go Core Service                           |         +-----------------+------------------+         |                 |                  |    API/Application   AI Orchestrator    Project Service         |                 |                  |         |           Agent Runtime            |         |                 |                  |         |       +---------+---------+        |         |       |         |         |        |         |    Planner   Specialist  Analyst   |         |       |         |         |        |         |       +---------+---------+        |         |                 |                  |         |          Capability Registry      |         |                 |                  |         |              Skill Runtime        |         |                 |                  |         |            Policy Engine           |         |                 |                  |         |             Tool Gateway           |         |                 |                  |         |           Scheduler / Worker      |         |                 |                  |         |           Docker Manager           |         |                 |                  |         |          Kali Task Container       |         |                 |                  |         |        Tools / Python Executor     |         |                                    |         +---------------+--------------------+                         |                PostgreSQL + Project Files
```

### 关键设计解释

1. Web UI 不直接连接模型服务，也不直接管理 Docker。

2. AI Orchestrator 不直接执行系统命令。

3. Agent 不直接访问 Docker API。

4. Skill Runtime 不直接执行任意脚本。

5. Tool Gateway 是所有工具调用的统一入口。

6. Policy Engine 是所有执行动作的安全决策入口。

7. Scheduler 负责确定性并发、预算、租约、超时和取消。

8. PostgreSQL 是权威任务状态来源。

9. 宿主机文件系统保存项目实际输出物。

10. Python 执行器不能拥有高于 Go 核心服务的权限。

## 2.3 开源 Go Agent 框架参考

鬼車采用自研 Go Orchestrator。以下开源项目用于研究其工程实现方式，不作为鬼車的唯一运行基础，也不能成为鬼車安全策略和业务状态的最终控制者。

### Eino

项目：CloudWeGo Eino

主要研究方向：

- ChatModel、Tool、Retriever 等组件抽象；

- Graph 和 Workflow 编排；

- Agent 生命周期；

- 流式事件；

- 中断和恢复；

- 多 Agent 协作；

- Middleware 和 Callback；

- Skill 相关机制。

Eino 提供组件、Graph/Workflow 编排和 Agent 相关能力，可以作为鬼車设计 Go Agent Runtime 和事件流的重点参考。

推荐借鉴：

- 组件接口与组合思想；

- Agent 生命周期设计；

- Graph 工作流的节点和边设计；

- 事件流与回调机制；

- 中断、恢复和检查点概念。

不建议直接交给 Eino 的职责：

- 项目授权管理；

- 策略最终判断；

- 工具执行权限；

- 任务预算最终控制；

- 漏洞状态最终管理；

- 项目持久化权威数据。

### Google ADK Go

项目：Google ADK for Go

主要研究方向：

- Code-first Agent；

- 工作流 Agent；

- 并行执行和循环编排；

- Human-in-the-loop；

- Agent 工具调用；

- 上下文管理和执行恢复。

推荐借鉴：

- Agent 的声明式组织；

- 工具调用与外部确认机制；

- 工作流的组合方式；

- Agent 与执行事件的隔离。

需要注意模型适配和运行环境要求，不应将框架的默认行为直接当作鬼車业务规则。

### tRPC-Agent-Go

项目：tRPC-Agent-Go

主要研究方向：

- Go 原生 Agent Runtime；

- GraphAgent；

- 多 Agent 协作；

- 工具体系；

- Session 和 Memory；

- Knowledge Retrieval；

- Agent Skills；

- 可观测性。

推荐借鉴：

- Go 服务化 Agent 运行方式；

- Session 和长期状态管理；

- Agent Skills 工程化机制；

- Agent 事件和工具调用记录；

- 多 Agent 运行模式。

### Google Genkit Go

项目：Firebase Genkit Go

主要研究方向：

- Go Flow；

- 输入输出 Schema；

- 模型调用；

- Tool Calling；

- 中断；

- 持久化对话；

- 多 Agent；

- 测试和评估；

- 可观测性。

推荐借鉴：

- Flow 输入输出类型；

- 测试替身模型；

- 模型调用封装；

- 生命周期和取消；

- 调试和可观测性设计。

### 框架参考结论

| 项目          | 借鉴重点                         | 鬼車中的定位 |
| ------------- | -------------------------------- | ------------ |
| Eino          | Agent、Graph、Workflow、事件流   | 重点研究     |
| Google ADK Go | Agent 运行模式、工作流、人机协作 | 参考实现     |
| tRPC-Agent-Go | Go 原生多 Agent、Skill、持久化   | 重点研究     |
| Genkit Go     | Flow、Schema、模型调用、测试     | 参考实现     |

**最终原则：框架可以替换，鬼車核心业务能力不能依赖某个框架才能成立。**

建议在 `internal/agent/` 下定义鬼車自己的接口，再由 Adapter 适配第三方组件。不要让第三方框架类型大量渗透到核心领域模型中。

---

# 第三章 Go 后端代码仓库结构

## 3.1 推荐目录结构

第一版建议采用单 Go Module、模块化目录的方式。避免过早拆分多个 Go Module，减少依赖和版本管理复杂度。

```
guiche/│├── cmd/│   ├── guiche-server/│   │   └── main.go│   ├── guiche-worker/│   │   └── main.go│   └── guiche-maintenance/│       └── main.go│├── internal/│   ├── app/│   │   ├── bootstrap/│   │   ├── lifecycle/│   │   └── config/│   ││   ├── domain/│   │   ├── project/│   │   ├── engagement/│   │   ├── task/│   │   ├── agent/│   │   ├── asset/│   │   ├── authorization/│   │   ├── coverage/│   │   ├── finding/│   │   ├── evidence/│   │   ├── skill/│   │   ├── tool/│   │   └── event/│   ││   ├── application/│   │   ├── project/│   │   ├── engagement/│   │   ├── task/│   │   ├── command/│   │   ├── approval/│   │   ├── report/│   │   └── query/│   ││   ├── orchestrator/│   │   ├── supervisor/│   │   ├── planner/│   │   ├── dispatcher/│   │   ├── coordinator/│   │   ├── eventbus/│   │   └── context/│   ││   ├── agent/│   │   ├── runtime/│   │   ├── registry/│   │   ├── lifecycle/│   │   ├── specialist/│   │   ├── collaboration/│   │   └── memory/│   ││   ├── model/│   │   ├── gateway/│   │   ├── router/│   │   ├── capability/│   │   ├── adapters/│   │   │   ├── openai/│   │   │   ├── anthropic/│   │   │   ├── gemini/│   │   │   └── ollama/│   │   └── resilience/│   ││   ├── skill/│   │   ├── loader/│   │   ├── parser/│   │   ├── registry/│   │   ├── resolver/│   │   ├── runtime/│   │   ├── validator/│   │   └── version/│   ││   ├── capability/│   │   ├── registry/│   │   ├── resolver/│   │   ├── schema/│   │   └── executor/│   ││   ├── policy/│   │   ├── engine/│   │   ├── rules/│   │   ├── scope/│   │   ├── budget/│   │   ├── approval/│   │   └── audit/│   ││   ├── toolgateway/│   │   ├── gateway/│   │   ├── validator/│   │   ├── executor/│   │   ├── result/│   │   └── audit/│   ││   ├── scheduler/│   │   ├── queue/│   │   ├── dispatcher/│   │   ├── lease/│   │   ├── concurrency/│   │   ├── watchdog/│   │   └── budget/│   ││   ├── docker/│   │   ├── manager/│   │   ├── pool/│   │   ├── image/│   │   ├── resource/│   │   └── cleanup/│   ││   ├── asset/│   │   ├── discovery/│   │   ├── inventory/│   │   ├── classifier/│   │   └── repository/│   ││   ├── knowledge/│   │   ├── source/│   │   ├── ingestion/│   │   ├── retrieval/│   │   ├── trust/│   │   └── mapping/│   ││   ├── evidence/│   │   ├── collector/│   │   ├── storage/│   │   ├── integrity/│   │   └── redaction/│   ││   ├── finding/│   │   ├── candidate/│   │   ├── judge/│   │   ├── reviewer/│   │   └── repository/│   ││   ├── coverage/│   │   ├── matrix/│   │   ├── planner/│   │   └── repository/│   ││   ├── report/│   │   ├── generator/│   │   ├── renderer/│   │   └── template/│   ││   ├── projectfiles/│   │   ├── manager/│   │   ├── path/│   │   ├── artifact/│   │   └── deletion/│   ││   ├── transport/│   │   ├── http/│   │   ├── sse/│   │   └── websocket/│   ││   └── infrastructure/│       ├── postgres/│       ├── filesystem/│       ├── telemetry/│       ├── dockerclient/│       └── clock/│├── migrations/├── configs/├── skills/├── knowledge/├── python/│   └── executor/├── web/├── deploy/├── scripts/├── tests/├── docs/├── go.mod├── go.sum├── Makefile└── README.md
```

## 3.2 目录设计规则

### Domain

保存业务核心实体、值对象、状态定义和领域规则。

不得依赖 HTTP、Docker、PostgreSQL 驱动或具体模型 SDK。

### Application

负责编排业务用例。例如：

- 创建项目；

- 创建测试活动；

- 接收用户指令；

- 启动任务；

- 提交审批；

- 删除项目；

- 生成报告。

Application 通过接口调用下层依赖，不直接编写 SQL 或 Docker 命令。

### Orchestrator

负责 AI 决策与任务组织：

- 接收用户指令；

- 获取项目状态；

- 组织上下文；

- 请求模型规划；

- 校验结构化计划；

- 分派专业 Agent；

- 处理执行结果；

- 决定下一步；

- 发出活动事件。

Orchestrator 不得直接执行工具。

### Policy

独立于模型和 Agent 的确定性安全策略模块。

不能把策略引擎写在 Prompt 中，也不能只依赖 Agent 的自我约束。

### Tool Gateway

负责所有实际工具调用。必须在真正执行前进行策略检查、输入校验、授权验证、资源预算检查和审计记录。

### Infrastructure

存放数据库、文件系统、Docker、日志、时钟等基础设施适配实现。

不得让基础设施细节向领域模型扩散。

## 3.3 文件和函数大小

遵守既有项目代码规范：

- 普通业务文件建议控制在 200～300 行；

- 超过 300 行必须评估职责是否过多；

- 超过 500 行应拆分或提供充分理由；

- 函数原则上控制在 50 行以内；

- 不以 `new`、`old`、`latest`、`final`、`v2` 等临时名称区分文件；

- 不为了追求小文件而机械拆分；

- 一个文件应该围绕一个清晰职责组织。

---

# 第四章 核心业务模型与状态体系

## 4.1 项目层级

鬼車使用以下层级：

```
Workspace  └── Project        └── Engagement              └── Task                    ├── Agent Runs                    ├── Tool Runs                    ├── Evidence                    ├── Findings                    └── Artifacts
```

说明：

- Workspace：系统工作空间。

- Project：长期保存的项目。

- Engagement：一次具体的测试活动。

- Task：具体任务。

- Agent Run：一次 Agent 执行过程。

- Tool Run：一次工具执行。

- Evidence：测试证据。

- Finding：经 LLM 判断的漏洞或安全问题。

- Artifact：报告和其他输出物。

测试活动结束不等于项目结束。用户重新进入项目后，应能继续对话、发出指令、查看历史事件并建立新测试活动。

## 4.2 核心状态结构

建议为项目、测试活动、任务、Agent、工具调用、覆盖项、漏洞和审批分别定义状态机。

任务状态：

```
CREATED  |  vQUEUED  |  vPLANNING  |  vREADY  |  vRUNNING  |  +----> WAITING_APPROVAL  |  +----> PAUSED  |  +----> COMPLETED  |  +----> FAILED  |  +----> CANCELLED
```

注意：

- `WAITING_APPROVAL` 不等于失败；

- `PAUSED` 不等于完成；

- `COMPLETED` 只代表该任务按定义完成；

- 测试活动是否完成，需要结合覆盖矩阵审查；

- 项目始终可以继续创建任务。

覆盖项状态：

```
NOT_ASSESSEDPLANNEDIN_PROGRESSTESTED_NO_ISSUECANDIDATE_FOUNDCONFIRMEDNOT_APPLICABLEBLOCKEDNOT_TESTEDEXCLUDED
```

禁止把“未测试”显示为“未发现问题”。

漏洞状态：

```
CANDIDATEUNDER_REVIEWCONFIRMEDREJECTEDDUPLICATEACCEPTED_RISK
```

漏洞是否确认必须基于证据和 LLM 判断，而不是由扫描器结果直接决定。

## 4.3 统一任务上下文

所有 Agent 和工具请求都应引用同一任务上下文标识。

```
package taskctximport "time"type RunContext struct {    WorkspaceID   string    ProjectID     string    EngagementID  string    TaskID        string    AgentRunID    string    AuthorizationID string    PolicyVersion   string    SkillVersionSet []string    StartedAt time.Time    Deadline  time.Time    Budget BudgetSnapshot}type BudgetSnapshot struct {    MaxDurationSeconds int    MaxIterations      int    MaxToolCalls       int    MaxModelCalls      int    MaxRetries         int    MaxConcurrency     int    MaxOutputBytes     int64}
```

这只是任务上下文示例。真实实现还必须包含请求追踪 ID、操作者、授权范围版本、运行环境版本以及取消信号。

**任何 Agent、工具或 Worker 都不能自行扩大原始任务预算。**

---

# 第五章 AI Orchestrator 技术设计

## 5.1 Orchestrator 的定位

Orchestrator 是鬼車的 AI 总指挥。

它负责理解目标、制定计划、选择 Agent、组织知识、安排执行、分析结果和决定下一步。

但它不是一个可以任意调用系统命令的超级 Agent。

它必须通过以下步骤运作：

```
用户指令   |   v指令解析   |   v获取项目和测试活动上下文   |   v识别授权范围与测试模式   |   v任务规划   |   v结构化计划校验   |   v计划分解   |   v选择 Agent / Skill / Capability   |   v策略检查   |   v调度执行   |   v收集事件、结果与证据   |   vLLM 分析和漏洞判断   |   v覆盖审查   |   v继续测试 / 等待审批 / 输出结果
```

## 5.2 Orchestrator 核心接口

```
package orchestratorimport (    "context")type Command struct {    ProjectID    string    EngagementID string    UserInput    string    CommandMode  string}type ExecutionPlan struct {    Summary string    Steps   []PlanStep}type PlanStep struct {    StepID           string    Objective        string    Domain           string    AgentProfile     string    RequiredSkills   []string    RequiredCapabilities []string    TargetRefs       []string    Priority         int    DependsOn        []string}type PlanValidator interface {    Validate(        ctx context.Context,        plan ExecutionPlan,        taskContext any,    ) error}type Planner interface {    Plan(        ctx context.Context,        command Command,        taskContext any,    ) (ExecutionPlan, error)}type Dispatcher interface {    Dispatch(        ctx context.Context,        plan ExecutionPlan,    ) error}type Orchestrator interface {    HandleCommand(        ctx context.Context,        command Command,    ) error}
```

接口应继续补全任务状态、审批状态、幂等请求键、模型调用追踪和错误类型。

## 5.3 规划输出必须结构化

不要让模型只输出一段自然语言，然后让 Go 代码通过字符串猜测下一步。

模型规划输出应采用结构化 Schema，例如：

```
{  "summary": "对已授权目标进行 Web 应用安全评估",  "steps": [    {      "step_id": "step-001",      "objective": "识别目标应用的基本结构和可访问入口",      "domain": "web",      "agent_profile": "web-analyst",      "required_skills": [        "web-application-assessment"      ],      "required_capabilities": [        "asset.read",        "http.metadata.read"      ],      "target_refs": [        "asset-001"      ],      "priority": 90,      "depends_on": []    }  ]}
```

以上只展示数据结构，不代表任何工具权限已获批准。

结构化计划进入执行前必须进行：

1. Schema 校验；

2. 项目和测试活动归属校验；

3. 目标是否存在校验；

4. 目标授权范围校验；

5. Skill 是否存在且启用；

6. Capability 是否注册；

7. 任务预算校验；

8. 并发和依赖关系校验；

9. Policy Engine 检查。

模型生成的计划不得直接作为执行指令。

## 5.4 Orchestrator 主要组件

| 组件                | 职责                                 |
| ------------------- | ------------------------------------ |
| Supervisor          | 接收总体目标，组织整个任务           |
| Command Parser      | 理解用户即时指导、排队指令和独立提问 |
| Context Builder     | 组装项目、资产、历史事件、知识和记忆 |
| Planner             | 制定任务计划                         |
| Plan Validator      | 校验计划合法性                       |
| Agent Dispatcher    | 分派专业 Agent                       |
| Result Analyzer     | 分析 Agent 和工具结果                |
| Coverage Reviewer   | 判断测试覆盖是否存在遗漏             |
| Decision Controller | 决定继续、暂停、审批或结束           |
| Event Publisher     | 统一生成活动事件                     |

## 5.5 Agent 动态创建方式

采用固定基础 Agent + 动态专业 Agent。

固定基础 Agent：

- Supervisor；

- Planner；

- Asset Analyst；

- Evidence Analyst；

- Vulnerability Judge；

- Coverage Reviewer；

- Report Generator。

动态专业 Agent：

由模型根据任务需求，从 Agent Profile、Skill 和 Capability Registry 中选择组合生成。

动态 Agent 可以拥有：

- Agent ID；

- Profile；

- 任务范围；

- 输入输出 Schema；

- 允许加载的 Skill；

- 可请求使用的 Capability；

- 任务预算；

- 生命周期；

- 运行记录。

动态创建 Agent 不意味着动态创建系统权限。

所有专业 Agent 的执行请求仍然必须经过 Policy Engine 和 Tool Gateway。

---

# 第六章 Model Gateway 多模型适配

## 6.1 设计目标

第一版支持四类模型协议：

1. OpenAI 兼容协议；

2. Anthropic 原生协议；

3. Google Gemini 原生协议；

4. Ollama 本地模型接口。

用户可以设置默认模型偏好，系统也能根据能力要求进行路由和故障降级。

## 6.2 推荐内部抽象

```
package modelimport "context"type ModelCapability struct {    Text             bool    Vision           bool    ToolCalling      bool    StructuredOutput bool    Streaming        bool    ContextWindow    int}type GenerateRequest struct {    ModelID       string    SystemPrompt  string    Messages      []Message    JSONSchema    any    MaxOutputTokens int}type Message struct {    Role    string    Content string}type GenerateResponse struct {    Content string    Usage   TokenUsage    StopReason string}type TokenUsage struct {    InputTokens  int    OutputTokens int}type ModelAdapter interface {    Capabilities() ModelCapability    Generate(        ctx context.Context,        request GenerateRequest,    ) (GenerateResponse, error)}
```

流式输出应由独立的 Stream 接口或事件通道实现，避免为了兼容所有模型而把普通响应和流式响应混为一谈。

## 6.3 模型路由

路由不能只根据模型名称判断。

应考虑：

- 用户模型偏好；

- 任务类型；

- 结构化输出能力；

- 工具调用能力；

- 视觉能力；

- 上下文窗口；

- 本地或外部模型；

- 模型健康状态；

- 当前可用性；

- 任务预算；

- 数据敏感等级。

例如：

| 任务             | 优先考虑能力           |
| ---------------- | ---------------------- |
| 简单资产信息整理 | 快速、低成本文本模型   |
| 复杂任务规划     | 推理和结构化输出能力   |
| 图片和截图分析   | 视觉模型               |
| 漏洞证据判断     | 高可靠推理模型         |
| 本地敏感数据分析 | 本地模型               |
| 报告生成         | 长上下文和中文表达能力 |

## 6.4 模型降级

当模型不可用时：

1. 记录故障；

2. 判断任务是否允许切换模型；

3. 检查备用模型能力是否满足当前任务；

4. 保持上下文和输出 Schema；

5. 生成模型切换事件；

6. 继续或等待人工处理。

不能因为备用模型可以返回文本，就认为它一定可以承担原模型的视觉判断、工具调用或结构化输出任务。

---

# 第七章 Agent Runtime 与 Capability Registry

## 7.1 Agent Runtime

Agent Runtime 负责一次 Agent 的完整生命周期：

```
创建  |初始化上下文  |加载 Profile  |解析所需 Skill  |解析 Capability  |生成任务提示  |接收模型决策  |请求能力执行  |接收结果  |更新 Agent 状态  |提交最终输出  |结束或恢复
```

每一次 Agent Run 必须能够追溯：

- 使用的模型；

- 使用的模型版本或部署标识；

- 使用的 Prompt 版本；

- 使用的 Skill 版本；

- 使用的 Capability；

- 输入上下文摘要；

- 执行事件；

- 工具请求；

- 执行结果；

- Token 使用量；

- 任务预算消耗；

- 最终输出。

## 7.2 Agent Profile 示例

```
id: web-analystname: Web 应用安全分析 Agentdomain: webdescription: >  负责分析已授权 Web 应用资产、整理测试范围、  选择适用测试方法并提交分析结果。allowed_skills:  - web-application-assessment  - web-auth-reviewrequested_capabilities:  - asset.read  - coverage.read  - evidence.read  - http.metadata.readinput_schema:  task_id: string  target_refs: arrayoutput_schema:  summary: string  observations: array  coverage_updates: array  evidence_refs: arrayexecution:  max_iterations: 12  max_model_calls: 30
```

该配置定义 Agent 能够请求的能力，而不是最终允许的权限。

## 7.3 Capability Registry

Capability 是系统正式注册的可调用能力。

它比 Skill 更接近程序执行接口。

例如：

- `asset.read`

- `asset.classify`

- `coverage.read`

- `coverage.update`

- `knowledge.retrieve`

- `evidence.store`

- `http.metadata.read`

- `report.generate`

每个 Capability 应包含：

```
type CapabilitySpec struct {    ID          string    Name        string    Description string    Version     string    InputSchema  []byte    OutputSchema []byte    RiskClass   string    EffectClass string    RequiresAuthorization bool    RequiresPolicyCheck   bool}
```

Capability 的最终执行必须经过 Tool Gateway。

不允许 Agent 直接根据 Capability 名称拼接 Shell 命令。

---

# 第八章 Agent Skills 技能体系

## 8.1 技能体系设计原则

鬼車使用 Agent Skills 开放格式作为技能基础，同时加入鬼車自己的扩展元数据。

开放格式的基本结构是一个技能目录，至少包含 `SKILL.md`。可选包含 `scripts/`、`references/`、`assets/` 等子目录。

技能需要遵循渐进式加载：

1. 初始只读取技能名称和描述；

2. 判断任务是否需要该技能；

3. 激活后加载 `SKILL.md`；

4. 需要更多信息时加载 references；

5. 只有经过系统授权的执行能力才能实际调用工具。

不要在 Agent 启动时一次性把所有技能正文塞入上下文。

## 8.2 技能目录结构

```
skills/│├── common/│   ├── evidence-management/│   │   ├── SKILL.md│   │   └── references/│   │       └── evidence-format.md│   ││   └── coverage-review/│       └── SKILL.md│├── web/│   ├── web-application-assessment/│   │   ├── SKILL.md│   │   ├── references/│   │   │   ├── testing-dimensions.md│   │   │   ├── authentication-review.md│   │   │   └── evidence-guidelines.md│   │   └── assets/│   ││   └── web-auth-review/│       └── SKILL.md│├── api/├── cloud/├── mobile/├── miniapp/└── llm/
```

技能来源分为：

- 系统内置技能；

- 用户本地导入技能；

- 全局技能；

- 项目专属技能。

第一版不强制实现远程 Git 技能源。

## 8.3 SKILL.md 基本格式

示例：

```
---name: web-application-assessmentdescription: >  适用于已授权 Web 应用安全评估。  提供测试范围梳理、测试维度选择、  覆盖管理、证据要求和结果整理指导。license: Proprietarymetadata:  author: Guiche  version: "1.0.0"  guiche.domain: "web"  guiche.skill_type: "assessment"  guiche.risk_level: "low"  guiche.input_schema: "schemas/input.json"  guiche.output_schema: "schemas/output.json"  guiche.required_capabilities: "asset.read,coverage.read,evidence.store"  guiche.policy_profile: "standard-assessment"---# Web 应用安全评估技能## 1. 适用条件仅用于已经纳入当前测试活动授权范围的 Web 应用。## 2. 工作目标帮助 Agent 建立完整测试维度，跟踪已测试、未测试、发现候选问题和待进一步分析的项目。## 3. 工作原则- 先确认项目、测试活动和授权范围。- 根据资产和业务特征制定测试计划。- 不将工具输出直接判断为漏洞。- 重要结论必须关联证据。- 不因发现单个漏洞停止其他适用测试维度。- 区分未测试、已测试未发现、已确认和不适用。- 不执行破坏性测试。- 不执行资源耗尽测试。- 遇到需要审批的操作时停止并提交审批请求。## 4. 输出要求- 测试范围摘要；- 测试维度；- 任务建议；- 覆盖状态；- 观察记录；- 证据引用；- 未完成事项；- 需要人工处理的问题。## 5. 参考资料需要详细测试知识时，按需读取 references 目录中的资料。
```

说明：

开放格式要求 `name` 和 `description` 等基础字段符合规范。`metadata` 用于附加扩展信息。鬼車扩展字段建议统一使用 `guiche.` 命名空间，避免和开放格式字段冲突。

## 8.4 鬼車技能扩展元数据

建议定义以下扩展字段：

| 字段                           | 用途                         |
| ------------------------------ | ---------------------------- |
| `guiche.domain`                | 所属领域                     |
| `guiche.skill_type`            | 分析、规划、审查、报告等类型 |
| `guiche.risk_level`            | 技能适用风险等级             |
| `guiche.input_schema`          | 输入 Schema 文件             |
| `guiche.output_schema`         | 输出 Schema 文件             |
| `guiche.required_capabilities` | 所需 Capability 标识         |
| `guiche.policy_profile`        | 策略配置标识                 |
| `guiche.compatibility`         | 兼容的鬼車版本               |
| `guiche.tested`                | 是否经过技能验证             |
| `guiche.trust_level`           | 技能可信等级                 |

**特别注意：** 这些扩展字段只帮助系统管理技能，不代表技能可以自行授予权限。

技能中的 `allowed-tools` 也不能代替鬼車 Policy Engine。开放格式中的该字段属于实验性字段，兼容实现可能存在差异。

## 8.5 Skill Runtime 设计

Skill Runtime 主要负责：

1. 发现技能目录；

2. 读取并解析 Frontmatter；

3. 校验技能名称；

4. 检查基础字段；

5. 计算文件摘要；

6. 执行导入安全检查；

7. 保存技能来源和版本；

8. 建立技能索引；

9. 根据任务检索技能；

10. 激活时读取技能正文；

11. 根据需要加载 references；

12. 记录 Agent 本次使用的技能版本。

## 8.6 Skill Resolver

技能检索必须结合：

- 当前测试领域；

- 任务目标；

- Agent Profile；

- 技能描述；

- 适用前置条件；

- 已注册 Capability；

- 用户启用状态；

- 技能可信等级；

- 当前项目技能覆盖关系。

检索到技能不代表自动加载，加载技能不代表自动执行脚本。

## 8.7 技能安全边界

技能可能来自用户导入，因此不能默认可信。

导入过程需要检查：

- 非法目录结构；

- 路径穿越；

- 符号链接逃逸；

- 超大文件；

- 可疑可执行文件；

- 文件扩展名与实际类型不匹配；

- 依赖声明；

- 嵌入的敏感信息；

- Prompt 注入内容；

- 诱导绕过系统策略的指令。

技能文本被加载后，只作为不可信参考内容之一。系统固定规则必须在更高优先级的控制层执行。

### 脚本处理规则

第一版建议：

- 允许技能携带脚本和资源；

- 可以解析、展示、校验脚本；

- 默认不自动执行技能脚本；

- 需要运行时必须转换为已注册 Capability 请求；

- 执行前进行 Policy Engine 检查；

- 使用任务级隔离执行环境；

- 记录脚本版本、Hash 和执行结果。

不能因为技能目录下存在 `scripts/` 就直接获得任意 Shell 执行权。

## 8.8 技能版本与覆盖规则

技能优先级建议：

```
系统安全底线    >系统内置强制规则    >项目策略配置    >用户明确选择    >项目专属技能    >全局用户技能    >系统普通技能
```

该优先级仅用于技能指导内容冲突处理。它不能改变 Policy Engine 的强制规则。

技能升级不能覆盖正在执行任务引用的技能版本。

每个 Agent Run 必须记录实际加载的技能版本和 Hash，确保历史过程可追溯。

## 8.9 技能验收

每个正式技能至少需要：

- 格式验证；

- Frontmatter 验证；

- 技能名称和目录名一致性验证；

- 输入 Schema 验证；

- 输出 Schema 验证；

- 触发条件测试；

- 不相关任务不触发测试；

- 策略冲突测试；

- 恶意指令抗干扰测试；

- 版本升级兼容测试；

- 示例任务运行测试。

技能文件存在，不代表技能能力已经可用。

---

# 第九章 六大测试领域知识体系

## 9.1 知识体系总体设计

鬼車知识库不是一个简单的漏洞文章集合。

知识库应包含：

- 安全标准；

- 测试方法；

- 漏洞分类；

- 测试条件；

- 资产特征；

- 身份和权限模型；

- 工具使用说明；

- 证据要求；

- 常见误判；

- 修复建议；

- 可信参考来源；

- 标准版本映射。

知识是 AI 决策的辅助材料，不能代替现场实际证据。

任何知识材料都不能直接证明目标存在漏洞。

## 9.2 通用知识框架

所有领域共用以下结构：

```
领域 Domain  |  ├── 资产类型  |  ├── 业务模型  |  ├── 威胁模型  |  ├── 身份与权限模型  |  ├── 测试维度  |  ├── 风险类型  |  ├── 测试方法  |  ├── 证据要求  |  ├── 常见误判  |  ├── 标准映射  |  ├── 工具能力映射  |  └── 修复指导
```

不同领域可以拥有自己的测试维度，但统一使用覆盖状态、证据引用、风险判断和报告结构。

## 9.3 六大领域知识矩阵

### A. Web 应用安全

**知识模块：**

1. Web 应用架构；

2. 页面与功能入口；

3. 身份认证；

4. 会话管理；

5. 访问控制；

6. 输入处理；

7. 输出处理；

8. 文件处理；

9. 业务逻辑；

10. API 与 Web 交互；

11. 安全配置；

12. 信息泄露；

13. 第三方组件；

14. 部署与运行环境。

**测试维度：**

| 维度     | 主要检查方向                         |
| -------- | ------------------------------------ |
| 身份认证 | 登录流程、身份校验、会话生命周期     |
| 访问控制 | 用户、角色、资源和功能权限边界       |
| 输入处理 | 输入校验、解析边界、异常处理         |
| 输出处理 | 输出编码、敏感信息暴露               |
| 文件功能 | 上传、下载、访问权限和文件存储边界   |
| 业务逻辑 | 业务状态、流程约束和权限关系         |
| 安全配置 | 浏览器安全策略、Cookie、TLS 和安全头 |
| 信息泄露 | 错误信息、调试内容、敏感字段         |
| 组件安全 | 依赖版本、已知风险和配置问题         |

**标准映射：**

- OWASP Web Security Testing Guide；

- OWASP Application Security Verification Standard；

- OWASP Top 10；

- CWE；

- CVE。

**证据要求：**

- 目标资产和入口；

- 测试身份；

- 请求或响应记录；

- 关键业务状态；

- 权限关系；

- 复现所需的最小上下文；

- 证据时间和完整性信息。

### B. API 安全

**知识模块：**

1. API 架构；

2. API 规范和描述文件；

3. API 资产发现；

4. 身份认证；

5. 对象级授权；

6. 功能级授权；

7. 属性级授权；

8. 参数校验；

9. 数据暴露；

10. 业务流程；

11. 错误处理；

12. 版本管理；

13. 第三方 API；

14. API 安全配置。

**测试维度：**

| 维度       | 主要检查方向                   |
| ---------- | ------------------------------ |
| 身份认证   | Token、会话和凭据处理          |
| 对象级授权 | 用户是否可访问不属于自己的对象 |
| 功能级授权 | 接口功能和角色权限是否匹配     |
| 属性级授权 | 可读写字段是否超出身份权限     |
| 参数校验   | 类型、格式、边界和业务约束     |
| 数据暴露   | 返回字段是否超过业务需要       |
| API 版本   | 过期接口和遗留接口管理         |
| 业务逻辑   | 跨接口状态和业务约束           |
| 错误处理   | 异常响应和内部信息暴露         |

**标准映射：**

- OWASP API Security Top 10；

- OWASP ASVS；

- CWE；

- OpenAPI 规范。

**证据要求：**

- 接口定义；

- 请求身份；

- 请求和响应；

- 对象归属；

- 权限预期；

- 实际权限表现；

- 相关业务规则。

### C. 云安全

**知识模块：**

1. 云资产识别；

2. 云账号与组织结构；

3. IAM 身份；

4. 角色和权限；

5. 网络与边界；

6. 计算资源；

7. 存储资源；

8. 数据库服务；

9. 密钥和凭据；

10. 日志与审计；

11. 安全配置；

12. 云原生工作负载；

13. 容器和镜像；

14. 云服务间信任关系。

**测试维度：**

| 维度     | 主要检查方向             |
| -------- | ------------------------ |
| IAM      | 权限分配和最小权限       |
| 账号管理 | 账号关系、组织隔离       |
| 存储     | 公开访问和数据访问控制   |
| 网络     | 安全组、网络边界和暴露面 |
| 密钥     | 凭据存储、轮换和权限     |
| 日志     | 审计覆盖和记录完整性     |
| 计算     | 实例安全配置             |
| 容器     | 镜像来源、运行配置和隔离 |
| 服务关系 | 服务间身份和权限传递     |

**标准映射：**

- CIS Benchmarks；

- NIST Cybersecurity Framework；

- NIST SP 800 系列；

- 云服务商官方安全基线；

- MITRE ATT&CK 云相关技术。

**实施要求：**

第一版优先支持用户提供授权凭据后的只读配置评估。不得默认获得云账号写权限，也不得把只读评估扩展为资源创建、修改或删除。

**证据要求：**

- 云服务商；

- 账号或项目标识；

- 区域；

- 资源标识；

- 权限上下文；

- 配置快照；

- 对应安全基线；

- 采集时间。

### D. 移动 APP 安全

**知识模块：**

1. APK/IPA 基础信息；

2. 应用结构；

3. 应用权限；

4. 身份认证；

5. 本地数据存储；

6. 网络通信；

7. 加密与密钥；

8. 组件暴露；

9. 深度链接；

10. WebView；

11. 第三方 SDK；

12. 后端接口；

13. 运行时行为；

14. 应用完整性。

**测试维度：**

| 维度     | 主要检查方向                           |
| -------- | -------------------------------------- |
| 存储     | 敏感数据本地保存方式                   |
| 网络     | TLS、安全通信和证书处理                |
| 权限     | 系统权限和业务权限                     |
| 组件     | Activity、Service、Provider 等组件暴露 |
| 深度链接 | 链接参数和业务入口处理                 |
| WebView  | 本地与远端内容交互边界                 |
| SDK      | 第三方依赖和数据处理                   |
| 后端授权 | APP 身份与服务端权限是否一致           |
| 密钥     | 密钥和凭据管理                         |
| 运行时   | 可观察的安全敏感行为                   |

**标准映射：**

- OWASP MASVS；

- OWASP MASTG；

- CWE；

- 移动平台官方安全指南。

**证据要求：**

- 应用版本；

- 安装包摘要；

- 设备和系统版本；

- 测试账号；

- 权限状态；

- 静态分析结果；

- 动态观察结果；

- 后端交互证据。

### E. 小程序安全

**知识模块：**

1. 小程序包结构；

2. 页面和路由；

3. 平台配置；

4. 平台 API；

5. 身份认证；

6. 业务身份绑定；

7. 网络请求；

8. 数据存储；

9. 文件访问；

10. 第三方服务；

11. 支付和交易业务；

12. 组件与桥接；

13. 后端 API；

14. 平台权限。

**测试维度：**

| 维度     | 主要检查方向               |
| -------- | -------------------------- |
| 包和配置 | 包内信息、运行配置         |
| 网络     | 请求域名与通信边界         |
| 身份     | 登录态和用户身份映射       |
| 权限     | 平台 API 和业务权限        |
| 数据     | 本地数据与敏感信息保护     |
| 页面     | 页面路由和访问边界         |
| 业务     | 交易、订单、积分等业务约束 |
| 桥接     | 平台能力与业务数据交互     |
| 后端     | API 授权和身份可信性       |
| 第三方   | 外部服务调用和数据共享     |

**标准映射：**

- OWASP MASVS 中适用的移动应用安全要求；

- OWASP Web 与 API 安全要求；

- 平台官方开发和安全规范。

**证据要求：**

- 平台类型；

- 小程序版本；

- 用户身份；

- 包摘要；

- 配置；

- 页面和功能入口；

- 平台 API 调用上下文；

- 后端接口交互记录。

### F. LLM 应用安全

**知识模块：**

1. LLM 应用架构；

2. 模型接入；

3. Prompt 结构；

4. 用户输入处理；

5. 系统指令保护；

6. 上下文管理；

7. RAG 知识检索；

8. 向量知识库；

9. Agent 工具调用；

10. 插件和外部能力；

11. 多 Agent 协作；

12. 输出处理；

13. 敏感信息保护；

14. 用户权限；

15. 审计和监控。

**测试维度：**

| 维度             | 主要检查方向                     |
| ---------------- | -------------------------------- |
| Prompt Injection | 指令边界和不可信输入处理         |
| 敏感信息         | 个人信息、密钥和内部数据暴露     |
| RAG              | 知识来源可信度、检索权限隔离     |
| 工具调用         | Agent 是否能超出业务授权调用能力 |
| 权限继承         | 用户身份和 Agent 执行权限映射    |
| 输出安全         | 模型结果是否经过适当校验         |
| 多 Agent         | 子 Agent 权限与上下文是否越界    |
| 系统提示         | 系统配置和内部指令保护           |
| 审计             | 模型调用和工具活动是否可追溯     |
| 业务约束         | 模型决策是否受到实际业务权限控制 |

**标准映射：**

- OWASP Top 10 for LLM Applications；

- MITRE ATLAS；

- NIST AI Risk Management Framework；

- CWE 中适用的安全类别。

**特别要求：**

LLM 安全评估不能仅通过问答测试判断系统安全性。必须关注模型与外部工具、知识库、身份权限和实际业务系统之间的连接。

例如，模型输出了某项敏感信息，不仅需要分析提示内容，也需要确认数据来自何处、检索权限是否正确、Agent 是否具有不应拥有的访问能力。

第一版不开发资源耗尽、DoS 或 DDoS 测试能力。

## 9.4 知识可信度管理

知识源必须保存：

- 来源名称；

- 来源类型；

- 官方地址或本地来源；

- 内容版本；

- 采集时间；

- 最近验证时间；

- 内容 Hash；

- 适用领域；

- 适用产品或技术版本；

- 可信等级；

- 过期状态；

- 来源说明。

建议可信等级：

| 等级 | 来源类型                             | 使用方式       |
| ---- | ------------------------------------ | -------------- |
| T1   | 官方标准、官方技术文档、官方安全公告 | 优先参考       |
| T2   | 权威研究机构和高质量安全研究         | 参考和交叉验证 |
| T3   | 经过审核的社区技术资料               | 辅助参考       |
| T4   | 未验证的文章、论坛或用户材料         | 谨慎参考       |

可信等级不是漏洞真实性评分。

知识库只能帮助 Agent 识别测试方向、理解安全机制和避免遗漏；不能把一篇文章中的结论直接套用到当前目标。

## 9.5 知识数据结构

建议知识条目采用统一字段：

```
{  "knowledge_id": "knowledge-example-001",  "domain": "web",  "category": "authentication",  "title": "身份认证设计检查参考",  "summary": "身份认证设计相关的安全检查知识",  "content_ref": "knowledge/web/authentication.md",  "source_id": "source-example-001",  "trust_level": "T1",  "version": "1.0",  "content_hash": "sha256-value",  "applicability": {    "technology": ["web"],    "scope": ["authentication"]  },  "status": "ACTIVE"}
```

该 JSON 为结构示例，实际数据必须校验来源、字段、文件路径和版本。

## 9.6 知识体系和 Skill 的关系

二者职责不同：

| 内容         | Skill      | Knowledge      |
| ------------ | ---------- | -------------- |
| 工作方法     | 主要负责   | 提供参考       |
| 测试流程     | 负责指导   | 补充细节       |
| 安全标准     | 可引用     | 负责存储和管理 |
| 领域知识     | 可引用     | 主要负责       |
| 输入输出格式 | 定义约定   | 可提供参考     |
| 工具执行权限 | 无权授予   | 无权授予       |
| 漏洞最终结论 | 不直接决定 | 不直接决定     |

推荐关系：

```
任务 | vAgent Profile | vSkill Resolver | v加载适用 Skill | vKnowledge Retrieval | vAgent 规划和分析 | vCapability 请求 | vPolicy Engine | vTool Gateway
```

---

# 第十章 Policy Engine 安全策略核心设计

## 10.1 Policy Engine 是系统硬边界

Policy Engine 必须由 Go 代码实现。

禁止仅使用以下方式代替：

- System Prompt；

- Skill 中的安全说明；

- 模型自我判断；

- Agent Profile 限制；

- UI 隐藏按钮；

- 工具默认参数。

任何执行请求必须先经过策略检查。

## 10.2 四种策略决策

统一使用：

```
type Decision stringconst (    AutoAllowed      Decision = "AUTO_ALLOWED"    ApprovalRequired Decision = "APPROVAL_REQUIRED"    Denied           Decision = "DENIED"    DeniedUnsupported Decision = "DENIED_UNSUPPORTED")
```

| 决策               | 含义                     |
| ------------------ | ------------------------ |
| AUTO_ALLOWED       | 符合授权和预算的自主操作 |
| APPROVAL_REQUIRED  | 必须等待用户明确审批     |
| DENIED             | 明确禁止                 |
| DENIED_UNSUPPORTED | 当前版本不支持           |

默认拒绝优先。

## 10.3 操作影响类型

建议所有操作在注册时定义影响类型：

```
type EffectClass stringconst (    EffectReadOnly       EffectClass = "READ_ONLY"    EffectStateChanging  EffectClass = "STATE_CHANGING"    EffectDestructive    EffectClass = "DESTRUCTIVE"    EffectResourceHeavy  EffectClass = "RESOURCE_HEAVY"    EffectPhysicalControl EffectClass = "PHYSICAL_CONTROL")
```

不能只根据工具名称推断风险。

例如，一个名称看起来只是“检查配置”的工具，如果内部可能修改配置，就不能标记为只读。

## 10.4 核心策略接口

```
package policyimport "context"type Decision stringconst (    AutoAllowed       Decision = "AUTO_ALLOWED"    ApprovalRequired  Decision = "APPROVAL_REQUIRED"    Denied             Decision = "DENIED"    DeniedUnsupported  Decision = "DENIED_UNSUPPORTED")type Request struct {    ProjectID       string    EngagementID    string    TaskID          string    AuthorizationID string    TargetRef       string    CapabilityID    string    EffectClass     string    RiskClass       string    Budget           Budget    ApprovalGrantID  string}type Budget struct {    DurationSeconds int    Iterations      int    ToolCalls       int    ModelCalls      int    Retries         int    Concurrency     int    OutputBytes     int64}type Result struct {    Decision Decision    Reason   string    RuleID   string    RequiresApproval bool}type Engine interface {    Evaluate(        ctx context.Context,        request Request,    ) (Result, error)}
```

## 10.5 策略判断流程

```
执行请求   |   v是否存在有效任务上下文？   |  否 ---> DENIED   |  是   |   v目标是否属于授权范围？   |  否 ---> DENIED   |  是   |   v是否属于第一版不支持领域？   |  是 ---> DENIED_UNSUPPORTED   |   v是否属于明确禁止的操作？   |  是 ---> DENIED   |   v是否超过任务预算？   |  是 ---> DENIED   |   v是否涉及需要审批的操作？   |  是 ---> APPROVAL_REQUIRED   |   vAUTO_ALLOWED
```

这只是基础判断流程。生产实现需要将规则拆分为可测试的 Policy Rule，并对规则版本进行管理。

## 10.6 三类特殊高危边界

### A. 破坏性和不可逆操作

第一版默认禁止：

- 破坏性数据库语句及相关验证操作；

- 对关键文件、配置文件或业务数据的覆盖写；

- 批量修改或重置业务状态；

- 无法验证回滚能力的状态变更；

- 超出证明漏洞所需最小限度的操作。

对于用户逐项明确授权的特殊文件或配置操作，需要：

1. 明确具体对象；

2. 明确操作内容；

3. 明确作用范围；

4. 用户单项授权；

5. 创建该对象的临时回滚副本；

6. 验证回滚副本可用；

7. 审批后执行；

8. 执行后验证；

9. 完整审计。

如果没有可验证的回滚副本，必须拒绝。

这类临时回滚副本不属于系统自动备份，也不能演变为项目级备份。

### B. DoS 和资源耗尽

第一版不开发、不启用：

- DoS/DDoS 测试；

- 洪泛；

- 慢速资源耗尽；

- 激进扫描；

- 高并发压测；

- 暴力破解；

- 撞库；

- 短信轰炸。

所有操作必须受任务预算、执行时间、请求速率、并发数、CPU、内存和输出大小限制。

特别注意：禁止仅依赖 Prompt 要求 Agent“不要无限循环”。必须由 Watchdog 和 Scheduler 实现硬限制。

### C. OT/ICS 和物理控制环境

第一版不支持 OT/ICS 主动测试。

识别 PLC、工业控制系统或可能连接实际物理控制设备的环境后，应标记为特殊/不支持主动测试。

禁止：

- PLC 线圈和寄存器控制写入；

- PLC Start/Stop；

- Historian 写入；

- 可能改变物理执行机构状态的命令。

允许在用户授权范围内保存必要的只读信息。

## 10.7 Policy Engine 的验收标准

至少完成：

- 超范围目标拒绝测试；

- 未授权操作拒绝测试；

- 破坏性操作拒绝测试；

- DoS 类操作拒绝测试；

- OT/ICS 不支持行为测试；

- 未审批操作拦截测试；

- R2 单项授权测试；

- 回滚副本缺失时拒绝测试；

- 任务预算超限测试；

- 并发超限测试；

- 规则版本记录测试；

- Agent 不能绕过策略测试；

- Skill 不能绕过策略测试；

- Plugin 不能绕过策略测试；

- Tool Gateway 不能绕过策略测试。

---

# 第十一章 Tool Gateway 与 Kali Docker 执行体系

## 11.1 Tool Gateway 的唯一入口原则

工具执行链路必须是：

```
Agent  |  vCapability 请求  |  vTool Gateway  |  v参数和目标校验  |  vPolicy Engine  |  v审批状态检查  |  v任务预算检查  |  vScheduler  |  vDocker Manager  |  vKali 执行容器  |  v工具执行  |  v结果采集  |  vEvidence / Tool Result
```

禁止以下调用方式：

```
Agent -> os/execAgent -> Docker SocketSkill -> 任意 ShellPlugin -> 宿主机命令Python Executor -> 宿主机任意文件
```

## 11.2 Tool Registry

工具注册信息至少包含：

```
type ToolSpec struct {    ID          string    Name        string    Version     string    Description string    ImageDigest string    InputSchema  []byte    OutputSchema []byte    EffectClass string    RiskClass   string    MaxDurationSeconds int    MaxOutputBytes     int64    RequiresAuthorization bool    Enabled               bool}
```

不允许 Agent 随意指定工具容器镜像、宿主机挂载、网络模式或特权参数。

这些属性由系统管理。

## 11.3 工具调用请求

```
type ToolRequest struct {    RunID          string    ProjectID      string    EngagementID   string    TaskID         string    ToolID         string    TargetRefs     []string    Input          map[string]any    IdempotencyKey string}
```

所有目标通过 `TargetRefs` 引用系统中的资产对象。

不能只接受模型自由输入的目标地址而忽略授权资产管理。

## 11.4 Docker Manager

Docker Manager 负责：

- 创建任务执行容器；

- 选择经过审核的 Kali 镜像；

- 固定镜像摘要；

- 安装允许的工具；

- 管理工具版本；

- 限制 CPU 和内存；

- 限制容器执行时间；

- 限制磁盘和输出；

- 控制网络；

- 管理临时工作目录；

- 收集日志和结果；

- 取消任务；

- 回收容器；

- 记录执行环境信息。

## 11.5 工具环境版本

每次工具执行都必须记录：

- Kali 基础镜像版本；

- 镜像 Digest；

- 工具名称；

- 工具版本；

- 工具配置；

- 容器资源配置；

- 网络策略版本；

- 执行时间；

- 实际执行参数；

- 退出状态；

- 输出摘要；

- 结果文件 Hash。

不能只记录工具名称。

同一个工具不同版本可能具有不同参数、输出和默认行为。

## 11.6 Python Executor

Python Executor 只提供 Go 核心服务确定性调用的补充执行能力。

推荐接口关系：

```
Go Core   |   vTool Gateway   |   vPython Executor Adapter   |   v独立 Python Executor Container
```

Go Core 是执行决策和权限控制中心。

Python Executor 不保存独立权威任务状态，不得扩大调用权限。

第一版建议通过固定的内部服务接口进行通信，优先采用结构化请求和响应，确保超时、取消、鉴权和调用审计完整。

---

# 第十二章 Scheduler 与任务预算

## 12.1 Scheduler 的职责

AI 可以动态决定任务优先级和任务拆分，但不能控制系统级并发资源。

Scheduler 必须负责：

- 任务入队；

- 任务领取；

- Worker 分配；

- 并发上限；

- 任务租约；

- 心跳；

- 超时；

- 取消；

- 重试；

- 失败恢复；

- 预算扣减；

- 事件持久化。

## 12.2 为什么不能让 Agent 自己控制并发

例如，一个 Agent 可能发现多个目标并提出大量子任务。

如果系统不限制并发，模型的一次规划就可能造成大量工具请求和模型请求。

因此：

- Agent 可以提出任务；

- Orchestrator 可以调整优先级；

- Scheduler 决定实际启动数量；

- Policy Engine 决定操作是否合法；

- Tool Gateway 决定能否执行具体工具请求。

## 12.3 预算结构

```
type TaskBudget struct {    MaxDurationSeconds int    MaxIterations      int    MaxToolCalls       int    MaxModelCalls      int    MaxRetries         int    MaxConcurrency     int    MaxOutputBytes     int64    MaxCPUQuota        int64    MaxMemoryBytes     int64    MaxDiskBytes       int64}
```

生产实现必须在任务运行过程中进行实时扣减，不能仅在任务开始时进行一次校验。

## 12.4 Watchdog

Watchdog 至少处理：

- 超过最长执行时间；

- Agent 迭代数达到上限；

- 工具调用达到上限；

- 模型调用达到上限；

- 任务重试达到上限；

- 循环执行检测；

- 容器无响应；

- 输出过大；

- 并发超限；

- Worker 心跳丢失；

- 用户主动取消。

触发后必须记录原因、终止动作和最终任务状态。

---

# 第十三章 证据、漏洞和覆盖矩阵

## 13.1 三类数据必须分离

不要把原始工具结果、证据和漏洞结论放进同一个表中。

三者职责：

| 数据        | 说明                             | 谁产生                  |
| ----------- | -------------------------------- | ----------------------- |
| Tool Result | 工具原始输出和运行信息           | Tool Gateway            |
| Evidence    | 经过整理、归档和完整性记录的证据 | Evidence Service        |
| Finding     | 对安全问题的最终判断             | LLM Vulnerability Judge |

## 13.2 Evidence 数据结构

```
type Evidence struct {    ID             string    ProjectID      string    EngagementID   string    TaskID         string    SourceType     string    SourceRef      string    Title          string    Summary        string    FilePath       string    ContentHash    string    ContentType    string    CollectedAt    string    CollectedBy    string    RedactionState string    IntegrityState string}
```

证据至少应保留：

- 来源；

- 采集时间；

- 关联任务；

- 关联资产；

- 采集方法；

- 内容摘要；

- 文件位置；

- Hash；

- 脱敏状态；

- 完整性状态。

文件证据不能只放在内存或 Agent 上下文中。

## 13.3 Finding 数据结构

```
type Finding struct {    ID             string    ProjectID      string    EngagementID   string    Title          string    Description    string    Severity       string    Confidence     string    Status         string    AffectedAssets []string    EvidenceRefs   []string    Reasoning      string    RiskImpact     string    Remediation    string    JudgeModel     string    JudgePromptVersion string}
```

生产环境还需要补充分类、CWE 映射、验证状态、重复关系、修复状态和报告状态。

## 13.4 漏洞判断流程

```
工具运行   |   v获得原始输出   |   v结果规范化   |   v必要证据整理   |   vEvidence 保存   |   vLLM Vulnerability Judge   |   v判断是否有充分证据   |   +---- 不充分 ---> CANDIDATE / UNDER_REVIEW   |   +---- 不成立 ---> REJECTED   |   +---- 成立 -----> CONFIRMED   |   vCoverage 更新   |   v报告生成
```

LLM 判断必须引用 Evidence ID。

禁止仅因为某个工具输出了“存在漏洞”就自动将 Finding 设置为 `CONFIRMED`。

## 13.5 Coverage Matrix

覆盖矩阵用于判断测试是否完整，而不是单纯统计发现数量。

维度至少包括：

- 项目；

- Engagement；

- 领域；

- 资产；

- 身份；

- 测试分类；

- 测试项；

- 执行状态；

- 结果；

- 证据引用；

- 阻塞原因；

- 是否不适用；

- 最后更新时间。

Coverage Reviewer 应定期检查：

- 是否有高优先级资产未测试；

- 是否有适用测试项尚未执行；

- 是否只测试了未认证身份；

- 是否遗漏其他已提供身份；

- 是否遗漏跨资产和跨功能关系；

- 是否有候选漏洞缺少证据；

- 是否存在测试失败但被错误标记为完成；

- 是否因单个漏洞而提前结束测试。

---

# 第十四章 PostgreSQL 数据模型参考

## 14.1 数据库设计原则

PostgreSQL 是权威结构化状态存储。

第一版不强制引入 Redis、独立图数据库和对象存储。

主要数据保留在关系表中，复杂属性可以通过 JSONB 扩展。

文件证据和报告保存在项目目录中，数据库保存元数据、路径和 Hash。

## 14.2 核心表建议

```
workspacesprojectsengagementsauthorizationsassetstaskstask_dependenciestask_budgetstask_leasesagent_profilesagent_runsagent_eventsmodel_providersmodel_configsmodel_usageskillsskill_versionsskill_bindingscapabilitiestoolstool_versionstool_runspolicy_rulespolicy_decisionsapproval_requestsapproval_grantscoverage_itemscoverage_eventsevidencefindingsfinding_evidenceknowledge_sourcesknowledge_documentsartifactsaudit_events
```

## 14.3 SQL 结构示例

```
CREATE TABLE projects (    id UUID PRIMARY KEY,    name TEXT NOT NULL,    description TEXT NOT NULL DEFAULT '',    storage_path TEXT NOT NULL,    status TEXT NOT NULL,    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW());CREATE TABLE engagements (    id UUID PRIMARY KEY,    project_id UUID NOT NULL REFERENCES projects(id),    name TEXT NOT NULL,    status TEXT NOT NULL,    authorization_id UUID,    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW());CREATE TABLE tasks (    id UUID PRIMARY KEY,    project_id UUID NOT NULL REFERENCES projects(id),    engagement_id UUID NOT NULL REFERENCES engagements(id),    parent_task_id UUID REFERENCES tasks(id),    task_type TEXT NOT NULL,    status TEXT NOT NULL,    priority INTEGER NOT NULL DEFAULT 50,    plan JSONB NOT NULL DEFAULT '{}'::jsonb,    result JSONB NOT NULL DEFAULT '{}'::jsonb,    budget JSONB NOT NULL DEFAULT '{}'::jsonb,    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW());CREATE TABLE agent_events (    id UUID PRIMARY KEY,    project_id UUID NOT NULL REFERENCES projects(id),    engagement_id UUID,    task_id UUID,    agent_run_id UUID,    sequence_no BIGINT NOT NULL,    event_type TEXT NOT NULL,    summary TEXT NOT NULL,    detail JSONB NOT NULL DEFAULT '{}'::jsonb,    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),    UNIQUE(task_id, sequence_no));CREATE TABLE evidence (    id UUID PRIMARY KEY,    project_id UUID NOT NULL REFERENCES projects(id),    engagement_id UUID,    task_id UUID,    title TEXT NOT NULL,    source_type TEXT NOT NULL,    file_path TEXT NOT NULL,    content_hash TEXT NOT NULL,    content_type TEXT NOT NULL,    integrity_state TEXT NOT NULL,    collected_at TIMESTAMPTZ NOT NULL,    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW());CREATE TABLE findings (    id UUID PRIMARY KEY,    project_id UUID NOT NULL REFERENCES projects(id),    engagement_id UUID,    title TEXT NOT NULL,    severity TEXT NOT NULL,    confidence TEXT NOT NULL,    status TEXT NOT NULL,    description TEXT NOT NULL,    reasoning TEXT NOT NULL,    remediation TEXT NOT NULL DEFAULT '',    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW());CREATE TABLE finding_evidence (    finding_id UUID NOT NULL REFERENCES findings(id),    evidence_id UUID NOT NULL REFERENCES evidence(id),    PRIMARY KEY (finding_id, evidence_id));
```

以上仅是核心表结构片段，不是完整迁移文件。正式实现还必须添加外键策略、索引、唯一性、并发更新控制、软删除或物理删除策略、审计要求和数据迁移测试。

## 14.4 事件时间线

AI 指挥中心使用统一活动时间线。

事件类型至少包含：

```
USER_COMMANDAI_PLAN_CREATEDAI_PLAN_UPDATEDTASK_CREATEDTASK_STARTEDTASK_COMPLETEDAGENT_CREATEDAGENT_STARTEDAGENT_COMPLETEDTOOL_REQUESTEDTOOL_STARTEDTOOL_COMPLETEDPOLICY_DECISIONAPPROVAL_REQUESTEDAPPROVAL_GRANTEDAPPROVAL_DENIEDEVIDENCE_CREATEDFINDING_CANDIDATEFINDING_CONFIRMEDCOVERAGE_UPDATEDARTIFACT_CREATEDTASK_PAUSEDTASK_CANCELLED
```

事件应包含：

- 事件 ID；

- 真实发生时间；

- 项目 ID；

- Engagement ID；

- Task ID；

- Agent Run ID；

- 事件类型；

- 摘要；

- 详情引用；

- 序列号。

中央事件时间线默认显示摘要，点击后才展开原始输出和详细信息。

同一任务内应采用单调递增的序列号，不能仅依赖时间戳排序处理并发事件。

## 14.5 项目目录结构

```
/var/lib/guiche/projects/  └── {project-id}/       ├── project.json       ├── engagements/       │    └── {engagement-id}/       │         ├── tasks/       │         │    └── {task-id}/       │         │         ├── raw/       │         │         ├── evidence/       │         │         ├── analysis/       │         │         └── logs/       │         ├── findings/       │         └── reports/       ├── artifacts/       └── exports/
```

项目路径必须由 Project File Manager 统一管理。

不能允许 Agent 自行选择宿主机任意目录写入文件。

## 14.6 删除项目

根据既定决策：

- Web UI 允许用户删除项目；

- 删除前明确展示不可恢复提示；

- 删除项目数据库记录和对应输出文件；

- 删除过程中需要有可追溯的删除任务记录；

- 删除完成后不得残留该项目的业务文件；

- 系统不执行自动备份；

- 不提供默认自动恢复机制。

如果项目中存在正在执行的任务，应先阻止新的任务启动并完成必要的执行终止，然后再进入删除流程。

特殊 R2 临时回滚副本不属于项目自动备份。

---

# 第十五章 Project File Manager 与报告引擎

## 15.1 File Manager

File Manager 负责：

- 项目路径分配；

- 目录创建；

- 文件类型检测；

- 文件名规范化；

- 文件大小限制；

- 文件 Hash；

- 临时文件管理；

- 文件归档；

- 路径安全检查；

- 删除项目文件；

- 报告输出。

所有文件操作必须验证最终路径属于当前项目目录。

不能只靠字符串前缀判断文件是否在项目目录中，应处理规范化路径和符号链接问题。

## 15.2 Artifact

所有输出物都应成为 Artifact 数据。

例如：

- 测试报告；

- 资产清单；

- 覆盖矩阵；

- 漏洞清单；

- 证据导出包；

- 单项分析文档；

- 用户上传的项目材料。

每个 Artifact 至少记录：

- Artifact ID；

- 类型；

- 文件名；

- 项目归属；

- Engagement 归属；

- 文件路径；

- MIME Type；

- Hash；

- 生成时间；

- 生成来源；

- 关联任务；

- 版本。

## 15.3 报告引擎

第一版支持：

- Markdown；

- HTML；

- PDF；

- DOCX。

推荐处理方式：

```
Finding / Coverage / Evidence / Asset               |               v        Report Data Model               |               v         Markdown Renderer               |        +------+------+        |      |      |        v      v      v       HTML   PDF   DOCX
```

不要给四种输出格式分别编写四套漏洞数据逻辑。

所有格式必须基于统一 Report Data Model。

报告必须区分：

- 已确认漏洞；

- 候选问题；

- 已排除问题；

- 已测试未发现；

- 未测试；

- 不适用；

- 受阻塞的测试项。

---

# 第十六章 Web 前端技术参考

## 16.1 前端目录建议

```
web/src/│├── app/│   ├── router/│   ├── providers/│   └── layouts/│├── api/│   ├── client/│   ├── projects/│   ├── engagements/│   ├── tasks/│   ├── agents/│   ├── coverage/│   ├── findings/│   └── artifacts/│├── features/│   ├── project/│   ├── command-center/│   ├── activity-timeline/│   ├── asset/│   ├── task/│   ├── agent/│   ├── coverage/│   ├── finding/│   ├── evidence/│   ├── approval/│   ├── report/│   ├── skill-center/│   ├── model-settings/│   └── system-settings/│├── components/│   ├── ui/│   ├── layout/│   ├── data-display/│   └── feedback/│├── hooks/├── stores/├── theme/├── styles/├── types/└── utils/
```

## 16.2 UI 已确认设计原则

第一版工作台沿用已确认的布局：

```
┌─────────────────────────────────────────────────────────┐│ 顶部全局导航                                             │├──────────────┬────────────────────────┬─────────────────┤│              │                        │                 ││ 左侧项目导航 │ 中央 AI 对话 / 活动流   │ 右侧项目工作区  ││              │                        │                 ││ 项目         │ AI 计划                │ 当前任务        ││ 测试活动     │ Agent 活动             │ Agent           ││ 资产         │ 工具调用               │ 资产            ││ 任务         │ 证据产生               │ 测试覆盖        ││ 输出物       │ 漏洞判断               │ 漏洞            ││              │ 输出物生成             │ 证据            ││              │                        │ 输出物          │├──────────────┴────────────────────────┴─────────────────┤│ 底部固定指令输入框                                       │└─────────────────────────────────────────────────────────┘
```

活动时间线统一展示：

- AI 计划；

- 任务执行；

- Agent 活动；

- 工具调用；

- 证据产生；

- 漏洞判断；

- 输出物生成。

默认显示摘要，需要时展开详情和原始输出。

## 16.3 SSE 和 WebSocket 事件结构

建议统一前端事件模型：

```
export type ActivityEvent = {  id: string;  sequence: number;  projectId: string;  engagementId?: string;  taskId?: string;  agentRunId?: string;  type: string;  occurredAt: string;  summary: string;  detailAvailable: boolean;  detailRef?: string;};
```

SSE 用于服务端向前端推送大部分活动事件。

WebSocket 用于确实需要双向交互的功能，例如实时控制、交互会话等。

前端需要支持：

- 断线重连；

- Last-Event-ID 或序列号恢复；

- 历史事件分页；

- 重复事件去重；

- 序列号缺口检测；

- 实时状态和历史状态合并。

前端展示的事件时间线不能只依赖浏览器内存。需要支持重新查询服务端历史事件。

## 16.4 主题

使用 Theme Provider 和 CSS Variables。

主题模式：

- Light；

- Dark；

- System。

用户选择需要持久化。

设计 Token 需要统一维护：

- 颜色；

- 背景；

- 字体；

- 字号；

- 间距；

- 圆角；

- 阴影；

- 边框；

- 状态色；

- 交互状态。

不要在各组件中随意写入大量独立颜色值。

## 16.5 前后端状态映射

后端状态是权威状态，前端负责显示。

不能为了 UI 方便在前端创造和后端不一致的业务状态。

例如：

- `WAITING_APPROVAL` 显示“等待审批”；

- `NOT_TESTED` 显示“未测试”；

- `TESTED_NO_ISSUE` 显示“已测试，未发现问题”；

- `DENIED_UNSUPPORTED` 显示“当前版本不支持”。

---

# 第十七章 对外 API 设计参考

## 17.1 API 分组

建议按业务领域划分：

```
/api/v1/auth/api/v1/workspaces/api/v1/projects/api/v1/engagements/api/v1/authorizations/api/v1/assets/api/v1/tasks/api/v1/commands/api/v1/agents/api/v1/coverage/api/v1/findings/api/v1/evidence/api/v1/artifacts/api/v1/approvals/api/v1/skills/api/v1/knowledge/api/v1/models/api/v1/tools/api/v1/policies/api/v1/system
```

## 17.2 指令接口

示例：

```
POST /api/v1/projects/{projectId}/commandsContent-Type: application/json
```

```
{  "engagement_id": "engagement-id",  "input": "继续分析尚未完成的测试维度",  "command_mode": "GUIDANCE",  "idempotency_key": "request-id"}
```

指令模式至少区分：

- 即时指导；

- 排队指令；

- 独立提问。

最终模式名称以实施方案和 UI 规范为准，后端应采用枚举，不应依赖自由文本猜测。

## 17.3 审批接口

```
GET /api/v1/approvalsPOST /api/v1/approvals/{approvalId}/decision
```

用户审批必须关联具体请求，包含：

- 请求内容；

- 目标；

- 操作内容；

- 风险；

- 影响；

- 执行范围；

- 有效期限；

- 是否需要临时回滚副本；

- 审批结果。

不能以一个通用的“允许执行”按钮授予长期或无限制权限。

---

# 第十八章 一个完整的端到端运行示例

## 18.1 场景

用户创建一个已授权的 Web 应用安全测试项目。

项目包含：

- 一个测试活动；

- 一个 Web 目标资产；

- 用户提供的一个测试账号；

- 明确授权范围；

- 默认自主测试策略；

- 已配置的模型；

- 已安装的 Web 领域技能。

本示例仅说明系统内部协作流程，不包含实际攻击载荷或破坏性测试操作。

## 18.2 第一步：用户输入指令

用户在 AI 指挥中心输入：

“先梳理当前目标的应用结构和主要测试入口，再按风险优先级制定测试计划。”

前端提交到 Command API。

后端：

1. 检查当前用户会话；

2. 确认项目存在；

3. 确认测试活动存在；

4. 读取授权范围；

5. 创建任务；

6. 写入用户指令事件。

## 18.3 第二步：Orchestrator 规划

Supervisor 调用 Context Builder，整理：

- 项目基本信息；

- 已授权目标；

- 资产清单；

- 身份资料；

- 已完成测试项；

- 历史活动事件；

- 已加载技能；

- 知识来源；

- 任务预算。

Planner 生成结构化计划。

Plan Validator 检查计划结构、资产引用、能力引用、依赖关系和任务预算。

## 18.4 第三步：选择 Agent 和 Skill

系统选择：

- Asset Analyst；

- Web Specialist；

- Coverage Reviewer。

加载：

- Web 应用安全评估 Skill；

- Web 资产分析相关 Skill；

- Evidence Management Skill。

读取适用知识资料。

技能只提供工作指导，不直接授予任何工具权限。

## 18.5 第四步：执行请求

Agent 通过 Capability Registry 请求适用的只读能力。

Tool Gateway：

1. 校验参数；

2. 校验资产引用；

3. 调用 Policy Engine；

4. 检查预算；

5. 记录策略决策；

6. 交给 Scheduler；

7. 由 Docker Manager 调度执行容器。

工具结果返回后，先存储原始结果和必要证据。

## 18.6 第五步：分析结果

Evidence Analyst 对证据进行整理。

Vulnerability Judge 只能在证据达到要求时判断漏洞结论。

Coverage Reviewer 检查：

- 是否完成应用结构梳理；

- 是否发现新的测试入口；

- 是否有适用测试项被遗漏；

- 是否有测试受阻；

- 是否需要补充任务。

## 18.7 第六步：继续执行或等待审批

如果下一步仍是授权范围内的低风险自主操作，Policy Engine 可以返回 `AUTO_ALLOWED`。

如果需要用户审批，返回 `APPROVAL_REQUIRED`，在 UI 中创建审批事件。

如果属于禁止操作，返回 `DENIED`。

如果属于第一版不支持的领域或能力，返回 `DENIED_UNSUPPORTED`。

模型不能覆盖这些决策。

## 18.8 第七步：活动时间线和输出物

每个阶段产生统一事件：

```
用户指令  |AI 制定计划  |Agent 创建  |Skill 加载  |任务启动  |工具请求  |策略检查  |工具执行  |证据产生  |LLM 分析  |覆盖审查  |报告生成
```

右侧项目工作区实时显示：

- 当前任务；

- Agent；

- 资产；

- 覆盖矩阵；

- 漏洞；

- 证据；

- 输出物；

- 执行环境。

用户关闭页面后，项目任务状态仍保存在 PostgreSQL 中；重新进入项目后可以继续查看或发出指令。

---

# 第十九章 测试体系与质量门禁

## 19.1 单元测试

核心领域必须有单元测试：

- Policy Engine；

- Scope Validator；

- Budget Validator；

- Skill Parser；

- Skill Resolver；

- Model Router；

- Task State Machine；

- Coverage State Machine；

- Finding Judge；

- File Path Validator。

## 19.2 集成测试

必须测试：

- PostgreSQL Repository；

- Event Store；

- Model Adapter；

- Tool Gateway；

- Scheduler；

- Docker Manager；

- Evidence Storage；

- Project File Manager；

- SSE 事件推送；

- 报告生成。

## 19.3 端到端测试

至少有一个本地授权测试环境，完整验证：

1. 创建项目；

2. 创建测试活动；

3. 配置授权；

4. 提供测试身份；

5. 输入指令；

6. AI 制定计划；

7. 创建 Agent；

8. 加载技能；

9. 提交 Capability 请求；

10. Policy Engine 判断；

11. Tool Gateway 调用；

12. Docker 环境执行；

13. 采集证据；

14. LLM 分析；

15. 更新覆盖；

16. 生成报告；

17. 页面刷新后恢复历史；

18. 用户删除项目后清理项目数据和文件。

## 19.4 必须设置的质量门禁

每个合并到主分支的核心变更必须满足：

- 代码格式检查通过；

- 静态检查通过；

- 单元测试通过；

- 必要集成测试通过；

- 安全边界测试通过；

- 数据库迁移测试通过；

- 接口契约测试通过；

- 不存在未解释的占位实现；

- 文档和接口定义同步更新。

## 19.5 禁止以下伪完成情况

| 不合格实现                                | 为什么不合格             |
| ----------------------------------------- | ------------------------ |
| 只有 Agent 接口，没有实际 Runtime         | 不具备执行能力           |
| 只有工具列表，没有 Tool Gateway           | 无法统一执行管控         |
| 只有 Policy Prompt，没有 Go Policy Engine | 安全策略可被绕过         |
| 只有技能文件，没有 Skill Runtime          | 不具备技能加载和管理能力 |
| 只有漏洞表，没有证据关联                  | 无法证明结论             |
| 只有任务记录，没有 Scheduler              | 无法可靠管理执行         |
| 只有 SSE 页面，没有历史恢复               | 断线后丢失活动           |
| 只有覆盖统计，没有覆盖状态机              | 无法识别测试遗漏         |
| 只有模型配置，没有能力路由                | 无法支撑多模型协作       |
| 只有 Docker 启动代码，没有资源限制        | 执行环境不受控           |

---

# 第二十章 分阶段实现建议

本指南不替代《鬼車研发实施方案 V1.2》中的 P0～P15 阶段计划，而是提供每个阶段可参考的代码模块和实现顺序。

推荐从以下基础能力开始组织研发：

| 顺序 | 模块                  | 主要完成标准                       |
| ---- | --------------------- | ---------------------------------- |
| 1    | 项目与测试活动 Domain | 状态、数据模型和基础 Repository    |
| 2    | PostgreSQL 持久化     | 项目、任务、事件等权威数据可保存   |
| 3    | Project File Manager  | 项目目录和输出物管理可用           |
| 4    | Model Gateway         | 四类协议具有统一调用接口           |
| 5    | Agent Runtime         | Agent 生命周期和事件记录可用       |
| 6    | Orchestrator          | 用户指令能够形成结构化任务计划     |
| 7    | Policy Engine         | 所有决策由确定性 Go 规则执行       |
| 8    | Capability Registry   | 能力注册、Schema 校验和查询可用    |
| 9    | Skill Runtime         | 技能导入、验证、加载、版本管理可用 |
| 10   | Tool Gateway          | 工具请求统一进入安全执行链路       |
| 11   | Scheduler             | 预算、并发、取消、超时和恢复可用   |
| 12   | Docker Manager        | Kali 隔离执行、环境记录和清理可用  |
| 13   | Asset/Coverage        | 资产和测试覆盖闭环可用             |
| 14   | Evidence/Finding      | 证据存储和 LLM 漏洞判断可用        |
| 15   | Knowledge             | 六大领域知识组织和检索可用         |
| 16   | Report/UI             | 活动时间线、工作区和报告完整接通   |

顺序可以根据 V1.2 的阶段依赖做调整，但不能将核心安全边界、持久化和执行链路推迟到后期再补。

---

# 第二十一章 对 AI 编程实施 Agent 的强制要求

本节用于约束负责实际编码的 AI 编程 Agent。

## 21.1 实施前

必须先阅读：

1. 总体架构设计 V1.0；

2. 研发实施方案 V1.2；

3. 产品需求与 Web UI 详细设计规范 V1.0；

4. 本技术参考指南 V1.0。

不得只阅读本指南就开始孤立开发某个模块。

## 21.2 实施中

每个模块必须交付：

- 目录和文件；

- 完整数据结构；

- 接口定义；

- 真实实现；

- 依赖注入；

- 错误处理；

- 日志和事件；

- 单元测试；

- 集成测试；

- 配置；

- 数据库迁移（如适用）；

- API 契约（如适用）；

- 文档；

- 验收结果。

如果某项能力暂时没有实现，必须明确标注：

- 未实现；

- 部分实现；

- 仅有接口；

- 模拟数据；

- 未接入真实执行；

- 未经过集成测试。

禁止把接口占位、模拟结果或硬编码数据描述为已经完成。

## 21.3 实施后

AI 编程 Agent 必须提供：

1. 本次修改文件清单；

2. 每个文件的职责；

3. 新增和修改的接口；

4. 数据库变化；

5. 运行方式；

6. 测试命令；

7. 测试结果；

8. 已知限制；

9. 未完成事项；

10. 对照实施方案的完成状态。

不能仅给出“已完成”或“测试通过”的结论，必须提供可核实的信息。

## 21.4 设计变更

如果编程 Agent 发现本指南与实际项目存在冲突：

1. 先识别冲突；

2. 标记冲突涉及的模块；

3. 说明原方案的问题；

4. 提出调整建议；

5. 评估对其他模块的影响；

6. 未得到明确变更授权前，不得擅自改变已确认的核心架构和安全边界。

---

# 第二十二章 最终技术基线

鬼車第一版最终应形成以下技术闭环：

```
用户指令   |   vGo Application   |   vAI Orchestrator   |   vPlanner / Agent Runtime   |   +------ Model Gateway   |   +------ Skill Runtime   |   +------ Knowledge Retrieval   |   vCapability Registry   |   vPolicy Engine   |   vTool Gateway   |   vScheduler   |   vDocker Manager   |   vKali / Python Executor   |   vTool Result   |   vEvidence Service   |   vLLM Vulnerability Judge   |   vCoverage Reviewer   |   vFinding / Artifact / Report   |   vPostgreSQL + Project Files   |   vSSE / WebSocket   |   vWeb UI
```

## 最终不可妥协的十项要求

1. **AI 必须真正参与规划、决策和动态任务组织，不能退化为固定扫描流程。**

2. **Go Orchestrator 必须掌握权威任务组织和运行状态。**

3. **Agent 可以动态创建，但不能动态突破权限。**

4. **Skill 可以指导 Agent，但不能授权 Agent。**

5. **所有工具执行必须通过 Policy Engine 和 Tool Gateway。**

6. **任务预算、并发、超时、取消和资源约束必须由确定性代码实施。**

7. **工具结果、证据和漏洞结论必须分层保存。**

8. **LLM 必须根据证据做最终漏洞判断，不能直接采信工具标签。**

9. **六大领域必须建立可持续扩展的知识和覆盖体系，不能只实现表面入口。**

10. **项目、任务、事件、证据和输出物必须持久化，测试活动结束后仍能继续使用项目。**

**本指南的最终目标不是让鬼車拥有更多 Agent、更多 Prompt 或更多工具，而是建立一个真正可运行、可控制、可追溯、能持续自主工作的 AI 安全测试系统。**