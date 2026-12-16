package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shihao101/guiche/internal/identity"
)

// ProposeAgentDelegation validates a parent's authority, target scope, child
// Definition and remaining budget before persisting a delegation proposal.
func (r *PostgresRepository) ProposeAgentDelegation(ctx context.Context, input AgentDelegationProposal) (AgentDelegation, error) {
	if err := validateAgentDelegationProposal(input); err != nil {
		return AgentDelegation{}, err
	}
	if input.DependencyTaskIDs == nil { input.DependencyTaskIDs = []string{} }
	if input.ContextReferences == nil { input.ContextReferences = []map[string]any{} }
	capabilitiesJSON, _ := json.Marshal(input.RequiredCapabilities)
	targetsJSON, _ := json.Marshal(input.TargetRefs)
	dependenciesJSON, _ := json.Marshal(input.DependencyTaskIDs)
	contextJSON, _ := json.Marshal(input.ContextReferences)
	expectedJSON, _ := json.Marshal(input.ExpectedOutput)
	budgetJSON, _ := json.Marshal(input.ProposedBudget)
	criteriaJSON, _ := json.Marshal(input.CompletionCriteria)
	identityPayload, err := json.Marshal(input)
	if err != nil {
		return AgentDelegation{}, fmt.Errorf("encode Agent delegation identity: %w", err)
	}
	keyHash := sha256.Sum256(identityPayload)
	delegationKey := hex.EncodeToString(keyHash[:])

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return AgentDelegation{}, fmt.Errorf("begin Agent delegation proposal: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var parentStatus, taskStatus, runStatus, parentRole, domain, parentEngagementID string
	var parentCapabilitiesJSON, parentTargetsJSON []byte
	var parentStartedAt time.Time
	err = tx.QueryRow(ctx, `
		SELECT agent.status,task.status,run.status,parent_profile.name,task.domain,
		       agent.capability_snapshot,task.target_refs,COALESCE(task.engagement_id::text,''),COALESCE(agent.started_at,NOW())
		FROM agent_runs agent
		JOIN tasks task ON task.id=agent.task_id AND task.project_id=agent.project_id
		JOIN runtime_runs run ON run.id=agent.runtime_run_id AND run.project_id=agent.project_id
		JOIN agent_profiles parent_profile ON parent_profile.id=agent.agent_profile_id
		WHERE agent.id=$1 AND agent.project_id=$2 AND agent.runtime_run_id=$3
		  AND task.id=$4
		FOR UPDATE OF agent,task,run
	`, input.ParentAgentRunID, input.ProjectID, input.RuntimeRunID, input.ParentTaskID).Scan(
		&parentStatus, &taskStatus, &runStatus, &parentRole, &domain,
		&parentCapabilitiesJSON, &parentTargetsJSON, &parentEngagementID, &parentStartedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return AgentDelegation{}, ErrTaskNotFound
	}
	if err != nil {
		return AgentDelegation{}, fmt.Errorf("load Agent delegation parent: %w", err)
	}
	if parentStatus != "RUNNING" || taskStatus != "RUNNING" || runStatus != "RUNNING" {
		return AgentDelegation{}, ErrAgentMessageUnavailable
	}
	var sourceControlTurnID string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(source_control_turn_id::text, '')
		FROM runtime_runs WHERE id=$1 AND project_id=$2
	`, input.RuntimeRunID, input.ProjectID).Scan(&sourceControlTurnID); err != nil {
		return AgentDelegation{}, fmt.Errorf("load Manual Console Turn for delegation proposal: %w", err)
	}
	var parentCapabilities, parentTargets []string
	if err := json.Unmarshal(parentCapabilitiesJSON, &parentCapabilities); err != nil {
		return AgentDelegation{}, fmt.Errorf("decode parent Agent capabilities: %w", err)
	}
	if err := json.Unmarshal(parentTargetsJSON, &parentTargets); err != nil {
		return AgentDelegation{}, fmt.Errorf("decode parent Task targets: %w", err)
	}
	if !stringSubset(input.RequiredCapabilities, parentCapabilities) ||
		!stringSubset(input.TargetRefs, parentTargets) {
		return AgentDelegation{}, ErrCapabilityNotAllowed
	}

	var profileAvailable bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM agent_profiles profile
			WHERE profile.name=$1 AND profile.enabled=TRUE
			  AND profile.domain IN ($2,'GENERAL')
			  AND profile.requested_capabilities @> $3::jsonb
			  AND (profile.project_id IS NULL OR
			       (profile.project_id=$4 AND profile.created_by_run_id=$5))
		)
	`, input.ChildRole, domain, capabilitiesJSON, input.ProjectID, input.RuntimeRunID).Scan(&profileAvailable); err != nil {
		return AgentDelegation{}, fmt.Errorf("validate delegated Agent Definition: %w", err)
	}
	if !profileAvailable {
		return AgentDelegation{}, fmt.Errorf("%w: child Agent Definition is unavailable or lacks required capabilities", ErrAgentCollaborationInvalid)
	}
	if input.ChildRole == parentRole {
		return AgentDelegation{}, ErrAgentDelegationCycle
	}

	var parentDelegationID string
	var parentDepth int
	var roleCycle bool
	err = tx.QueryRow(ctx, `
		WITH RECURSIVE parent_lineage(id,resumes_agent_run_id,path) AS (
			SELECT id,resumes_agent_run_id,ARRAY[id]
			FROM agent_runs
			WHERE id=$1 AND runtime_run_id=$2 AND project_id=$3
			UNION ALL
			SELECT previous.id,previous.resumes_agent_run_id,parent_lineage.path || previous.id
			FROM agent_runs previous
			JOIN parent_lineage ON previous.id=parent_lineage.resumes_agent_run_id
			WHERE previous.runtime_run_id=$2 AND previous.project_id=$3
			  AND NOT previous.id=ANY(parent_lineage.path)
		),
		ancestry(id,parent_delegation_id,depth,child_role,path) AS (
			SELECT id,parent_delegation_id,depth,child_role,ARRAY[id]
			FROM agent_delegations
			WHERE child_agent_run_id IN (SELECT id FROM parent_lineage)
			  AND runtime_run_id=$2 AND project_id=$3
			UNION ALL
			SELECT parent.id,parent.parent_delegation_id,parent.depth,parent.child_role,child.path || parent.id
			FROM agent_delegations parent
			JOIN ancestry child ON parent.id=child.parent_delegation_id
			WHERE parent.runtime_run_id=$2 AND parent.project_id=$3
			  AND NOT parent.id=ANY(child.path)
		)
		SELECT COALESCE((SELECT id::text FROM agent_delegations
			WHERE child_agent_run_id IN (SELECT id FROM parent_lineage)
			  AND runtime_run_id=$2 AND project_id=$3
			ORDER BY created_at DESC,id DESC LIMIT 1),''),
		       COALESCE(MAX(depth),0),
		       COALESCE(BOOL_OR(child_role=$4),FALSE)
		FROM ancestry
	`, input.ParentAgentRunID, input.RuntimeRunID, input.ProjectID, input.ChildRole).Scan(
		&parentDelegationID, &parentDepth, &roleCycle,
	)
	if err != nil {
		return AgentDelegation{}, fmt.Errorf("inspect Agent delegation ancestry: %w", err)
	}
	if input.ParentDelegationID != "" && input.ParentDelegationID != parentDelegationID {
		return AgentDelegation{}, ErrAgentCollaborationInvalid
	}
	if roleCycle {
		return AgentDelegation{}, ErrAgentDelegationCycle
	}
	depth := parentDepth + 1
	if maxDepth := int(r.defaultRunBudget["AGENT_DEPTH"]); maxDepth > 0 && depth > maxDepth {
		return AgentDelegation{}, ErrAgentDelegationDepth
	}
	if input.ParentDelegationID == "" && parentDelegationID != "" {
		input.ParentDelegationID = parentDelegationID
	}
	// Replay the original reservation before validating remaining budgets.
	// Otherwise an identical retry can reject itself after consuming the last
	// concurrency slot during the first attempt.
	existing, existingErr := getAgentDelegationTx(ctx, tx, input.ProjectID, input.RuntimeRunID, input.ParentAgentRunID, delegationKey)
	if existingErr == nil {
		if err := tx.Commit(ctx); err != nil {
			return AgentDelegation{}, fmt.Errorf("commit idempotent Agent delegation replay: %w", err)
		}
		return existing, nil
	}
	if !errors.Is(existingErr, ErrTaskNotFound) {
		return AgentDelegation{}, fmt.Errorf("check idempotent Agent delegation: %w", existingErr)
	}

	var maxDuration, maxIterations, maxToolCalls, maxModelCalls int64
	var maxRetries, maxConcurrency int64
	var maxOutputBytes, maxCPUMillis, maxMemoryBytes, maxDiskBytes int64
	var usedIterations, usedToolCalls, usedModelCalls, usedOutputBytes int64
	var attemptCount int64
	err = tx.QueryRow(ctx, `
		SELECT budget.max_duration_seconds,budget.max_iterations,budget.max_tool_calls,
		       budget.max_model_calls,budget.max_retries,budget.max_concurrency,budget.max_output_bytes,
		       budget.max_cpu_millis,budget.max_memory_bytes,budget.max_disk_bytes,
		       budget.used_iterations,budget.used_tool_calls,budget.used_model_calls,
		       budget.used_output_bytes,task.attempt_count
		FROM task_budgets budget
		JOIN tasks task ON task.id=budget.task_id AND task.project_id=budget.project_id
		WHERE budget.task_id=$1 AND budget.project_id=$2
		FOR UPDATE OF budget,task
	`, input.ParentTaskID, input.ProjectID).Scan(
		&maxDuration, &maxIterations, &maxToolCalls, &maxModelCalls,
		&maxRetries, &maxConcurrency, &maxOutputBytes, &maxCPUMillis, &maxMemoryBytes, &maxDiskBytes,
		&usedIterations, &usedToolCalls, &usedModelCalls, &usedOutputBytes, &attemptCount,
	)
	if err != nil {
		return AgentDelegation{}, fmt.Errorf("load parent Task budget: %w", err)
	}
	var reservedDuration, reservedIterations, reservedToolCalls, reservedModelCalls int64
	var reservedRetries, reservedConcurrency, reservedOutputBytes int64
	var reservedCPUMillis, reservedMemoryBytes, reservedDiskBytes int64
	err = tx.QueryRow(ctx, `
		SELECT
		  COALESCE(SUM((proposed_budget->>'max_duration_seconds')::bigint),0),
		  COALESCE(SUM((proposed_budget->>'max_iterations')::bigint),0),
		  COALESCE(SUM((proposed_budget->>'max_tool_calls')::bigint),0),
		  COALESCE(SUM((proposed_budget->>'max_model_calls')::bigint),0),
		  COALESCE(SUM((proposed_budget->>'max_retries')::bigint),0),
		  COALESCE(SUM((proposed_budget->>'max_concurrency')::bigint),0),
		  COALESCE(SUM((proposed_budget->>'max_output_bytes')::bigint),0),
		  COALESCE(SUM((proposed_budget->>'max_cpu_millis')::bigint),0),
		  COALESCE(SUM((proposed_budget->>'max_memory_bytes')::bigint),0),
		  COALESCE(SUM((proposed_budget->>'max_disk_bytes')::bigint),0)
		FROM agent_delegations
		WHERE parent_agent_run_id=$1 AND project_id=$2 AND runtime_run_id=$3
		  AND status IN ('PROPOSED','ACCEPTED','QUEUED','RUNNING')
	`, input.ParentAgentRunID, input.ProjectID, input.RuntimeRunID).Scan(
		&reservedDuration, &reservedIterations, &reservedToolCalls,
		&reservedModelCalls, &reservedRetries, &reservedConcurrency, &reservedOutputBytes,
		&reservedCPUMillis, &reservedMemoryBytes, &reservedDiskBytes,
	)
	if err != nil {
		return AgentDelegation{}, fmt.Errorf("load existing child budget reservations: %w", err)
	}
	elapsedSeconds := int64(math.Max(0, time.Since(parentStartedAt).Seconds()))
	// attempt_count includes the initial execution. Only attempts after the
	// first consume the retry allowance.
	retriesUsed := int64(0)
	if attemptCount > 1 {
		retriesUsed = attemptCount - 1
	}
	remainingFor := func(maximum, used, reserved int64) int64 {
		if maximum <= 0 {
			return 0
		}
		return maximum - used - reserved
	}
	remaining := map[string]int64{
		"max_duration_seconds": remainingFor(maxDuration, elapsedSeconds, reservedDuration),
		"max_iterations": remainingFor(maxIterations, usedIterations, reservedIterations),
		"max_tool_calls": remainingFor(maxToolCalls, usedToolCalls, reservedToolCalls),
		"max_model_calls": remainingFor(maxModelCalls, usedModelCalls, reservedModelCalls),
		"max_retries": remainingFor(maxRetries, retriesUsed, reservedRetries),
		"max_concurrency": remainingFor(maxConcurrency, 0, reservedConcurrency),
		"max_output_bytes": remainingFor(maxOutputBytes, usedOutputBytes, reservedOutputBytes),
		"max_cpu_millis": remainingFor(maxCPUMillis, 0, reservedCPUMillis),
		"max_memory_bytes": remainingFor(maxMemoryBytes, 0, reservedMemoryBytes),
		"max_disk_bytes": remainingFor(maxDiskBytes, 0, reservedDiskBytes),
	}
parentMaximum := map[string]int64{
		"max_duration_seconds": maxDuration, "max_iterations": maxIterations,
		"max_tool_calls": maxToolCalls, "max_model_calls": maxModelCalls,
		"max_retries": maxRetries, "max_concurrency": maxConcurrency,
		"max_output_bytes": maxOutputBytes, "max_cpu_millis": maxCPUMillis,
		"max_memory_bytes": maxMemoryBytes, "max_disk_bytes": maxDiskBytes,
	}
	input.ProposedBudget, err = normalizeAgentDelegationBudget(input.ProposedBudget, parentMaximum, remaining)
	if err != nil {
		return AgentDelegation{}, err
	}
	budgetJSON, err = json.Marshal(input.ProposedBudget)
	if err != nil {
		return AgentDelegation{}, fmt.Errorf("encode normalized Agent delegation budget: %w", err)
	}

	if len(input.DependencyTaskIDs) > 0 {
		var dependencyCount int
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*) FROM tasks
			WHERE project_id=$1 AND runtime_run_id=$2 AND id=ANY($3::uuid[])
			  AND id<>$4
		`, input.ProjectID, input.RuntimeRunID, input.DependencyTaskIDs, input.ParentTaskID).Scan(&dependencyCount); err != nil {
			return AgentDelegation{}, fmt.Errorf("validate delegated Task dependencies: %w", err)
		}
		if dependencyCount != len(input.DependencyTaskIDs) {
			return AgentDelegation{}, ErrAgentCollaborationInvalid
		}
	}

	delegationID, err := identity.NewUUID()
	if err != nil {
		return AgentDelegation{}, err
	}
	var createdAt time.Time
	var status string
	err = tx.QueryRow(ctx, `
		INSERT INTO agent_delegations (
			id,project_id,runtime_run_id,parent_agent_run_id,parent_task_id,
			parent_delegation_id,delegation_key,child_role,depth,status,objective,
			required_capabilities,target_refs,dependency_task_ids,context_references,
			expected_output,proposed_budget,reserved_budget,completion_criteria
		) VALUES (
			$1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7,$8,$9,'PROPOSED',$10,
			$11::jsonb,$12::jsonb,$13::jsonb,$14::jsonb,$15::jsonb,$16::jsonb,
			$16::jsonb,$17::jsonb
		)
		ON CONFLICT (runtime_run_id,parent_agent_run_id,delegation_key) DO NOTHING
		RETURNING created_at,status
	`, delegationID, input.ProjectID, input.RuntimeRunID, input.ParentAgentRunID,
		input.ParentTaskID, input.ParentDelegationID, delegationKey, input.ChildRole,
		depth, input.Objective, capabilitiesJSON, targetsJSON, dependenciesJSON,
		contextJSON, expectedJSON, budgetJSON, criteriaJSON).Scan(&createdAt, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		item, loadErr := getAgentDelegationTx(ctx, tx, input.ProjectID, input.RuntimeRunID, input.ParentAgentRunID, delegationKey)
		if loadErr != nil {
			return AgentDelegation{}, loadErr
		}
		if err := tx.Commit(ctx); err != nil {
			return AgentDelegation{}, err
		}
		return item, nil
	}
	if err != nil {
		return AgentDelegation{}, fmt.Errorf("persist Agent delegation proposal: %w", err)
	}
	eventPayload := map[string]any{
		"delegation_id": delegationID,
		"parent_agent_run_id": input.ParentAgentRunID,
		"child_role": input.ChildRole,
		"depth": depth,
	}
	if err := appendRuntimeEvent(ctx, tx, input.ProjectID, parentEngagementID, input.ParentTaskID,
		"AGENT_DELEGATION_PROPOSED", "Agent 提出了一项受预算和授权范围约束的专业委派。", eventPayload); err != nil {
		return AgentDelegation{}, err
	}
	if sourceControlTurnID != "" {
		if err := appendControlTurnEventInTx(ctx, tx, sourceControlTurnID, "AGENT_DELEGATION_PROPOSED", eventPayload); err != nil {
			return AgentDelegation{}, fmt.Errorf("publish delegation proposal to Agent Console: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return AgentDelegation{}, fmt.Errorf("commit Agent delegation proposal: %w", err)
	}
	return AgentDelegation{
		ID: delegationID, ProjectID: input.ProjectID, RuntimeRunID: input.RuntimeRunID,
		ParentAgentRunID: input.ParentAgentRunID, ParentTaskID: input.ParentTaskID,
		ParentDelegationID: input.ParentDelegationID, DelegationKey: delegationKey,
		ChildRole: input.ChildRole, Depth: depth, Status: status, Objective: input.Objective,
		RequiredCapabilities: input.RequiredCapabilities, TargetRefs: input.TargetRefs,
		DependencyTaskIDs: input.DependencyTaskIDs, ContextReferences: input.ContextReferences,
		ExpectedOutput: input.ExpectedOutput, ProposedBudget: input.ProposedBudget,
		CompletionCriteria: input.CompletionCriteria, CreatedAt: createdAt.UTC().Format(time.RFC3339Nano),
	}, nil
}

// AcceptAgentDelegation materializes an accepted proposal as a child Task. The
// normal Scheduler later creates its Agent Execution and binds the parent.
func (r *PostgresRepository) AcceptAgentDelegation(ctx context.Context, projectID, runtimeRunID, delegationID string) (AgentDelegation, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return AgentDelegation{}, fmt.Errorf("begin Agent delegation acceptance: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var parentTaskID, childRole, objective string
	var targetRefsJSON, capabilitiesJSON, dependenciesJSON, expectedJSON, budgetJSON, criteriaJSON []byte
	var status string
	err = tx.QueryRow(ctx, `
		SELECT parent_task_id::text,child_role,objective,
		       target_refs,required_capabilities,dependency_task_ids,expected_output,
		       proposed_budget,completion_criteria,status
		FROM agent_delegations
		WHERE id=$1 AND project_id=$2 AND runtime_run_id=$3
		FOR UPDATE
	`, delegationID, projectID, runtimeRunID).Scan(
		&parentTaskID, &childRole, &objective,
		&targetRefsJSON, &capabilitiesJSON, &dependenciesJSON, &expectedJSON,
		&budgetJSON, &criteriaJSON, &status,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return AgentDelegation{}, ErrTaskNotFound
	}
	if err != nil {
		return AgentDelegation{}, fmt.Errorf("load Agent delegation proposal: %w", err)
	}
	if status == "ACCEPTED" || status == "QUEUED" || status == "RUNNING" {
		item, err := getAgentDelegationByIDTx(ctx, tx, projectID, runtimeRunID, delegationID)
		if err != nil { return AgentDelegation{}, err }
		if err := tx.Commit(ctx); err != nil { return AgentDelegation{}, err }
		return item, nil
	}
	if status != "PROPOSED" {
		return AgentDelegation{}, ErrAgentMessageUnavailable
	}
	var parentTaskStatus, parentAgentStatus, runStatus string
	var engagementID, commandID, planRevisionID, domain string
	var priority int
	var contextRefsJSON []byte
	err = tx.QueryRow(ctx, `
		SELECT task.status,agent.status,run.status,COALESCE(task.engagement_id::text,''),
		       COALESCE(task.command_id::text,''),COALESCE(task.plan_revision_id::text,''),
		       COALESCE(task.domain,''),task.priority,delegation.context_references
		FROM tasks task
		JOIN agent_delegations delegation ON delegation.id=$1 AND delegation.project_id=task.project_id
		JOIN agent_runs agent ON agent.id=COALESCE((
			WITH RECURSIVE parent_lineage(id,path) AS (
				SELECT delegation.parent_agent_run_id,ARRAY[delegation.parent_agent_run_id]
				UNION ALL
				SELECT resumed.id,parent_lineage.path || resumed.id
				FROM agent_runs resumed
				JOIN parent_lineage ON resumed.resumes_agent_run_id=parent_lineage.id
				WHERE resumed.task_id=task.id AND resumed.project_id=task.project_id
				  AND resumed.runtime_run_id=task.runtime_run_id
				  AND NOT resumed.id=ANY(parent_lineage.path)
			)
			SELECT candidate.id
			FROM parent_lineage
			JOIN agent_runs candidate ON candidate.id=parent_lineage.id
			WHERE candidate.status='RUNNING'
			ORDER BY candidate.created_at DESC
			LIMIT 1
		),delegation.parent_agent_run_id) AND agent.task_id=task.id AND agent.project_id=task.project_id
		JOIN runtime_runs run ON run.id=task.runtime_run_id AND run.project_id=task.project_id
		WHERE task.id=$2 AND task.project_id=$3 AND task.runtime_run_id=$4
		FOR UPDATE OF task,agent,run
	`, delegationID, parentTaskID, projectID, runtimeRunID).Scan(
		&parentTaskStatus, &parentAgentStatus, &runStatus, &engagementID,
		&commandID, &planRevisionID, &domain, &priority, &contextRefsJSON,
	)
	if err != nil {
		return AgentDelegation{}, fmt.Errorf("verify parent Agent and Task before acceptance: %w", err)
	}
	if parentTaskStatus != "RUNNING" || parentAgentStatus != "RUNNING" || runStatus != "RUNNING" {
		return AgentDelegation{}, ErrAgentMessageUnavailable
	}
	var sourceControlTurnID string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(source_control_turn_id::text, '')
		FROM runtime_runs WHERE id=$1 AND project_id=$2
	`, runtimeRunID, projectID).Scan(&sourceControlTurnID); err != nil {
		return AgentDelegation{}, fmt.Errorf("load Manual Console Turn for delegation acceptance: %w", err)
	}
	var childProfileAvailable bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM agent_profiles profile
			WHERE profile.name=$1 AND profile.enabled=TRUE
			  AND profile.domain IN ($2,'GENERAL')
			  AND profile.requested_capabilities @> $3::jsonb
			  AND (profile.project_id IS NULL OR
			       (profile.project_id=$4 AND profile.created_by_run_id=$5))
		)
	`, childRole, domain, capabilitiesJSON, projectID, runtimeRunID).Scan(&childProfileAvailable); err != nil {
		return AgentDelegation{}, err
	}
	if !childProfileAvailable {
		return AgentDelegation{}, ErrAgentCollaborationInvalid
	}
	childTaskID, err := identity.NewUUID()
	if err != nil {
		return AgentDelegation{}, err
	}
	childPlan, err := json.Marshal(map[string]any{
		"delegation_id": delegationID,
		"parent_task_id": parentTaskID,
		"expected_output": json.RawMessage(expectedJSON),
		"context_references": json.RawMessage(contextRefsJSON),
	})
	if err != nil {
		return AgentDelegation{}, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO tasks (
			id,project_id,engagement_id,command_id,parent_task_id,task_type,
			title,description,status,priority,plan,created_by,runtime_run_id,
			plan_revision_id,domain,suggested_agent_role,target_refs,
			required_capabilities,completion_criteria
		) VALUES (
			$1,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7,$8,'READY',$9,$10::jsonb,
			'AGENT_DELEGATION',$11,NULLIF($12,'')::uuid,$13,$14,$15::jsonb,$16::jsonb,$17::jsonb
		)
	`, childTaskID, projectID, engagementID, commandID, parentTaskID, "AGENT_DELEGATION",
		"Delegated: "+childRole, objective, priority, childPlan, runtimeRunID, planRevisionID,
		domain, childRole, targetRefsJSON, capabilitiesJSON, criteriaJSON)
	if err != nil {
		return AgentDelegation{}, fmt.Errorf("create delegated child Task: %w", err)
	}
	budgetCommand, err := tx.Exec(ctx, `
		INSERT INTO task_budgets (
			task_id,project_id,max_duration_seconds,max_iterations,max_tool_calls,
			max_model_calls,max_retries,max_concurrency,max_output_bytes,
			max_cpu_millis,max_memory_bytes,max_disk_bytes
		)
		SELECT $1,$2,
		       (delegation.proposed_budget->>'max_duration_seconds')::integer,
		       (delegation.proposed_budget->>'max_iterations')::integer,
		       (delegation.proposed_budget->>'max_tool_calls')::integer,
		       (delegation.proposed_budget->>'max_model_calls')::integer,
		       (delegation.proposed_budget->>'max_retries')::integer,
		       (delegation.proposed_budget->>'max_concurrency')::integer,
		       (delegation.proposed_budget->>'max_output_bytes')::bigint,
		       (delegation.proposed_budget->>'max_cpu_millis')::bigint,
		       (delegation.proposed_budget->>'max_memory_bytes')::bigint,
		       (delegation.proposed_budget->>'max_disk_bytes')::bigint
		FROM agent_delegations delegation
		JOIN task_budgets parent_budget ON parent_budget.task_id=delegation.parent_task_id
			AND parent_budget.project_id=delegation.project_id
		WHERE delegation.id=$3 AND delegation.project_id=$2
	`, childTaskID, projectID, delegationID)
	if err != nil {
		return AgentDelegation{}, fmt.Errorf("create delegated child Task budget: %w", err)
	}
	if budgetCommand.RowsAffected() != 1 {
		return AgentDelegation{}, ErrAgentDelegationBudget
	}
	if len(dependenciesJSON) > 2 && string(dependenciesJSON) != "[]" {
		_, err = tx.Exec(ctx, `
			INSERT INTO task_dependencies (project_id,task_id,depends_on_task_id,dependency_type)
			SELECT $1,$2,dependency.value::uuid,'REQUIRES_COMPLETION'
			FROM jsonb_array_elements_text($3::jsonb) AS dependency(value)
		`, projectID, childTaskID, dependenciesJSON)
		if err != nil {
			return AgentDelegation{}, fmt.Errorf("create delegated Task dependencies: %w", err)
		}
	}
	_, err = tx.Exec(ctx, `
		UPDATE agent_delegations
		SET status='ACCEPTED',child_task_id=$1,accepted_at=NOW(),reserved_budget=proposed_budget
		WHERE id=$2 AND project_id=$3 AND status='PROPOSED'
	`, childTaskID, delegationID, projectID)
	if err != nil {
		return AgentDelegation{}, fmt.Errorf("accept Agent delegation: %w", err)
	}
	eventPayload := map[string]any{
		"delegation_id": delegationID,
		"child_task_id": childTaskID,
		"child_role": childRole,
	}
	if err := appendRuntimeEvent(ctx, tx, projectID, engagementID, parentTaskID,
		"AGENT_DELEGATION_ACCEPTED", "Agent 委派已通过校验并创建子 Task。", eventPayload); err != nil {
		return AgentDelegation{}, err
	}
	if sourceControlTurnID != "" {
		if err := appendControlTurnEventInTx(ctx, tx, sourceControlTurnID, "AGENT_DELEGATION_ACCEPTED", eventPayload); err != nil {
			return AgentDelegation{}, fmt.Errorf("publish delegation acceptance to Agent Console: %w", err)
		}
	}
	item, err := getAgentDelegationByIDTx(ctx, tx, projectID, runtimeRunID, delegationID)
	if err != nil {
		return AgentDelegation{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return AgentDelegation{}, fmt.Errorf("commit Agent delegation acceptance: %w", err)
	}
	return item, nil
}

// RejectAgentDelegation closes a proposal without creating a child Task.
func (r *PostgresRepository) RejectAgentDelegation(ctx context.Context, projectID, runtimeRunID, delegationID, reason string) error {
	if projectID == "" || runtimeRunID == "" || delegationID == "" || len(reason) == 0 || len(reason) > 1200 {
		return ErrAgentCollaborationInvalid
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Agent delegation rejection: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var engagementID, sourceControlTurnID string
	if err := tx.QueryRow(ctx, `
		SELECT engagement_id::text,COALESCE(source_control_turn_id::text,'')
		FROM runtime_runs
		WHERE id=$1 AND project_id=$2
		FOR UPDATE
	`, runtimeRunID, projectID).Scan(&engagementID, &sourceControlTurnID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrTaskNotFound
		}
		return fmt.Errorf("load Runtime Run for delegation rejection: %w", err)
	}

	var parentTaskID, childRole string
	command, err := tx.Exec(ctx, `
		UPDATE agent_delegations
		SET status='REJECTED',error_code='DELEGATION_REJECTED',
		    error_summary=$4,completed_at=NOW(),reserved_budget='{}'::jsonb
		WHERE id=$1 AND project_id=$2 AND runtime_run_id=$3 AND status='PROPOSED'
	`, delegationID, projectID, runtimeRunID, safeSummary(reason))
	if err != nil {
		return fmt.Errorf("reject Agent delegation: %w", err)
	}
	if command.RowsAffected() != 1 {
		return ErrAgentMessageUnavailable
	}
	if err := tx.QueryRow(ctx, `
		SELECT parent_task_id::text,child_role
		FROM agent_delegations
		WHERE id=$1 AND project_id=$2 AND runtime_run_id=$3
	`, delegationID, projectID, runtimeRunID).Scan(&parentTaskID, &childRole); err != nil {
		return fmt.Errorf("load rejected Agent delegation context: %w", err)
	}
	eventPayload := map[string]any{
		"delegation_id": delegationID,
		"parent_task_id": parentTaskID,
		"child_role": childRole,
		"reason": safeSummary(reason),
	}
	if err := appendRuntimeEvent(ctx, tx, projectID, engagementID, parentTaskID,
		"AGENT_DELEGATION_REJECTED", "父 Agent 或策略决策拒绝了该专家委派提案。", eventPayload); err != nil {
		return err
	}
	if sourceControlTurnID != "" {
		if err := appendControlTurnEventInTx(ctx, tx, sourceControlTurnID,
			"AGENT_DELEGATION_REJECTED", eventPayload); err != nil {
			return fmt.Errorf("publish delegation rejection to Agent Console: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Agent delegation rejection: %w", err)
	}
	return nil
}

// CancelAgentDelegation atomically cancels a delegated child Task and all
// active descendants, releases their concurrency reservations and closes their
// mailboxes. Repeated cancellation is idempotent.
func (r *PostgresRepository) CancelAgentDelegation(ctx context.Context, projectID, runtimeRunID, delegationID, reason string) error {
	if projectID == "" || runtimeRunID == "" || delegationID == "" || len(reason) == 0 || len(reason) > 1200 {
		return ErrAgentCollaborationInvalid
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil { return fmt.Errorf("begin Agent delegation cancellation: %w", err) }
	defer func() { _ = tx.Rollback(context.Background()) }()

	var sourceControlTurnID string
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(source_control_turn_id::text, '')
		FROM runtime_runs
		WHERE id=$1 AND project_id=$2
		FOR UPDATE
	`, runtimeRunID, projectID).Scan(&sourceControlTurnID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) { return ErrTaskNotFound }
		return fmt.Errorf("load Runtime Run for delegation cancellation: %w", err)
	}

	var rootStatus string
	if err := tx.QueryRow(ctx, `
		SELECT status FROM agent_delegations
		WHERE id=$1 AND project_id=$2 AND runtime_run_id=$3 FOR UPDATE
	`, delegationID, projectID, runtimeRunID).Scan(&rootStatus); err != nil {
		if errors.Is(err, pgx.ErrNoRows) { return ErrTaskNotFound }
		return fmt.Errorf("lock Agent delegation for cancellation: %w", err)
	}
	if rootStatus == "CANCELLED" {
		// The cancellation transaction updates the full descendant tree and
		// publishes its events atomically. A replay after commit must not
		// append a second cancellation event or rewrite terminal descendants.
		return nil
	}
	if rootStatus == "COMPLETED" || rootStatus == "FAILED" || rootStatus == "BLOCKED" || rootStatus == "REJECTED" {
		return ErrAgentMessageUnavailable
	}

	type delegationNode struct { id, status, taskID string }
	nodes := make([]delegationNode,0)
	rows, err := tx.Query(ctx, `
		WITH RECURSIVE descendants(id,parent_delegation_id,depth,path) AS (
			SELECT id,parent_delegation_id,depth,ARRAY[id] FROM agent_delegations
			WHERE id=$1 AND project_id=$2 AND runtime_run_id=$3
			UNION ALL
			SELECT child.id,child.parent_delegation_id,child.depth,parent.path || child.id
			FROM agent_delegations child
			JOIN descendants parent ON child.parent_delegation_id=parent.id
			WHERE child.project_id=$2 AND child.runtime_run_id=$3
			  AND NOT child.id=ANY(parent.path)
		)
		SELECT delegation.id::text,delegation.status,COALESCE(delegation.child_task_id::text,'')
		FROM agent_delegations delegation
		JOIN descendants ON descendants.id=delegation.id
		ORDER BY descendants.depth DESC,delegation.id
		FOR UPDATE OF delegation
	`, delegationID, projectID, runtimeRunID)
	if err != nil { return fmt.Errorf("lock descendant Agent delegations: %w",err) }
	activeTaskIDs := make([]string,0)
	activeDelegationIDs := make([]string,0)
	for rows.Next() {
		var node delegationNode
		if err := rows.Scan(&node.id,&node.status,&node.taskID); err != nil { rows.Close(); return err }
		nodes=append(nodes,node)
		if node.status=="PROPOSED" || node.status=="ACCEPTED" || node.status=="QUEUED" || node.status=="RUNNING" {
			activeDelegationIDs=append(activeDelegationIDs,node.id)
			if node.taskID!="" { activeTaskIDs=append(activeTaskIDs,node.taskID) }
		}
	}
	if err := rows.Err(); err != nil { rows.Close(); return err }
	rows.Close()
	if rootStatus == "CANCELLED" && len(activeTaskIDs) == 0 && len(activeDelegationIDs) == 0 {
		return tx.Commit(ctx)
	}

	var engagementID string
	if len(activeTaskIDs)>0 {
		_ = tx.QueryRow(ctx,`SELECT COALESCE(engagement_id::text,'') FROM tasks WHERE id=ANY($1::uuid[]) AND project_id=$2 LIMIT 1`,activeTaskIDs,projectID).Scan(&engagementID)
		agentRows, err := tx.Query(ctx,`
			SELECT id::text FROM agent_runs
			WHERE task_id=ANY($1::uuid[]) AND project_id=$2 AND runtime_run_id=$3
			  AND status NOT IN ('COMPLETED','FAILED','CANCELLED','QUARANTINED','TIMED_OUT')
			FOR UPDATE
		`,activeTaskIDs,projectID,runtimeRunID)
		if err != nil { return fmt.Errorf("lock delegated descendant Agent Runs: %w",err) }
		agentRunIDs:=make([]string,0)
		for agentRows.Next() { var id string; if err:=agentRows.Scan(&id); err!=nil { agentRows.Close(); return err }; agentRunIDs=append(agentRunIDs,id) }
		if err:=agentRows.Err(); err!=nil { agentRows.Close(); return err }
		agentRows.Close()
		for _, agentRunID := range agentRunIDs {
			if err:=releaseAgentConcurrencyInTx(ctx,tx,runtimeRunID,projectID,agentRunID); err!=nil { return err }
		}
		if _,err:=tx.Exec(ctx,`
			UPDATE agent_runs SET status='CANCELLED',error_code='DELEGATION_CANCELLED',
			    error_summary=$4,completed_at=NOW()
			WHERE task_id=ANY($1::uuid[]) AND project_id=$2 AND runtime_run_id=$3
			  AND status NOT IN ('COMPLETED','FAILED','CANCELLED','QUARANTINED','TIMED_OUT')
		`,activeTaskIDs,projectID,runtimeRunID,reason); err!=nil {
			return fmt.Errorf("cancel delegated descendant Agent Runs: %w",err)
		}
		if _,err:=tx.Exec(ctx,`
			UPDATE control_agent_dispatches dispatch
			SET status='CANCELLED',completed_at=COALESCE(dispatch.completed_at,NOW())
			FROM agent_runs agent
			WHERE dispatch.agent_execution_id=agent.id
			  AND dispatch.project_id=agent.project_id
			  AND agent.task_id=ANY($1::uuid[])
			  AND agent.project_id=$2 AND agent.runtime_run_id=$3
			  AND dispatch.status IN ('CREATED','QUEUED','RUNNING')
		`,activeTaskIDs,projectID,runtimeRunID);err!=nil {
			return fmt.Errorf("cancel delegated descendant Control Agent Dispatches: %w",err)
		}
		if _,err:=tx.Exec(ctx,`
			UPDATE tasks SET status='CANCELLED',
			    result_summary=jsonb_build_object('error_code','DELEGATION_CANCELLED','summary',$3::text),
			    completed_at=NOW(),updated_at=NOW()
			WHERE id=ANY($1::uuid[]) AND project_id=$2
			  AND status NOT IN ('COMPLETED','FAILED','CANCELLED')
		`,activeTaskIDs,projectID,reason); err!=nil {
			return fmt.Errorf("cancel delegated descendant Tasks: %w",err)
		}
		if _,err:=tx.Exec(ctx,`DELETE FROM task_leases WHERE task_id=ANY($1::uuid[]) AND project_id=$2`,activeTaskIDs,projectID); err!=nil {
			return fmt.Errorf("remove delegated descendant Task leases: %w",err)
		}
		if _,err:=tx.Exec(ctx,`
			UPDATE agent_messages SET status='EXPIRED',lease_owner=NULL,lease_until=NULL,
			    last_error_code='DELEGATION_CANCELLED',
			    last_error_summary='The delegated Agent Execution was cancelled.'
			WHERE project_id=$1 AND runtime_run_id=$2 AND status IN ('PENDING','PROCESSING')
			  AND (sender_agent_run_id IN (SELECT id FROM agent_runs WHERE task_id=ANY($3::uuid[]) AND project_id=$1)
			       OR receiver_agent_run_id IN (SELECT id FROM agent_runs WHERE task_id=ANY($3::uuid[]) AND project_id=$1))
		`,projectID,runtimeRunID,activeTaskIDs); err!=nil {
			return fmt.Errorf("expire cancelled descendant Agent messages: %w",err)
		}
	}
	if len(activeDelegationIDs)>0 {
		if _,err:=tx.Exec(ctx,`
			UPDATE agent_delegations AS delegation
			SET status='CANCELLED',
			    result_summary=jsonb_build_object(
			        'status','CANCELLED','summary',$4::text,
			        'evidence_ids',COALESCE((
			            SELECT jsonb_agg(child_evidence.id)
			            FROM (
			                SELECT evidence_record.id::text AS id
			                FROM evidence evidence_record
			                WHERE evidence_record.project_id=delegation.project_id
			                  AND evidence_record.task_id=delegation.child_task_id
			                ORDER BY evidence_record.collected_at,evidence_record.id
			            ) child_evidence
			        ),'[]'::jsonb)
			    ),
			    error_code='DELEGATION_CANCELLED',error_summary=$4,
			    completed_at=NOW(),reserved_budget='{}'::jsonb
			WHERE delegation.id=ANY($1::uuid[]) AND delegation.project_id=$2 AND delegation.runtime_run_id=$3
			  AND delegation.status IN ('PROPOSED','ACCEPTED','QUEUED','RUNNING')
		`,activeDelegationIDs,projectID,runtimeRunID,reason);err!=nil {
			return fmt.Errorf("persist descendant Agent delegation cancellations: %w",err)
		}
	}
	rootTaskID:=""
	for _,node:=range nodes { if node.id==delegationID { rootTaskID=node.taskID; break } }
	eventPayload := map[string]any{
		"delegation_id": delegationID,
		"cancelled_delegation_count": len(activeDelegationIDs),
		"cancelled_task_count": len(activeTaskIDs),
		"reason": safeSummary(reason),
	}
	if err:=appendRuntimeEvent(ctx,tx,projectID,engagementID,rootTaskID,
		"AGENT_DELEGATION_CANCELLED","Agent 专家委派及其未完成的子执行树已取消。",eventPayload);err!=nil { return err }
	if sourceControlTurnID != "" {
		if err := appendControlTurnEventInTx(ctx, tx, sourceControlTurnID,
			"AGENT_DELEGATION_CANCELLED", eventPayload); err != nil {
			return fmt.Errorf("publish delegation cancellation to Agent Console: %w", err)
		}
	}
	if err:=tx.Commit(ctx);err!=nil { return fmt.Errorf("commit Agent delegation cancellation: %w",err) }
	return nil
}

// CompleteAgentDelegation records a child Agent's terminal outcome.
func (r *PostgresRepository) CompleteAgentDelegation(ctx context.Context, projectID, runtimeRunID, childTaskID, status, summary string) error {
	if projectID == "" || runtimeRunID == "" || childTaskID == "" ||
		(status != "COMPLETED" && status != "FAILED" && status != "CANCELLED") ||
		len(summary) > 4000 {
		return ErrAgentCollaborationInvalid
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin Agent delegation completion: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var engagementID, sourceControlTurnID string
	if err := tx.QueryRow(ctx, `
		SELECT engagement_id::text,COALESCE(source_control_turn_id::text,'')
		FROM runtime_runs
		WHERE id=$1 AND project_id=$2
		FOR UPDATE
	`, runtimeRunID, projectID).Scan(&engagementID, &sourceControlTurnID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrTaskNotFound
		}
		return fmt.Errorf("load Runtime Run for delegation completion: %w", err)
	}

	var delegationID, parentTaskID, childRole, currentStatus string
	err = tx.QueryRow(ctx, `
		SELECT id::text,parent_task_id::text,child_role,status
		FROM agent_delegations
		WHERE project_id=$1 AND runtime_run_id=$2 AND child_task_id=$3
		FOR UPDATE
	`, projectID, runtimeRunID, childTaskID).Scan(&delegationID, &parentTaskID, &childRole, &currentStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrAgentMessageUnavailable
	}
	if err != nil {
		return fmt.Errorf("lock Agent delegation completion: %w", err)
	}
	if currentStatus == status {
		return tx.Commit(ctx)
	}
	if currentStatus != "ACCEPTED" && currentStatus != "QUEUED" && currentStatus != "RUNNING" {
		return ErrAgentMessageUnavailable
	}
	if _, err := tx.Exec(ctx, `
		UPDATE agent_delegations
		SET status=$1,
		    result_summary=jsonb_build_object(
		        'status',$1::text,'summary',$2::text,
		        'evidence_ids',COALESCE((
		            SELECT jsonb_agg(child_evidence.id)
		            FROM (
		                SELECT evidence_record.id::text AS id
		                FROM evidence evidence_record
		                WHERE evidence_record.project_id=$3
		                  AND evidence_record.task_id=$4
		                ORDER BY evidence_record.collected_at,evidence_record.id
		            ) child_evidence
		        ),'[]'::jsonb)
		    ),
		    completed_at=NOW(),reserved_budget='{}'::jsonb
		WHERE id=$5 AND project_id=$3 AND runtime_run_id=$6
	`, status, safeSummary(summary), projectID, childTaskID, delegationID, runtimeRunID); err != nil {
		return fmt.Errorf("persist Agent delegation completion: %w", err)
	}
	eventType := "AGENT_DELEGATION_" + status
	eventPayload := map[string]any{
		"delegation_id": delegationID,
		"child_task_id": childTaskID,
		"parent_task_id": parentTaskID,
		"child_role": childRole,
		"status": status,
		"summary": safeSummary(summary),
	}
	if err := appendRuntimeEvent(ctx, tx, projectID, engagementID, parentTaskID,
		eventType, "专家 Agent 委派已结束："+safeSummary(summary), eventPayload); err != nil {
		return err
	}
	if sourceControlTurnID != "" {
		if err := appendControlTurnEventInTx(ctx, tx, sourceControlTurnID, eventType, eventPayload); err != nil {
			return fmt.Errorf("publish Agent delegation completion to Console: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit Agent delegation completion: %w", err)
	}
	return nil
}

func getAgentDelegationTx(ctx context.Context, tx pgx.Tx, projectID, runtimeRunID, parentAgentRunID, key string) (AgentDelegation, error) {
	return scanAgentDelegation(tx.QueryRow(ctx, agentDelegationSelect+`
		WHERE project_id=$1 AND runtime_run_id=$2 AND parent_agent_run_id=$3 AND delegation_key=$4
	`, projectID, runtimeRunID, parentAgentRunID, key))
}

func getAgentDelegationByIDTx(ctx context.Context, tx pgx.Tx, projectID, runtimeRunID, id string) (AgentDelegation, error) {
	return scanAgentDelegation(tx.QueryRow(ctx, agentDelegationSelect+`
		WHERE project_id=$1 AND runtime_run_id=$2 AND id=$3
	`, projectID, runtimeRunID, id))
}

const agentDelegationSelect = `
	SELECT id::text,project_id::text,runtime_run_id::text,parent_agent_run_id::text,
	       COALESCE(child_agent_run_id::text,''),parent_task_id::text,
	       COALESCE(child_task_id::text,''),COALESCE(parent_delegation_id::text,''),
	       delegation_key,child_role,depth,status,objective,required_capabilities,
	       target_refs,dependency_task_ids,context_references,expected_output,
	       proposed_budget,result_summary,completion_criteria,created_at,
	       accepted_at,completed_at
	FROM agent_delegations
`

func scanAgentDelegation(row pgx.Row) (AgentDelegation, error) {
	var item AgentDelegation
	var capabilities, targets, dependencies, contextRefs, expected, budget, result, criteria []byte
	var createdAt time.Time
	var acceptedAt, completedAt *time.Time
	err := row.Scan(
		&item.ID,&item.ProjectID,&item.RuntimeRunID,&item.ParentAgentRunID,
		&item.ChildAgentRunID,&item.ParentTaskID,&item.ChildTaskID,&item.ParentDelegationID,
		&item.DelegationKey,&item.ChildRole,&item.Depth,&item.Status,&item.Objective,
		&capabilities,&targets,&dependencies,&contextRefs,&expected,&budget,&result,&criteria,
		&createdAt,&acceptedAt,&completedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return AgentDelegation{}, ErrTaskNotFound
	}
	if err != nil {
		return AgentDelegation{}, fmt.Errorf("scan Agent delegation: %w", err)
	}
	if err := json.Unmarshal(capabilities, &item.RequiredCapabilities); err != nil { return AgentDelegation{}, err }
	if err := json.Unmarshal(targets, &item.TargetRefs); err != nil { return AgentDelegation{}, err }
	if err := json.Unmarshal(dependencies, &item.DependencyTaskIDs); err != nil { return AgentDelegation{}, err }
	if err := json.Unmarshal(contextRefs, &item.ContextReferences); err != nil { return AgentDelegation{}, err }
	if err := json.Unmarshal(expected, &item.ExpectedOutput); err != nil { return AgentDelegation{}, err }
	if err := json.Unmarshal(budget, &item.ProposedBudget); err != nil { return AgentDelegation{}, err }
	if err := json.Unmarshal(result, &item.ResultSummary); err != nil { return AgentDelegation{}, err }
	if err := json.Unmarshal(criteria, &item.CompletionCriteria); err != nil { return AgentDelegation{}, err }
	item.CreatedAt = createdAt.UTC().Format(time.RFC3339Nano)
	if acceptedAt != nil { item.AcceptedAt = acceptedAt.UTC().Format(time.RFC3339Nano) }
	if completedAt != nil { item.CompletedAt = completedAt.UTC().Format(time.RFC3339Nano) }
	return item, nil
}

func stringSubset(requested, allowed []string) bool {
	allowedSet := make(map[string]struct{}, len(allowed))
	for _, value := range allowed { allowedSet[value] = struct{}{} }
	for _, value := range requested {
		if _, ok := allowedSet[value]; !ok { return false }
	}
	return true
}

