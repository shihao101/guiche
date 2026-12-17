package dockerexec

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrExecutionNotAuthorized = errors.New("Kali execution is not backed by a current authorized Tool Run")

type ExecutionAuthorizer interface {
	Authorize(context.Context, ExecutionInput) error
}

type Executor interface {
	Execute(context.Context, ExecutionInput) (ExecutionResult, error)
}

type ExecutionPreparer interface {
	Prepare(context.Context, ExecutionInput) (ExecutionInput, error)
}

type AuthorizedExecutor struct {
	authorizer ExecutionAuthorizer
	executor   Executor
}

func NewAuthorizedExecutor(authorizer ExecutionAuthorizer, executor Executor) (*AuthorizedExecutor, error) {
	if authorizer == nil || executor == nil {
		return nil, errors.New("Kali execution authorizer and executor are required")
	}
	return &AuthorizedExecutor{authorizer: authorizer, executor: executor}, nil
}

func (e *AuthorizedExecutor) Execute(ctx context.Context, input ExecutionInput) (ExecutionResult, error) {
	if e == nil || e.authorizer == nil || e.executor == nil {
		return ExecutionResult{}, ErrDisabled
	}
	if preparer, ok := e.executor.(ExecutionPreparer); ok {
		prepared, err := preparer.Prepare(ctx, input)
		if err != nil {
			return ExecutionResult{}, err
		}
		input = prepared
	}
	if err := e.authorizer.Authorize(ctx, input); err != nil {
		return ExecutionResult{}, err
	}
	return e.executor.Execute(ctx, input)
}

// PostgresExecutionAuthorizer revalidates the persisted Tool Run, policy
// decision, Task, Agent Run, active authorization and exact target scope at
// the last privileged boundary, immediately before Docker is invoked.
type PostgresExecutionAuthorizer struct {
	pool *pgxpool.Pool
}

func NewPostgresExecutionAuthorizer(pool *pgxpool.Pool) (*PostgresExecutionAuthorizer, error) {
	if pool == nil {
		return nil, errors.New("PostgreSQL pool is required for Kali execution authorization")
	}
	return &PostgresExecutionAuthorizer{pool: pool}, nil
}

func (a *PostgresExecutionAuthorizer) Authorize(ctx context.Context, input ExecutionInput) error {
	if a == nil || a.pool == nil {
		return ErrExecutionNotAuthorized
	}
	if err := validatePreparedExecution(input); err != nil {
		return err
	}
	targetType, normalizedTarget, err := parseAuthorizedTargetRef(input.TargetRef, input.Target)
	if err != nil {
		return err
	}

	var allowed bool
	err = a.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM tool_runs tool_run
			JOIN policy_decisions decision
			  ON decision.id = tool_run.policy_decision_id
			 AND decision.project_id = tool_run.project_id
			 AND decision.engagement_id = tool_run.engagement_id
			 AND decision.task_id = tool_run.task_id
			 AND decision.agent_run_id = tool_run.agent_run_id
			JOIN tools registered_tool
			  ON registered_tool.id = tool_run.tool_id
			 AND registered_tool.tool_key = $11
			 AND registered_tool.enabled = TRUE
			JOIN tool_versions registered_version
			  ON registered_version.id = tool_run.tool_version_id
			 AND registered_version.tool_id = registered_tool.id
			 AND registered_version.status = 'ACTIVE'
			 AND registered_version.effect_class = 'CONTROLLED_ACTIVE'
			 AND registered_version.risk_class = $13
			JOIN tasks task
			  ON task.id = tool_run.task_id
			 AND task.project_id = tool_run.project_id
			JOIN agent_runs agent_run
			  ON agent_run.id = tool_run.agent_run_id
			 AND agent_run.project_id = tool_run.project_id
			 AND agent_run.task_id = task.id
			 AND agent_run.runtime_run_id = task.runtime_run_id
			JOIN task_leases task_lease
			  ON task_lease.task_id = task.id
			 AND task_lease.project_id = task.project_id
			 AND task_lease.agent_run_id = agent_run.id
			 AND task_lease.leased_until > NOW()
			 AND task_lease.lease_generation = task.lease_generation
			 AND agent_run.lease_generation = task_lease.lease_generation
			JOIN runtime_runs runtime_run
			  ON runtime_run.id = task.runtime_run_id
			 AND runtime_run.project_id = task.project_id
			JOIN engagements engagement
			  ON engagement.id = task.engagement_id
			 AND engagement.project_id = task.project_id
			JOIN authorizations authz
			  ON authz.id = engagement.authorization_id
			 AND authz.project_id = engagement.project_id
			JOIN projects project
			  ON project.id = task.project_id
			WHERE tool_run.id = $1
			  AND tool_run.policy_decision_id = $2
			  AND tool_run.project_id = $3
			  AND tool_run.engagement_id = $4
			  AND tool_run.task_id = $5
			  AND tool_run.agent_run_id = $6
			  AND tool_run.capability_key = $12
			  AND tool_run.status = 'RUNNING'
			  AND tool_run.target_refs = jsonb_build_array($7::text)
			  AND decision.target_refs = tool_run.target_refs
			  AND decision.capability_key = $12
			  AND decision.decision = 'AUTO_ALLOWED'
			  AND decision.effect_class = 'CONTROLLED_ACTIVE'
			  AND decision.risk_class = $13
			  AND task.status = 'RUNNING'
			  AND task.target_refs @> tool_run.target_refs
			  AND task.required_capabilities @> jsonb_build_array($12::text)
			  AND agent_run.capability_snapshot @> jsonb_build_array($12::text)
			  AND agent_run.status IN ('INITIALIZING', 'RUNNING', 'WAITING_TOOL')
			  AND runtime_run.status = 'RUNNING'
			  AND engagement.status IN ('READY', 'RUNNING')
			  AND project.status = 'ACTIVE'
			  AND authz.status = 'ACTIVE'
			  AND authz.confirmed_at IS NOT NULL
			  AND authz.confirmed_by_user_id IS NOT NULL
			  AND authz.valid_from <= NOW()
			  AND (authz.valid_until IS NULL OR authz.valid_until > NOW())
			  AND EXISTS (
				  SELECT 1
				  FROM authorization_scopes included
				  WHERE included.project_id = task.project_id
				    AND included.authorization_id = authz.id
				    AND included.scope_action = 'INCLUDE'
				    AND UPPER(included.target_type) = $8
				    AND LOWER(RTRIM(included.normalized_value, '.')) = $9
			  )
			  AND EXISTS (
				  SELECT 1
				  FROM authorization_scopes resolved_ip_scope
				  WHERE resolved_ip_scope.project_id = task.project_id
				    AND resolved_ip_scope.authorization_id = authz.id
				    AND resolved_ip_scope.scope_action = 'INCLUDE'
				    AND UPPER(resolved_ip_scope.target_type) = 'IP'
				    AND resolved_ip_scope.normalized_value = $10
			  )
			  AND NOT EXISTS (
				  SELECT 1
				  FROM authorization_scopes excluded
				  WHERE excluded.project_id = task.project_id
				    AND excluded.authorization_id = authz.id
				    AND excluded.scope_action = 'EXCLUDE'
				    AND (
						(
							UPPER(excluded.target_type) = 'IP'
							AND excluded.normalized_value = $10
						)
						OR
						(
							$8 IN ('DOMAIN', 'SUBDOMAIN')
							AND UPPER(excluded.target_type) IN ('DOMAIN', 'SUBDOMAIN')
							AND (
								$9 = LOWER(RTRIM(excluded.normalized_value, '.'))
								OR $9 LIKE '%.' || LOWER(RTRIM(excluded.normalized_value, '.'))
							)
						)
				    )
			  )
		)
	`, input.ToolRunID, input.PolicyDecisionID, input.ProjectID,
		input.EngagementID, input.TaskID, input.AgentRunID, input.TargetRef,
		targetType, normalizedTarget, input.ResolvedIP, input.ToolKey, input.CapabilityKey,
		mustKaliToolRiskClass(input)).Scan(&allowed)
	if err != nil {
		return fmt.Errorf("revalidate Kali Tool Run authorization: %w", err)
	}
	if !allowed {
		return ErrExecutionNotAuthorized
	}
	return nil
}

func mustKaliToolRiskClass(input ExecutionInput) string {
	riskClass, ok := kaliToolRiskClass(input)
	if !ok { return "" }
	return riskClass
}

func parseAuthorizedTargetRef(targetRef, target string) (string, string, error) {
	parts := strings.SplitN(strings.TrimSpace(targetRef), ":", 2)
	if len(parts) != 2 {
		return "", "", ErrInvalidExecution
	}
	targetType := strings.ToUpper(strings.TrimSpace(parts[0]))
	refValue := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(parts[1]), "."))
	normalizedTarget := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(target), "."))
	switch targetType {
	case "IP":
		ip := net.ParseIP(target)
		if ip == nil || ip.To4() == nil {
			return "", "", ErrInvalidExecution
		}
		normalizedTarget = ip.To4().String()
		refIP := net.ParseIP(refValue)
		if refIP == nil || refIP.To4() == nil || refIP.To4().String() != normalizedTarget {
			return "", "", ErrInvalidExecution
		}
		refValue = refIP.To4().String()
	case "DOMAIN", "SUBDOMAIN":
		if refValue == "" || refValue != normalizedTarget || len(refValue) > 253 ||
			strings.ContainsAny(refValue, "/?#@:") {
			return "", "", ErrInvalidExecution
		}
		for _, label := range strings.Split(refValue, ".") {
			if label == "" || len(label) > 63 || !hostLabelPattern.MatchString(label) {
				return "", "", ErrInvalidExecution
			}
		}
	default:
		return "", "", ErrInvalidExecution
	}
	return targetType, normalizedTarget, nil
}
