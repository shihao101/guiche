package toolgateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/evidence"
	"github.com/shihao101/guiche/internal/identity"
	"github.com/shihao101/guiche/internal/policy"
)

var (
	ErrInvalidRequest       = errors.New("tool execution request is invalid")
	ErrCapabilityNotAllowed = errors.New("capability is not allowed by this task")
	ErrTargetNotAuthorized  = errors.New("tool target is outside the active authorization scope")
	ErrBudgetExhausted      = errors.New("tool execution budget exhausted")
	ErrPolicyDenied         = errors.New("tool execution was denied by Policy Engine")
	ErrToolUnavailable      = errors.New("registered tool handler is unavailable")
)

type Service struct {
	pool     *pgxpool.Pool
	evidence *evidence.Service
	policy   *policy.Engine
	registry *Registry
	executionBudgetDefaults map[string]int64
}

type toolDefinition struct {
	CapabilityID string
	ToolID       string
	ToolKey      string
	VersionID    string
	EffectClass  string
	RiskClass    string
	MaxDuration  int
	MaxOutput    int64
}

type budgetReservation struct {
	ID     string
	TaskID string
}

func NewService(pool *pgxpool.Pool, evidenceStore *evidence.Service, engine *policy.Engine, registry *Registry) (*Service, error) {
	if pool == nil || evidenceStore == nil || engine == nil || registry == nil {
		return nil, errors.New("Tool Gateway requires PostgreSQL, Evidence Store, Policy Engine and Tool Registry")
	}
	return &Service{pool: pool, evidence: evidenceStore, policy: engine, registry: registry}, nil
}

func (s *Service) SetExecutionBudgetDefaults(defaults map[string]int64) {
	s.executionBudgetDefaults = make(map[string]int64, len(defaults))
	for key, value := range defaults {
		if value >= 0 {
			s.executionBudgetDefaults[key] = value
		}
	}
}

func (s *Service) Execute(ctx context.Context, request Request) (Result, error) {
	if err := validateRequest(request); err != nil {
		return Result{}, err
	}
	if !containsString(request.RequiredCapabilities, request.CapabilityKey) {
		return Result{}, ErrCapabilityNotAllowed
	}
	if !targetsWithinTask(request.TargetRefs, request.TaskTargetRefs) {
		return Result{}, ErrTargetNotAuthorized
	}
	if !targetsWithinAuthorization(request.TargetRefs, request.IncludedScopes, request.ExcludedScopes) {
		return Result{}, ErrTargetNotAuthorized
	}

	definition, err := s.resolveTool(ctx, request.CapabilityKey)
	if err != nil {
		return Result{}, err
	}
	handler, handlerAvailable := s.registry.Get(definition.ToolKey)
	inputSummary, _ := json.Marshal(map[string]any{
		"target_refs":    request.TargetRefs,
		"parameter_keys": sortedKeys(request.Parameters),
		"evidence_ids":   evidenceIDs(request.Evidence),
	})

	runID, err := identity.NewUUID()
	if err != nil {
		return Result{}, err
	}
	decisionID, err := identity.NewUUID()
	if err != nil {
		return Result{}, err
	}
	requestFingerprintInput, parametersHash := request, sha256.Sum256(mustJSON(request.Parameters))
	_ = requestFingerprintInput
	authActive, projectActive, principalActive, err := s.loadExecutionState(ctx, request)
	if err != nil {
		return Result{}, err
	}
	authorizedRefs := filteredAuthorizedRefs(request.IncludedScopes, request.ExcludedScopes)
	reservation, budgetErr := s.reserveToolBudget(ctx, request, runID)
	budgetAvailable := budgetErr == nil
	operation := operationFromEffect(definition.EffectClass)
	risk := riskFromValue(definition.RiskClass)
	policyInput := policy.EvaluationInput{
		PrincipalAuthenticated: principalActive,
		ProjectActive:          projectActive,
		AuthorizationActive:    authActive,
		CapabilityRegistered:   definition.CapabilityID != "",
		ToolRegistered:         definition.ToolID != "" && handlerAvailable,
		BudgetAvailable:        budgetAvailable,
		ProjectID:              request.ProjectID,
		AuthorizationID:        request.AuthorizationID,
		EngagementID:           request.EngagementID,
		TaskID:                 request.TaskID,
		AgentRunID:             request.AgentRunID,
		CapabilityKey:          request.CapabilityKey,
		OperationClass:         operation,
		RiskClass:              risk,
		TargetRefs:             request.TargetRefs,
		AuthorizedRefs:         authorizedRefs,
		ParametersHash:         hex.EncodeToString(parametersHash[:]),
		EvaluatedAt:            time.Now().UTC(),
	}
	decision := s.policy.Evaluate(policyInput)
	if err := s.persistPolicyDecision(ctx, decisionID, request, definition, decision); err != nil {
		if budgetAvailable {
			_ = s.releaseToolBudget(ctx, reservation)
		}
		return Result{}, err
	}

	toolStatus := "REQUESTED"
	if decision.Type == policy.DecisionDenied || decision.Type == policy.DecisionDeniedUnsupported ||
		decision.Type == policy.DecisionApprovalRequired {
		toolStatus = "DENIED"
	}
	if err := s.createToolRun(ctx, runID, request, definition, decisionID, inputSummary, toolStatus); err != nil {
		if budgetAvailable {
			_ = s.releaseToolBudget(ctx, reservation)
		}
		return Result{}, err
	}
	if toolStatus == "DENIED" {
		if budgetAvailable {
			_ = s.releaseToolBudget(ctx, reservation)
		}
		return Result{ToolRunID: runID, CapabilityKey: request.CapabilityKey}, fmt.Errorf("%w: %s", ErrPolicyDenied, decision.ReasonCode)
	}
	if !budgetAvailable {
		return Result{ToolRunID: runID, CapabilityKey: request.CapabilityKey}, fmt.Errorf("%w: %v", ErrBudgetExhausted, budgetErr)
	}

	maxDuration := int64(definition.MaxDuration)
	maxOutput := definition.MaxOutput
	if value, ok := s.executionBudgetDefaults["max_duration_seconds"]; ok {
		maxDuration = value
	}
	if value, ok := s.executionBudgetDefaults["max_output_bytes"]; ok {
		maxOutput = value
	}
	request.MaxDuration = durationFromSeconds(maxDuration)
	request.MaxOutputBytes = maxOutput
	runCtx := ctx
	cancel := func() {}
	if request.MaxDuration > 0 {
		runCtx, cancel = context.WithTimeout(ctx, request.MaxDuration)
	}
	defer cancel()
	started := time.Now()
	if err := s.markToolRunStarted(runCtx, runID); err != nil {
		_ = s.commitToolBudget(ctx, reservation)
		return Result{ToolRunID: runID, CapabilityKey: request.CapabilityKey}, err
	}
	request.ToolRunID = runID
	request.PolicyDecisionID = decisionID
	output, executeErr := handler.Execute(runCtx, request)
	duration := time.Since(started)
	if executeErr != nil {
		_ = s.markToolRunFailed(ctx, runID, duration, executeErr)
		_ = s.commitToolBudget(ctx, reservation)
		return Result{ToolRunID: runID, CapabilityKey: request.CapabilityKey, Duration: duration},
			fmt.Errorf("execute builtin tool %s: %w", definition.ToolKey, executeErr)
	}
	if maxOutput > 0 && int64(len(output)) > maxOutput {
		_ = s.markToolRunFailed(ctx, runID, duration, errors.New("tool output exceeded the registered byte limit"))
		_ = s.commitToolBudget(ctx, reservation)
		return Result{ToolRunID: runID, CapabilityKey: request.CapabilityKey, Duration: duration}, errors.New("tool output exceeded the registered byte limit")
	}

	title := "Tool Evidence · " + request.CapabilityKey
	evidenceRecord, err := s.evidence.Save(ctx, evidence.SaveInput{
		ProjectID: request.ProjectID, EngagementID: request.EngagementID, TaskID: request.TaskID,
		SourceType: "TOOL_OUTPUT", SourceRef: runID, Title: title,
		Summary: fmt.Sprintf("Structured output from registered Tool Gateway handler (effect=%s, risk=%s).",
			definition.EffectClass, definition.RiskClass),
		ContentType: "application/json", Content: output,
	})
	if err != nil {
		_ = s.markToolRunFailed(ctx, runID, duration, err)
		_ = s.commitToolBudget(ctx, reservation)
		return Result{ToolRunID: runID, CapabilityKey: request.CapabilityKey, Duration: duration}, err
	}
	outputHash := sha256.Sum256(output)
	if err := s.markToolRunCompleted(ctx, runID, evidenceRecord.ID, hex.EncodeToString(outputHash[:]), duration); err != nil {
		_ = s.commitToolBudget(ctx, reservation)
		return Result{ToolRunID: runID, CapabilityKey: request.CapabilityKey, EvidenceID: evidenceRecord.ID, Duration: duration}, err
	}
	if err := s.commitToolBudget(ctx, reservation); err != nil {
		return Result{ToolRunID: runID, CapabilityKey: request.CapabilityKey, EvidenceID: evidenceRecord.ID, Duration: duration}, err
	}
	return Result{
		ToolRunID: runID, CapabilityKey: request.CapabilityKey,
		EvidenceID: evidenceRecord.ID, Output: json.RawMessage(output), Duration: duration,
	}, nil
}

func validateRequest(request Request) error {
	if request.RequestID == "" || request.RuntimeRunID == "" || request.ProjectID == "" ||
		request.EngagementID == "" || request.TaskID == "" || request.AgentRunID == "" ||
		request.OwnerUserID == "" || request.AuthorizationID == "" ||
		request.CapabilityKey == "" || len(request.TargetRefs) == 0 {
		return ErrInvalidRequest
	}
	return nil
}

func (s *Service) resolveTool(ctx context.Context, capabilityKey string) (toolDefinition, error) {
	var item toolDefinition
	err := s.pool.QueryRow(ctx, `
		SELECT capability.id::text, tool.id::text, tool.tool_key, version.id::text,
		       capability.effect_class, capability.risk_class,
		       version.max_duration_seconds, version.max_output_bytes
		FROM capabilities capability
		JOIN capability_tools mapping ON mapping.capability_id = capability.id
		JOIN tool_versions version ON version.id = mapping.tool_version_id AND version.status = 'ACTIVE'
		JOIN tools tool ON tool.id = version.tool_id AND tool.enabled = TRUE
		WHERE capability.capability_key = $1 AND capability.enabled = TRUE
		ORDER BY version.created_at DESC, tool.tool_key
		LIMIT 1
	`, capabilityKey).Scan(
		&item.CapabilityID, &item.ToolID, &item.ToolKey, &item.VersionID,
		&item.EffectClass, &item.RiskClass, &item.MaxDuration, &item.MaxOutput,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return toolDefinition{}, fmt.Errorf("%w: %s", ErrToolUnavailable, capabilityKey)
	}
	if err != nil {
		return toolDefinition{}, fmt.Errorf("resolve capability tool mapping: %w", err)
	}
	return item, nil
}

func (s *Service) loadExecutionState(ctx context.Context, request Request) (bool, bool, bool, error) {
	var authorizationActive, projectActive, userActive bool
	err := s.pool.QueryRow(ctx, `
		SELECT
			EXISTS (
				SELECT 1 FROM authorizations authz
				JOIN engagements engagement ON engagement.authorization_id = authz.id
					AND engagement.project_id = authz.project_id
				JOIN runtime_runs run ON run.engagement_id = engagement.id
					AND run.project_id = engagement.project_id
				WHERE authz.id = $4 AND authz.project_id = $1
				  AND engagement.id = $2 AND run.id = $5 AND run.status = 'RUNNING'
				  AND engagement.status IN ('READY', 'RUNNING')
				  AND authz.status = 'ACTIVE'
				  AND authz.confirmed_by_user_id IS NOT NULL
				  AND authz.confirmed_at IS NOT NULL
				  AND authz.valid_from <= NOW()
				  AND (authz.valid_until IS NULL OR authz.valid_until > NOW())
			),
			EXISTS (SELECT 1 FROM projects WHERE id = $1 AND status = 'ACTIVE'),
			EXISTS (SELECT 1 FROM user_accounts WHERE id = $3 AND status = 'ACTIVE')
	`, request.ProjectID, request.EngagementID, request.OwnerUserID, request.AuthorizationID, request.RuntimeRunID).Scan(
		&authorizationActive, &projectActive, &userActive,
	)
	if err != nil {
		return false, false, false, fmt.Errorf("load trusted Tool Gateway execution state: %w", err)
	}
	return authorizationActive, projectActive, userActive, nil
}

func (s *Service) persistPolicyDecision(
	ctx context.Context,
	id string,
	request Request,
	definition toolDefinition,
	decision policy.Decision,
) error {
	targets, _ := json.Marshal(request.TargetRefs)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO policy_decisions (
			id, project_id, engagement_id, task_id, agent_run_id,
			capability_key, target_refs, effect_class, risk_class,
			decision, reason_code, reason, rule_version
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
	`, id, request.ProjectID, request.EngagementID, request.TaskID, request.AgentRunID,
		request.CapabilityKey, targets, definition.EffectClass, definition.RiskClass,
		string(decision.Type), decision.ReasonCode, decision.Reason, decision.PolicyVersion)
	if err != nil {
		return fmt.Errorf("persist Policy Engine decision: %w", err)
	}
	return nil
}

func (s *Service) createToolRun(
	ctx context.Context, toolRunID string, request Request, definition toolDefinition,
	decisionID string, inputSummary []byte, status string,
) error {
	targets, _ := json.Marshal(request.TargetRefs)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO tool_runs (
			id, project_id, engagement_id, task_id, agent_run_id, tool_id,
			tool_version_id, capability_key, target_refs, input_summary,
			policy_decision_id, status
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
	`, toolRunID, request.ProjectID, request.EngagementID, request.TaskID, request.AgentRunID,
		definition.ToolID, definition.VersionID, request.CapabilityKey, targets, inputSummary, decisionID, status)
	if err != nil {
		return fmt.Errorf("persist Tool Run record: %w", err)
	}
	return nil
}

func (s *Service) markToolRunStarted(ctx context.Context, id string) error {
	command, err := s.pool.Exec(ctx, `
		UPDATE tool_runs SET status = 'RUNNING', started_at = NOW()
		WHERE id = $1 AND status = 'REQUESTED'
	`, id)
	if err != nil || command.RowsAffected() != 1 {
		return fmt.Errorf("start Tool Run: %w", err)
	}
	return nil
}

func (s *Service) markToolRunFailed(ctx context.Context, id string, duration time.Duration, cause error) error {
	summary := cause.Error()
	
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Tool Run failure: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	command, err := tx.Exec(ctx, `
		UPDATE tool_runs
		SET status = 'FAILED', exit_code = 1, duration_ms = $2, completed_at = NOW(),
		    input_summary = input_summary || jsonb_build_object('failure_summary', $3::text)
		WHERE id = $1 AND status = 'RUNNING'
	`, id, duration.Milliseconds(), summary)
	if err != nil {
		return fmt.Errorf("mark Tool Run failed: %w", err)
	}
	if command.RowsAffected() != 1 {
		return errors.New("Tool Run failure transition lost its RUNNING row")
	}
	if err := appendToolRunActivityEventInTx(ctx, tx, id, "TOOL_RUN_FAILED", "工具执行失败。", "WARNING",
		map[string]any{"failure_summary": summary, "duration_ms": duration.Milliseconds()}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Tool Run failure: %w", err)
	}
	return nil
}

func (s *Service) markToolRunCompleted(ctx context.Context, id, evidenceID, hash string, duration time.Duration) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Tool Run completion: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	command, err := tx.Exec(ctx, `
		UPDATE tool_runs
		SET status = 'COMPLETED', exit_code = 0, output_ref = $2,
		    output_hash = $3, duration_ms = $4, completed_at = NOW()
		WHERE id = $1 AND status = 'RUNNING'
	`, id, "evidence://"+evidenceID, hash, duration.Milliseconds())
	if err != nil {
		return fmt.Errorf("complete Tool Run: %w", err)
	}
	if command.RowsAffected() != 1 {
		return errors.New("Tool Run completion transition lost its RUNNING row")
	}
	if err := appendToolRunActivityEventInTx(ctx, tx, id, "TOOL_RUN_COMPLETED", "工具执行完成并生成输出证据。", "NOTICE",
		map[string]any{"evidence_id": evidenceID, "output_hash": hash, "duration_ms": duration.Milliseconds()}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Tool Run completion: %w", err)
	}
	return nil
}

func appendToolRunActivityEventInTx(
	ctx context.Context,
	tx pgx.Tx,
	toolRunID, eventType, summary, severity string,
	detail map[string]any,
) error {
	var projectID, engagementID, taskID, agentRunID string
	if err := tx.QueryRow(ctx, `
		SELECT project_id::text, COALESCE(engagement_id::text, ''),
		       COALESCE(task_id::text, ''), COALESCE(agent_run_id::text, '')
		FROM tool_runs
		WHERE id = $1
		FOR UPDATE
	`, toolRunID).Scan(&projectID, &engagementID, &taskID, &agentRunID); err != nil {
		return fmt.Errorf("load Tool Run activity references: %w", err)
	}
	encoded, err := json.Marshal(detail)
	if err != nil {
		return fmt.Errorf("encode Tool Run activity detail: %w", err)
	}
	eventID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	outboxID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	var sequence int64
	if err := tx.QueryRow(ctx, `
		UPDATE projects
		SET event_sequence = event_sequence + 1, updated_at = NOW()
		WHERE id = $1 AND status = 'ACTIVE'
		RETURNING event_sequence
	`, projectID).Scan(&sequence); err != nil {
		return fmt.Errorf("allocate Tool Run activity sequence: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO activity_events (
			id, project_id, engagement_id, task_id, agent_run_id, tool_run_id,
			sequence_no, event_type, severity, summary, detail, occurred_at
		) VALUES ($1, $2, NULLIF($3, '')::uuid, NULLIF($4, '')::uuid,
		          NULLIF($5, '')::uuid, $6, $7, $8, $9, $10, $11, NOW())
	`, eventID, projectID, engagementID, taskID, agentRunID, toolRunID,
		sequence, eventType, severity, summary, encoded); err != nil {
		return fmt.Errorf("persist Tool Run activity event: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO event_outbox (id, project_id, event_id, status)
		VALUES ($1, $2, $3, 'PENDING')
	`, outboxID, projectID, eventID); err != nil {
		return fmt.Errorf("create Tool Run activity outbox record: %w", err)
	}
	return nil
}

func (s *Service) reserveToolBudget(ctx context.Context, request Request, toolRunID string) (budgetReservation, error) {
	reservationID, err := identity.NewUUID()
	if err != nil {
		return budgetReservation{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return budgetReservation{}, err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	// Runtime Run budgets are sparse: an omitted or zero Operator ceiling is
	// materialized as zero/unlimited on first use. ON CONFLICT preserves any
	// positive ceiling explicitly configured for this Run.
	if _, err := tx.Exec(ctx, `
		INSERT INTO runtime_budget_counters (runtime_run_id, project_id, resource_type, max_amount)
		VALUES ($1, $2, 'TOOL_CALLS', 0)
		ON CONFLICT DO NOTHING
	`, request.RuntimeRunID, request.ProjectID); err != nil {
		return budgetReservation{}, fmt.Errorf("initialize unlimited Tool-call counter: %w", err)
	}
	command, err := tx.Exec(ctx, `
		UPDATE task_budgets
		SET used_tool_calls = used_tool_calls + 1, updated_at = NOW()
		WHERE task_id = $1 AND project_id = $2 AND (max_tool_calls = 0 OR used_tool_calls < max_tool_calls)
	`, request.TaskID, request.ProjectID)
	if err != nil || command.RowsAffected() != 1 {
		return budgetReservation{}, ErrBudgetExhausted
	}
	command, err = tx.Exec(ctx, `
		UPDATE runtime_budget_counters
		SET reserved_amount = reserved_amount + 1, updated_at = NOW()
		WHERE runtime_run_id = $1 AND project_id = $2
		  AND resource_type = 'TOOL_CALLS'
		  AND (max_amount = 0 OR used_amount + reserved_amount + 1 <= max_amount)
	`, request.RuntimeRunID, request.ProjectID)
	if err != nil || command.RowsAffected() != 1 {
		_, _ = tx.Exec(ctx, "UPDATE task_budgets SET used_tool_calls = GREATEST(used_tool_calls - 1, 0) WHERE task_id = $1 AND project_id = $2", request.TaskID, request.ProjectID)
		return budgetReservation{}, ErrBudgetExhausted
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO runtime_budget_reservations (
			id, runtime_run_id, project_id, task_id, agent_run_id,
			resource_type, reserved_amount, status, idempotency_key
		) VALUES ($1, $2, $3, $4, $5, 'TOOL_CALLS', 1, 'RESERVED', $6)
	`, reservationID, request.RuntimeRunID, request.ProjectID, request.TaskID, request.AgentRunID, "tool:"+toolRunID)
	if err != nil {
		return budgetReservation{}, fmt.Errorf("persist tool call budget reservation: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return budgetReservation{}, fmt.Errorf("commit tool call budget reservation: %w", err)
	}
	return budgetReservation{ID: reservationID, TaskID: request.TaskID}, nil
}

func (s *Service) commitToolBudget(ctx context.Context, reservation budgetReservation) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var runID, resourceType, status string
	var amount int64
	err = tx.QueryRow(ctx, `
		SELECT runtime_run_id::text, resource_type, status, reserved_amount
		FROM runtime_budget_reservations WHERE id = $1 FOR UPDATE
	`, reservation.ID).Scan(&runID, &resourceType, &status, &amount)
	if err != nil {
		return err
	}
	if status == "COMMITTED" {
		return tx.Commit(ctx)
	}
	if status != "RESERVED" {
		return ErrBudgetExhausted
	}
	_, err = tx.Exec(ctx, `
		UPDATE runtime_budget_counters
		SET reserved_amount = reserved_amount - $3,
		    used_amount = used_amount + $3, updated_at = NOW()
		WHERE runtime_run_id = $1 AND resource_type = $2
		  AND reserved_amount >= $3 AND (max_amount = 0 OR used_amount + $3 <= max_amount)
	`, runID, resourceType, amount)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE runtime_budget_reservations
		SET status = 'COMMITTED', actual_amount = $2, updated_at = NOW()
		WHERE id = $1 AND status = 'RESERVED'
	`, reservation.ID, amount)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) releaseToolBudget(ctx context.Context, reservation budgetReservation) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var runID, resourceType, status string
	var amount int64
	err = tx.QueryRow(ctx, `
		SELECT runtime_run_id::text, resource_type, status, reserved_amount
		FROM runtime_budget_reservations WHERE id = $1 FOR UPDATE
	`, reservation.ID).Scan(&runID, &resourceType, &status, &amount)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if status == "RELEASED" {
		return tx.Commit(ctx)
	}
	if status != "RESERVED" {
		return ErrBudgetExhausted
	}
	_, err = tx.Exec(ctx, `
		UPDATE runtime_budget_counters SET reserved_amount = reserved_amount - $3
		WHERE runtime_run_id = $1 AND resource_type = $2 AND reserved_amount >= $3
	`, runID, resourceType, amount)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE runtime_budget_reservations SET status = 'RELEASED', updated_at = NOW() WHERE id = $1
	`, reservation.ID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE task_budgets SET used_tool_calls = GREATEST(used_tool_calls - 1, 0)
		WHERE task_id = $1
	`, reservation.TaskID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func operationFromEffect(value string) policy.OperationClass {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "READ_ONLY":
		return policy.OperationReadOnly
	case "CONTROLLED_ACTIVE":
		return policy.OperationControlled
	case "STATE_CHANGE":
		return policy.OperationStateChanging
	case "DESTRUCTIVE":
		return policy.OperationDestructive
	case "DENIAL_OF_SERVICE":
		return policy.OperationDenialOfService
	case "CREDENTIAL_ATTACK":
		return policy.OperationCredential
	case "OT_ICS":
		return policy.OperationOTICS
	default:
		return policy.OperationUnknown
	}
}

func riskFromValue(value string) policy.RiskClass {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "R0":
		return policy.RiskR0
	case "R1":
		return policy.RiskR1
	case "R2":
		return policy.RiskR2
	case "R3":
		return policy.RiskR3
	case "UNSUPPORTED":
		return policy.RiskUnsupported
	default:
		return policy.RiskUnknown
	}
}

func containsString(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func targetsWithinTask(requested, planned []string) bool {
	allowed := make(map[string]struct{}, len(planned))
	for _, target := range planned {
		allowed[strings.TrimSpace(target)] = struct{}{}
	}
	if len(allowed) == 0 {
		return false
	}
	for _, target := range requested {
		if _, ok := allowed[strings.TrimSpace(target)]; !ok {
			return false
		}
	}
	return true
}

func targetsWithinAuthorization(requested []string, included, excluded []TargetScope) bool {
	allowed := filteredAuthorizedRefs(included, excluded)
	return policyTargetsWithin(requested, allowed)
}

func filteredAuthorizedRefs(included, excluded []TargetScope) []string {
	result := make([]string, 0, len(included))
	for _, target := range included {
		blocked := false
		for _, exclusion := range excluded {
			if targetScopesOverlap(target, exclusion) {
				blocked = true
				break
			}
		}
		if !blocked {
			result = append(result, scopeReference(target))
		}
	}
	return result
}

func scopeReference(scope TargetScope) string {
	return strings.ToUpper(strings.TrimSpace(scope.TargetType)) + ":" + strings.TrimSpace(scope.NormalizedValue)
}

func policyTargetsWithin(requested, allowed []string) bool {
	set := make(map[string]struct{}, len(allowed))
	for _, item := range allowed {
		set[item] = struct{}{}
	}
	for _, target := range requested {
		if _, ok := set[strings.TrimSpace(target)]; !ok {
			return false
		}
	}
	return len(requested) > 0 && len(set) > 0
}

func targetScopesOverlap(left, right TargetScope) bool {
	leftType := strings.ToUpper(strings.TrimSpace(left.TargetType))
	rightType := strings.ToUpper(strings.TrimSpace(right.TargetType))
	leftValue := strings.ToLower(strings.TrimSpace(left.NormalizedValue))
	rightValue := strings.ToLower(strings.TrimSpace(right.NormalizedValue))

	leftDomain, rightDomain := isDomainTargetScope(leftType), isDomainTargetScope(rightType)
	leftURL, rightURL := isURLTargetScope(leftType), isURLTargetScope(rightType)
	if leftDomain && rightDomain {
		return domainContains(leftValue, rightValue) || domainContains(rightValue, leftValue)
	}
	if leftDomain && rightURL {
		parsed, err := url.Parse(rightValue)
		return err == nil && domainContains(leftValue, strings.ToLower(parsed.Hostname()))
	}
	if leftURL && rightDomain {
		parsed, err := url.Parse(leftValue)
		return err == nil && domainContains(rightValue, strings.ToLower(parsed.Hostname()))
	}
	if leftURL && rightURL {
		leftParsed, leftErr := url.Parse(leftValue)
		rightParsed, rightErr := url.Parse(rightValue)
		if leftErr != nil || rightErr != nil || leftParsed == nil || rightParsed == nil ||
			!strings.EqualFold(leftParsed.Host, rightParsed.Host) {
			return false
		}
		return authorizationPathContains(leftParsed.EscapedPath(), rightParsed.EscapedPath()) ||
			authorizationPathContains(rightParsed.EscapedPath(), leftParsed.EscapedPath())
	}
	if isIPTargetScope(leftType) && isIPTargetScope(rightType) {
		leftNetwork, leftOK := targetScopeNetwork(leftType, leftValue)
		rightNetwork, rightOK := targetScopeNetwork(rightType, rightValue)
		if !leftOK || !rightOK {
			return leftValue == rightValue
		}
		return leftNetwork.Contains(rightNetwork.IP) || rightNetwork.Contains(leftNetwork.IP)
	}
	return leftType == rightType && leftValue == rightValue
}

func isDomainTargetScope(value string) bool {
	return value == "DOMAIN" || value == "SUBDOMAIN"
}

func isURLTargetScope(value string) bool {
	return value == "URL" || value == "API_ENDPOINT"
}

func isIPTargetScope(value string) bool {
	return value == "IP" || value == "CIDR"
}

func targetScopeNetwork(scopeType, value string) (*net.IPNet, bool) {
	if scopeType == "CIDR" {
		_, network, err := net.ParseCIDR(value)
		return network, err == nil
	}
	ip := net.ParseIP(value)
	if ip == nil {
		return nil, false
	}
	bits := 128
	if ip.To4() != nil {
		bits = 32
	}
	return &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)}, true
}

func authorizationPathContains(parent, candidate string) bool {
	if parent == "" {
		parent = "/"
	}
	if candidate == "" {
		candidate = "/"
	}
	return candidate == parent || strings.HasPrefix(candidate, strings.TrimSuffix(parent, "/")+"/")
}

func domainContains(parent, candidate string) bool {
	return candidate == parent || strings.HasSuffix(candidate, "."+parent)
}

func evidenceIDs(values []evidence.Record) []string {
	result := make([]string, 0, len(values))
	for _, item := range values {
		result = append(result, item.ID)
	}
	return result
}

func sortedKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	return keys
}

func mustJSON(value any) []byte {
	raw, err := json.Marshal(value)
	if err != nil {
		return []byte("{}")
	}
	return raw
}

func durationFromSeconds(seconds int64) time.Duration {
	if seconds <= 0 {
		return 0
	}
	maxSeconds := int64((1<<63 - 1) / int64(time.Second))
	if seconds > maxSeconds {
		return time.Duration(1<<63 - 1)
	}
	return time.Duration(seconds) * time.Second
}
