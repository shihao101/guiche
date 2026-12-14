//go:build integration

package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/dockerexec"
	"github.com/shihao101/guiche/internal/identity"
)

func assertPostgresKaliExecutionAuthorization(
	t *testing.T,
	ctx context.Context,
	pool *pgxpool.Pool,
	projectID, engagementID, authorizationID, taskID, agentRunID string,
) {
	t.Helper()

	var originalTaskTargets, originalTaskCapabilities, originalAgentCapabilities []byte
	if err := pool.QueryRow(ctx, `
		SELECT task.target_refs, task.required_capabilities, agent_run.capability_snapshot
		FROM tasks task
		JOIN agent_runs agent_run ON agent_run.task_id = task.id AND agent_run.project_id = task.project_id
		WHERE task.id = $1 AND task.project_id = $2 AND agent_run.id = $3
	`, taskID, projectID, agentRunID).Scan(
		&originalTaskTargets, &originalTaskCapabilities, &originalAgentCapabilities,
	); err != nil {
		t.Fatalf("load task and Agent Run snapshots for executor authorization test: %v", err)
	}

	const targetRef = "SUBDOMAIN:api.example.com"
	const target = "api.example.com"
	if _, err := pool.Exec(ctx, `
		UPDATE tasks
		SET target_refs = target_refs || jsonb_build_array($3::text),
		    required_capabilities = required_capabilities || jsonb_build_array($4::text)
		WHERE id = $1 AND project_id = $2
	`, taskID, projectID, targetRef, "web.tcp_service_fingerprint"); err != nil {
		t.Fatalf("add exact test target and capability to Task snapshot: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		UPDATE agent_runs
		SET capability_snapshot = capability_snapshot || jsonb_build_array($2::text)
		WHERE id = $1 AND project_id = $3
	`, agentRunID, "web.tcp_service_fingerprint", projectID); err != nil {
		t.Fatalf("add test capability to Agent Run snapshot: %v", err)
	}

	scopeID, err := identity.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	resolvedIPScopeID, err := identity.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	decisionID, err := identity.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	toolRunID, err := identity.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	excludedScopeID, err := identity.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	excludedIPScopeID, err := identity.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	var toolID, toolVersionID string
	if err := pool.QueryRow(ctx, `
		SELECT tool.id::text, version.id::text
		FROM tools tool
		JOIN tool_versions version ON version.tool_id = tool.id
		WHERE tool.tool_key = 'builtin.kali.nmap_tcp_fingerprint'
		  AND version.version = '1.0.0' AND version.status = 'ACTIVE'
	`).Scan(&toolID, &toolVersionID); err != nil {
		t.Fatalf("load fixed Kali tool registration: %v", err)
	}

	_, err = pool.Exec(ctx, `
		INSERT INTO authorization_scopes (
			id, project_id, authorization_id, target_type, target_value,
			normalized_value, scope_action
		) VALUES ($1, $2, $3, 'SUBDOMAIN', $4, $4, 'INCLUDE')
	`, scopeID, projectID, authorizationID, target)
	if err != nil {
		t.Fatalf("insert exact included host scope: %v", err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO authorization_scopes (
			id, project_id, authorization_id, target_type, target_value,
			normalized_value, scope_action
		) VALUES ($1, $2, $3, 'IP', '192.0.2.10', '192.0.2.10', 'INCLUDE')
	`, resolvedIPScopeID, projectID, authorizationID)
	if err != nil {
		t.Fatalf("insert exact resolved IPv4 include scope: %v", err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO policy_decisions (
			id, project_id, engagement_id, task_id, agent_run_id,
			capability_key, target_refs, effect_class, risk_class,
			decision, reason_code, reason, rule_version
		) VALUES (
			$1, $2, $3, $4, $5, 'web.tcp_service_fingerprint',
			jsonb_build_array($6::text), 'CONTROLLED_ACTIVE', 'R1',
			'AUTO_ALLOWED', 'R1_AUTHORIZED_TEST', 'Integration fixture decision', 'policy-test'
		)
	`, decisionID, projectID, engagementID, taskID, agentRunID, targetRef)
	if err != nil {
		t.Fatalf("persist integration R1 Policy Decision: %v", err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO tool_runs (
			id, project_id, engagement_id, task_id, agent_run_id,
			tool_id, tool_version_id, capability_key, target_refs,
			policy_decision_id, status, started_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, 'web.tcp_service_fingerprint',
			jsonb_build_array($8::text), $9, 'RUNNING', NOW()
		)
	`, toolRunID, projectID, engagementID, taskID, agentRunID,
		toolID, toolVersionID, targetRef, decisionID)
	if err != nil {
		t.Fatalf("persist active integration Tool Run: %v", err)
	}

	t.Cleanup(func() {
		cleanupCtx := context.Background()
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM tool_runs WHERE id = $1 AND project_id = $2", toolRunID, projectID)
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM policy_decisions WHERE id = $1 AND project_id = $2", decisionID, projectID)
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM authorization_scopes WHERE id = $1 AND project_id = $2", scopeID, projectID)
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM authorization_scopes WHERE id = $1 AND project_id = $2", resolvedIPScopeID, projectID)
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM authorization_scopes WHERE id = $1 AND project_id = $2", excludedScopeID, projectID)
		_, _ = pool.Exec(cleanupCtx, "DELETE FROM authorization_scopes WHERE id = $1 AND project_id = $2", excludedIPScopeID, projectID)
		_, _ = pool.Exec(cleanupCtx, "UPDATE tasks SET target_refs = $3::jsonb, required_capabilities = $4::jsonb WHERE id = $1 AND project_id = $2",
			taskID, projectID, string(originalTaskTargets), string(originalTaskCapabilities))
		_, _ = pool.Exec(cleanupCtx, "UPDATE agent_runs SET capability_snapshot = $3::jsonb WHERE id = $1 AND project_id = $2",
			agentRunID, projectID, string(originalAgentCapabilities))
	})

	authorizer, err := dockerexec.NewPostgresExecutionAuthorizer(pool)
	if err != nil {
		t.Fatalf("create PostgreSQL execution authorizer: %v", err)
	}
	input := dockerexec.ExecutionInput{
		RequestID: "11111111-1111-4111-8111-111111111111",
		ToolRunID: toolRunID,
		PolicyDecisionID: decisionID,
		TargetRef: targetRef,
		ProjectID: projectID,
		EngagementID: engagementID,
		TaskID: taskID,
		AgentRunID: agentRunID,
		ToolKey: "builtin.kali.nmap_tcp_fingerprint",
		Target: target,
		ResolvedIP: "192.0.2.10",
	}
	if err := authorizer.Authorize(ctx, input); err != nil {
		t.Fatalf("valid current Tool Run, AUTO_ALLOWED R1 decision and included host should be authorized: %v", err)
	}

	tamperedIP := input
	tamperedIP.ResolvedIP = "192.0.2.11"
	if err := authorizer.Authorize(ctx, tamperedIP); !errors.Is(err, dockerexec.ErrExecutionNotAuthorized) {
		t.Fatalf("unlisted resolved IP error = %v, want ErrExecutionNotAuthorized", err)
	}

	_, err = pool.Exec(ctx, `
		INSERT INTO authorization_scopes (
			id, project_id, authorization_id, target_type, target_value,
			normalized_value, scope_action
		) VALUES ($1, $2, $3, 'SUBDOMAIN', $4, $4, 'EXCLUDE')
	`, excludedScopeID, projectID, authorizationID, target)
	if err != nil {
		t.Fatalf("insert excluded target override: %v", err)
	}
	if err := authorizer.Authorize(ctx, input); !errors.Is(err, dockerexec.ErrExecutionNotAuthorized) {
		t.Fatalf("excluded target authorization error = %v, want ErrExecutionNotAuthorized", err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM authorization_scopes WHERE id = $1 AND project_id = $2", excludedScopeID, projectID); err != nil {
		t.Fatalf("remove temporary exclusion: %v", err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO authorization_scopes (
			id, project_id, authorization_id, target_type, target_value,
			normalized_value, scope_action
		) VALUES ($1, $2, $3, 'IP', '192.0.2.10', '192.0.2.10', 'EXCLUDE')
	`, excludedIPScopeID, projectID, authorizationID)
	if err != nil {
		t.Fatalf("insert resolved-IP exclusion: %v", err)
	}
	if err := authorizer.Authorize(ctx, input); !errors.Is(err, dockerexec.ErrExecutionNotAuthorized) {
		t.Fatalf("excluded resolved IP error = %v, want ErrExecutionNotAuthorized", err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM authorization_scopes WHERE id = $1 AND project_id = $2", excludedIPScopeID, projectID); err != nil {
		t.Fatalf("remove resolved-IP exclusion: %v", err)
	}

	if _, err := pool.Exec(ctx, "UPDATE policy_decisions SET risk_class = 'R2' WHERE id = $1 AND project_id = $2", decisionID, projectID); err != nil {
		t.Fatalf("change Policy Decision risk for negative test: %v", err)
	}
	if err := authorizer.Authorize(ctx, input); !errors.Is(err, dockerexec.ErrExecutionNotAuthorized) {
		t.Fatalf("R2 Policy Decision authorization error = %v, want ErrExecutionNotAuthorized", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE policy_decisions SET risk_class = 'R1' WHERE id = $1 AND project_id = $2", decisionID, projectID); err != nil {
		t.Fatalf("restore Policy Decision risk: %v", err)
	}

	if _, err := pool.Exec(ctx, "UPDATE tool_runs SET status = 'COMPLETED', completed_at = NOW() WHERE id = $1 AND project_id = $2", toolRunID, projectID); err != nil {
		t.Fatalf("complete Tool Run for replay test: %v", err)
	}
	if err := authorizer.Authorize(ctx, input); !errors.Is(err, dockerexec.ErrExecutionNotAuthorized) {
		t.Fatalf("completed Tool Run replay error = %v, want ErrExecutionNotAuthorized", err)
	}

	var restoredTargets, restoredTaskCapabilities, restoredAgentCapabilities []byte
	if err := pool.QueryRow(ctx, `
		SELECT task.target_refs, task.required_capabilities, agent_run.capability_snapshot
		FROM tasks task
		JOIN agent_runs agent_run ON agent_run.task_id = task.id AND agent_run.project_id = task.project_id
		WHERE task.id = $1 AND task.project_id = $2 AND agent_run.id = $3
	`, taskID, projectID, agentRunID).Scan(&restoredTargets, &restoredTaskCapabilities, &restoredAgentCapabilities); err != nil {
		t.Fatalf("verify test fixture restoration: %v", err)
	}
	if !executorAuthorizationJSONEqual(restoredTargets, originalTaskTargets) ||
		!executorAuthorizationJSONEqual(restoredTaskCapabilities, originalTaskCapabilities) ||
		!executorAuthorizationJSONEqual(restoredAgentCapabilities, originalAgentCapabilities) {
		t.Fatal("authorization integration test failed to restore Task/Agent snapshots")
	}
}

func executorAuthorizationJSONEqual(left, right []byte) bool {
	var leftValue any
	var rightValue any
	if json.Unmarshal(left, &leftValue) != nil || json.Unmarshal(right, &rightValue) != nil {
		return string(left) == string(right)
	}
	leftJSON, _ := json.Marshal(leftValue)
	rightJSON, _ := json.Marshal(rightValue)
	return string(leftJSON) == string(rightJSON)
}
