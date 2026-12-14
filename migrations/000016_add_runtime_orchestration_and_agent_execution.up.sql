CREATE TABLE runtime_runs (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    engagement_id UUID NOT NULL,
    owner_user_id UUID NOT NULL REFERENCES user_accounts(id),
    source_type TEXT NOT NULL
        CHECK (source_type IN ('USER_COMMAND', 'MANUAL_CONSOLE')),
    status TEXT NOT NULL
        CHECK (status IN (
            'CREATED', 'QUEUED', 'INITIALIZING', 'PLANNING', 'RUNNING',
            'WAITING_APPROVAL', 'WAITING_USER', 'PAUSED', 'CANCELLING',
            'SUCCEEDED', 'FAILED', 'CANCELLED', 'BUDGET_EXHAUSTED'
        )),
    objective TEXT NOT NULL,
    current_plan_revision_id UUID,
    budget_policy JSONB NOT NULL DEFAULT '{}'::jsonb,
    usage_summary JSONB NOT NULL DEFAULT '{}'::jsonb,
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    last_error_code TEXT,
    last_error_summary TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (engagement_id, project_id)
        REFERENCES engagements(id, project_id) ON DELETE CASCADE,
    UNIQUE (id, project_id)
);

CREATE INDEX idx_runtime_runs_project_status
    ON runtime_runs(project_id, status, created_at DESC);

CREATE INDEX idx_runtime_runs_engagement
    ON runtime_runs(engagement_id, created_at DESC);

CREATE TABLE runtime_turns (
    id UUID PRIMARY KEY,
    runtime_run_id UUID NOT NULL,
    project_id UUID NOT NULL,
    turn_number INTEGER NOT NULL CHECK (turn_number > 0),
    turn_type TEXT NOT NULL
        CHECK (turn_type IN (
            'USER_INSTRUCTION', 'INITIAL_PLAN', 'REPLAN',
            'DECISION', 'RESUME', 'FINAL_RESPONSE', 'SYSTEM_RECOVERY'
        )),
    source_command_id UUID,
    initiating_user_id UUID REFERENCES user_accounts(id),
    status TEXT NOT NULL
        CHECK (status IN ('RECEIVED', 'PROCESSING', 'WAITING_USER', 'COMPLETED', 'FAILED', 'CANCELLED')),
    input_summary TEXT NOT NULL DEFAULT '',
    output_summary JSONB NOT NULL DEFAULT '{}'::jsonb,
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (runtime_run_id, project_id)
        REFERENCES runtime_runs(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (source_command_id, project_id)
        REFERENCES commands(id, project_id),
    UNIQUE (runtime_run_id, turn_number),
    UNIQUE (id, runtime_run_id, project_id)
);

CREATE INDEX idx_runtime_turns_run_number
    ON runtime_turns(runtime_run_id, turn_number DESC);

CREATE TABLE plan_revisions (
    id UUID PRIMARY KEY,
    runtime_run_id UUID NOT NULL,
    project_id UUID NOT NULL,
    runtime_turn_id UUID NOT NULL,
    revision_number INTEGER NOT NULL CHECK (revision_number > 0),
    created_by_type TEXT NOT NULL
        CHECK (created_by_type IN ('ORCHESTRATOR', 'USER', 'SYSTEM')),
    created_by_id UUID,
    change_reason TEXT NOT NULL,
    plan JSONB NOT NULL,
    validation_status TEXT NOT NULL
        CHECK (validation_status IN ('PENDING', 'VALID', 'INVALID', 'SUPERSEDED')),
    validation_report JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (runtime_run_id, project_id)
        REFERENCES runtime_runs(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (runtime_turn_id, runtime_run_id, project_id)
        REFERENCES runtime_turns(id, runtime_run_id, project_id),
    UNIQUE (runtime_run_id, revision_number),
    UNIQUE (id, runtime_run_id, project_id)
);

ALTER TABLE runtime_runs
    ADD CONSTRAINT fk_runtime_runs_current_plan
    FOREIGN KEY (current_plan_revision_id, id, project_id)
    REFERENCES plan_revisions(id, runtime_run_id, project_id);

ALTER TABLE tasks
    ADD COLUMN runtime_run_id UUID,
    ADD COLUMN plan_revision_id UUID,
    ADD COLUMN domain TEXT,
    ADD COLUMN suggested_agent_role TEXT,
    ADD COLUMN target_refs JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN required_capabilities JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN completion_criteria JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN attempt_count INTEGER NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    ADD COLUMN lease_generation BIGINT NOT NULL DEFAULT 0 CHECK (lease_generation >= 0),
    ADD CONSTRAINT fk_tasks_runtime_run
        FOREIGN KEY (runtime_run_id, project_id)
        REFERENCES runtime_runs(id, project_id),
    ADD CONSTRAINT fk_tasks_plan_revision
        FOREIGN KEY (plan_revision_id, runtime_run_id, project_id)
        REFERENCES plan_revisions(id, runtime_run_id, project_id);
ALTER TABLE tasks
    ADD CONSTRAINT chk_task_plan_revision_requires_runtime_run
        CHECK (plan_revision_id IS NULL OR runtime_run_id IS NOT NULL);

CREATE INDEX idx_tasks_runtime_run
    ON tasks(runtime_run_id, status, created_at)
    WHERE runtime_run_id IS NOT NULL;

CREATE TABLE task_leases (
    task_id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    worker_id TEXT NOT NULL,
    lease_token_hash BYTEA NOT NULL,
    lease_generation BIGINT NOT NULL DEFAULT 1 CHECK (lease_generation > 0),
    leased_until TIMESTAMPTZ NOT NULL,
    heartbeat_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (task_id, project_id)
        REFERENCES tasks(id, project_id) ON DELETE CASCADE,
    CHECK (octet_length(lease_token_hash) = 32)
);

CREATE INDEX idx_task_leases_expiry
    ON task_leases(leased_until);

ALTER TABLE agent_runs
    DROP CONSTRAINT IF EXISTS agent_runs_status_check;

ALTER TABLE agent_runs
    ADD CONSTRAINT chk_agent_runs_runtime_status
        CHECK (status IN (
            'PROPOSED', 'VALIDATING', 'CREATED', 'QUEUED', 'INITIALIZING', 'RUNNING',
            'WAITING_MODEL', 'WAITING_TOOL', 'WAITING_APPROVAL', 'WAITING_PARENT',
            'PAUSED', 'COMPLETING', 'COMPLETED', 'SUCCEEDED', 'FAILED',
            'CANCEL_REQUESTED', 'CANCELLED', 'TIMED_OUT', 'BLOCKED', 'QUARANTINED'
        ));

ALTER TABLE agent_runs
    ADD COLUMN runtime_run_id UUID,
    ADD COLUMN definition_version TEXT NOT NULL DEFAULT '1.0.0',
    ADD COLUMN profile_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN capability_snapshot JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN budget_snapshot JSONB NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN lease_generation BIGINT NOT NULL DEFAULT 0 CHECK (lease_generation >= 0),
    ADD CONSTRAINT fk_agent_runs_runtime_run
        FOREIGN KEY (runtime_run_id, project_id)
        REFERENCES runtime_runs(id, project_id);

CREATE INDEX idx_agent_runs_runtime_run
    ON agent_runs(runtime_run_id, status, created_at)
    WHERE runtime_run_id IS NOT NULL;

CREATE TABLE runtime_budget_counters (
    runtime_run_id UUID NOT NULL,
    project_id UUID NOT NULL,
    resource_type TEXT NOT NULL
        CHECK (resource_type IN (
            'TOTAL_RUNTIME_SECONDS', 'MODEL_CALLS', 'MODEL_TOKENS', 'TOOL_CALLS',
            'AGENT_COUNT', 'AGENT_DEPTH', 'REPLAN_COUNT', 'RETRY_COUNT',
            'CONCURRENCY', 'OUTPUT_BYTES'
        )),
    max_amount BIGINT NOT NULL CHECK (max_amount >= 0),
    used_amount BIGINT NOT NULL DEFAULT 0 CHECK (used_amount >= 0),
    reserved_amount BIGINT NOT NULL DEFAULT 0 CHECK (reserved_amount >= 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (runtime_run_id, resource_type),
    FOREIGN KEY (runtime_run_id, project_id)
        REFERENCES runtime_runs(id, project_id) ON DELETE CASCADE,
    CHECK (used_amount + reserved_amount <= max_amount)
);

CREATE TABLE runtime_budget_reservations (
    id UUID PRIMARY KEY,
    runtime_run_id UUID NOT NULL,
    project_id UUID NOT NULL,
    task_id UUID,
    agent_run_id UUID,
    resource_type TEXT NOT NULL,
    reserved_amount BIGINT NOT NULL CHECK (reserved_amount > 0),
    actual_amount BIGINT,
    status TEXT NOT NULL
        CHECK (status IN ('RESERVED', 'COMMITTED', 'RELEASED', 'EXPIRED')),
    idempotency_key TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (runtime_run_id, project_id)
        REFERENCES runtime_runs(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (task_id, project_id)
        REFERENCES tasks(id, project_id),
    FOREIGN KEY (agent_run_id, project_id)
        REFERENCES agent_runs(id, project_id),
    UNIQUE (runtime_run_id, idempotency_key),
    CHECK (actual_amount IS NULL OR actual_amount >= 0)
);

CREATE INDEX idx_runtime_budget_reservations_pending
    ON runtime_budget_reservations(runtime_run_id, status, resource_type);

CREATE TABLE runtime_checkpoints (
    id UUID PRIMARY KEY,
    runtime_run_id UUID NOT NULL,
    project_id UUID NOT NULL,
    task_id UUID,
    agent_run_id UUID,
    checkpoint_number BIGINT NOT NULL CHECK (checkpoint_number > 0),
    checkpoint_type TEXT NOT NULL
        CHECK (checkpoint_type IN ('RUN', 'TASK', 'AGENT')),
    state_snapshot JSONB NOT NULL,
    state_hash TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (runtime_run_id, project_id)
        REFERENCES runtime_runs(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (task_id, project_id)
        REFERENCES tasks(id, project_id),
    FOREIGN KEY (agent_run_id, project_id)
        REFERENCES agent_runs(id, project_id),
    UNIQUE (runtime_run_id, checkpoint_number)
);

CREATE TABLE agent_execution_steps (
    id UUID PRIMARY KEY,
    agent_run_id UUID NOT NULL,
    project_id UUID NOT NULL,
    step_number INTEGER NOT NULL CHECK (step_number > 0),
    step_type TEXT NOT NULL
        CHECK (step_type IN (
            'CONTEXT_BUILT', 'MODEL_REQUESTED', 'MODEL_COMPLETED',
            'DECISION_VALIDATED', 'POLICY_CHECKED', 'TOOL_REQUESTED',
            'TOOL_COMPLETED', 'PARENT_REQUESTED', 'OUTPUT_PERSISTED'
        )),
    status TEXT NOT NULL
        CHECK (status IN ('PENDING', 'RUNNING', 'COMPLETED', 'FAILED', 'SKIPPED')),
    model_invocation_id UUID REFERENCES llm_invocations(id),
    tool_run_id UUID,
    policy_decision_id UUID,
    input_reference JSONB NOT NULL DEFAULT '{}'::jsonb,
    output_reference JSONB NOT NULL DEFAULT '{}'::jsonb,
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    error_code TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (agent_run_id, project_id)
        REFERENCES agent_runs(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (tool_run_id, project_id)
        REFERENCES tool_runs(id, project_id),
    FOREIGN KEY (policy_decision_id, project_id)
        REFERENCES policy_decisions(id, project_id),
    UNIQUE (agent_run_id, step_number)
);

CREATE INDEX idx_agent_execution_steps_run
    ON agent_execution_steps(agent_run_id, step_number);

INSERT INTO agent_profiles (
    id, name, domain, description, version, input_schema, output_schema,
    allowed_skills, requested_capabilities, budget_defaults, enabled
)
VALUES
(
    gen_random_uuid(), 'SUPERVISOR', 'GENERAL', '协调 Agent 工作并向 Orchestrator 汇总结果。', '1.0.0',
    '{"type":"object","required":["objective","task_id"],"additionalProperties":false,"properties":{"objective":{"type":"string"},"task_id":{"type":"string"}}}'::jsonb,
    '{"type":"object","required":["status","summary","next_step_suggestions"],"additionalProperties":false,"properties":{"status":{"type":"string"},"summary":{"type":"string"},"next_step_suggestions":{"type":"array","items":{"type":"string"}}}}'::jsonb,
    '[]'::jsonb, '[]'::jsonb, '{"max_iterations":4,"max_model_calls":8}'::jsonb, TRUE
),
(
    gen_random_uuid(), 'PLANNER_SPECIALIST', 'GENERAL', '生成、验证并调整结构化任务计划。', '1.0.0',
    '{"type":"object","required":["objective","engagement_domains"],"additionalProperties":false,"properties":{"objective":{"type":"string"},"engagement_domains":{"type":"array","items":{"type":"string"}}}}'::jsonb,
    '{"type":"object","required":["plan_title","objective","tasks"],"additionalProperties":false,"properties":{"plan_title":{"type":"string"},"objective":{"type":"string"},"tasks":{"type":"array"}}}'::jsonb,
    '[]'::jsonb, '[]'::jsonb, '{"max_iterations":2,"max_model_calls":4}'::jsonb, TRUE
),
(
    gen_random_uuid(), 'WEB_SECURITY_SPECIALIST', 'WEB', '在授权范围内分析 Web 应用安全。', '1.0.0',
    '{"type":"object","required":["objective","assets"],"additionalProperties":false,"properties":{"objective":{"type":"string"},"assets":{"type":"array"}}}'::jsonb,
    '{"type":"object","required":["status","summary","facts","evidence_references"],"additionalProperties":false,"properties":{"status":{"type":"string"},"summary":{"type":"string"},"facts":{"type":"array"},"evidence_references":{"type":"array"}}}'::jsonb,
    '[]'::jsonb, '[]'::jsonb, '{"max_iterations":4,"max_model_calls":8}'::jsonb, TRUE
),
(
    gen_random_uuid(), 'API_SECURITY_SPECIALIST', 'API', '在授权范围内分析 API 安全。', '1.0.0',
    '{"type":"object","required":["objective","assets"],"additionalProperties":false,"properties":{"objective":{"type":"string"},"assets":{"type":"array"}}}'::jsonb,
    '{"type":"object","required":["status","summary","facts","evidence_references"],"additionalProperties":false,"properties":{"status":{"type":"string"},"summary":{"type":"string"},"facts":{"type":"array"},"evidence_references":{"type":"array"}}}'::jsonb,
    '[]'::jsonb, '[]'::jsonb, '{"max_iterations":4,"max_model_calls":8}'::jsonb, TRUE
),
(
    gen_random_uuid(), 'CLOUD_SECURITY_SPECIALIST', 'CLOUD', '在授权范围内分析云安全配置。', '1.0.0',
    '{"type":"object","required":["objective","assets"],"additionalProperties":false,"properties":{"objective":{"type":"string"},"assets":{"type":"array"}}}'::jsonb,
    '{"type":"object","required":["status","summary","facts","evidence_references"],"additionalProperties":false,"properties":{"status":{"type":"string"},"summary":{"type":"string"},"facts":{"type":"array"},"evidence_references":{"type":"array"}}}'::jsonb,
    '[]'::jsonb, '[]'::jsonb, '{"max_iterations":4,"max_model_calls":8}'::jsonb, TRUE
),
(
    gen_random_uuid(), 'MOBILE_SECURITY_SPECIALIST', 'MOBILE_APP', '在授权范围内分析移动 APP 安全。', '1.0.0',
    '{"type":"object","required":["objective","assets"],"additionalProperties":false,"properties":{"objective":{"type":"string"},"assets":{"type":"array"}}}'::jsonb,
    '{"type":"object","required":["status","summary","facts","evidence_references"],"additionalProperties":false,"properties":{"status":{"type":"string"},"summary":{"type":"string"},"facts":{"type":"array"},"evidence_references":{"type":"array"}}}'::jsonb,
    '[]'::jsonb, '[]'::jsonb, '{"max_iterations":4,"max_model_calls":8}'::jsonb, TRUE
),
(
    gen_random_uuid(), 'MINI_PROGRAM_SECURITY_SPECIALIST', 'MINI_PROGRAM', '在授权范围内分析小程序安全。', '1.0.0',
    '{"type":"object","required":["objective","assets"],"additionalProperties":false,"properties":{"objective":{"type":"string"},"assets":{"type":"array"}}}'::jsonb,
    '{"type":"object","required":["status","summary","facts","evidence_references"],"additionalProperties":false,"properties":{"status":{"type":"string"},"summary":{"type":"string"},"facts":{"type":"array"},"evidence_references":{"type":"array"}}}'::jsonb,
    '[]'::jsonb, '[]'::jsonb, '{"max_iterations":4,"max_model_calls":8}'::jsonb, TRUE
),
(
    gen_random_uuid(), 'LLM_SECURITY_SPECIALIST', 'LLM', '在授权范围内分析 LLM 应用安全。', '1.0.0',
    '{"type":"object","required":["objective","assets"],"additionalProperties":false,"properties":{"objective":{"type":"string"},"assets":{"type":"array"}}}'::jsonb,
    '{"type":"object","required":["status","summary","facts","evidence_references"],"additionalProperties":false,"properties":{"status":{"type":"string"},"summary":{"type":"string"},"facts":{"type":"array"},"evidence_references":{"type":"array"}}}'::jsonb,
    '[]'::jsonb, '[]'::jsonb, '{"max_iterations":4,"max_model_calls":8}'::jsonb, TRUE
),
(
    gen_random_uuid(), 'EVIDENCE_ANALYST', 'GENERAL', '分析证据并区分事实、假设和建议。', '1.0.0',
    '{"type":"object","required":["evidence_references"],"additionalProperties":false,"properties":{"evidence_references":{"type":"array"}}}'::jsonb,
    '{"type":"object","required":["facts","hypotheses","analysis","evidence_references"],"additionalProperties":false,"properties":{"facts":{"type":"array"},"hypotheses":{"type":"array"},"analysis":{"type":"array"},"evidence_references":{"type":"array"}}}'::jsonb,
    '[]'::jsonb, '[]'::jsonb, '{"max_iterations":3,"max_model_calls":6}'::jsonb, TRUE
),
(
    gen_random_uuid(), 'VULNERABILITY_JUDGE', 'GENERAL', '依据 Evidence 与验证标准判断候选漏洞。', '1.0.0',
    '{"type":"object","required":["candidate_finding","evidence_references"],"additionalProperties":false,"properties":{"candidate_finding":{"type":"object"},"evidence_references":{"type":"array"}}}'::jsonb,
    '{"type":"object","required":["judgment","rationale","evidence_references"],"additionalProperties":false,"properties":{"judgment":{"type":"string"},"rationale":{"type":"string"},"evidence_references":{"type":"array"}}}'::jsonb,
    '[]'::jsonb, '[]'::jsonb, '{"max_iterations":2,"max_model_calls":4}'::jsonb, TRUE
),
(
    gen_random_uuid(), 'COVERAGE_REVIEWER', 'GENERAL', '审查测试覆盖矩阵和未完成项目。', '1.0.0',
    '{"type":"object","required":["coverage_snapshot"],"additionalProperties":false,"properties":{"coverage_snapshot":{"type":"object"}}}'::jsonb,
    '{"type":"object","required":["coverage_gaps","completion_recommendation"],"additionalProperties":false,"properties":{"coverage_gaps":{"type":"array"},"completion_recommendation":{"type":"string"}}}'::jsonb,
    '[]'::jsonb, '[]'::jsonb, '{"max_iterations":2,"max_model_calls":4}'::jsonb, TRUE
),
(
    gen_random_uuid(), 'REPORT_GENERATOR', 'GENERAL', '将已验证事实、证据和限制整理成交付报告。', '1.0.0',
    '{"type":"object","required":["finding_references","evidence_references"],"additionalProperties":false,"properties":{"finding_references":{"type":"array"},"evidence_references":{"type":"array"}}}'::jsonb,
    '{"type":"object","required":["report_sections","limitations"],"additionalProperties":false,"properties":{"report_sections":{"type":"array"},"limitations":{"type":"array"}}}'::jsonb,
    '[]'::jsonb, '[]'::jsonb, '{"max_iterations":2,"max_model_calls":4}'::jsonb, TRUE
)
ON CONFLICT (name) DO NOTHING;

INSERT INTO capabilities (
    id, capability_key, name, description, version,
    input_schema, output_schema, effect_class, risk_class, enabled
)
VALUES
(gen_random_uuid(), 'web.passive_surface_review', 'Web 被动表面分析', '分析已提供的 Web 资产与配置资料，不主动请求目标。', '1.0.0', '{"type":"object"}'::jsonb, '{"type":"object"}'::jsonb, 'READ_ONLY', 'R0', TRUE),
(gen_random_uuid(), 'api.schema_review', 'API Schema 审查', '分析已提供的 API Schema、文档和样例。', '1.0.0', '{"type":"object"}'::jsonb, '{"type":"object"}'::jsonb, 'READ_ONLY', 'R0', TRUE),
(gen_random_uuid(), 'cloud.configuration_review', '云配置审查', '分析用户提供的云配置导出和权限描述。', '1.0.0', '{"type":"object"}'::jsonb, '{"type":"object"}'::jsonb, 'READ_ONLY', 'R0', TRUE),
(gen_random_uuid(), 'mobile.app_structure_review', '移动 APP 结构审查', '分析已上传的 APP 包结构与静态元数据。', '1.0.0', '{"type":"object"}'::jsonb, '{"type":"object"}'::jsonb, 'READ_ONLY', 'R0', TRUE),
(gen_random_uuid(), 'mini_program.surface_review', '小程序结构审查', '分析已上传的小程序包、页面与接口清单。', '1.0.0', '{"type":"object"}'::jsonb, '{"type":"object"}'::jsonb, 'READ_ONLY', 'R0', TRUE),
(gen_random_uuid(), 'llm.application_surface_review', 'LLM 应用表面审查', '分析已提供的模型应用配置、系统提示和调用路径。', '1.0.0', '{"type":"object"}'::jsonb, '{"type":"object"}'::jsonb, 'READ_ONLY', 'R0', TRUE),
(gen_random_uuid(), 'evidence.analysis', '证据分析', '对已收集 Evidence 进行结构化分析，不执行目标操作。', '1.0.0', '{"type":"object"}'::jsonb, '{"type":"object"}'::jsonb, 'READ_ONLY', 'R0', TRUE),
(gen_random_uuid(), 'coverage.review', '覆盖矩阵审查', '审查测试范围、已完成项与阻塞项。', '1.0.0', '{"type":"object"}'::jsonb, '{"type":"object"}'::jsonb, 'READ_ONLY', 'R0', TRUE),
(gen_random_uuid(), 'report.generation', '报告生成', '基于已验证数据生成报告草稿和交付物。', '1.0.0', '{"type":"object"}'::jsonb, '{"type":"object"}'::jsonb, 'READ_ONLY', 'R0', TRUE)
ON CONFLICT (capability_key) DO NOTHING;

