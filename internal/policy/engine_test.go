package policy

import (
	"testing"
	"time"
)

func baseInput() EvaluationInput {
	return EvaluationInput{
		PrincipalAuthenticated: true,
		ProjectActive:           true,
		AuthorizationActive:     true,
		CapabilityRegistered:    true,
		ToolRegistered:          true,
		BudgetAvailable:         true,
		ProjectID:               "project-1",
		AuthorizationID:         "authorization-1",
		EngagementID:            "engagement-1",
		TaskID:                  "task-1",
		CapabilityKey:           "web.http.get",
		OperationClass:          OperationReadOnly,
		RiskClass:               RiskR0,
		TargetRefs:              []string{"asset-1"},
		AuthorizedRefs:          []string{"asset-1"},
		ParametersHash:          "validated-parameters-hash",
		PolicyVersion:           "policy-test",
		EvaluatedAt:             time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
	}
}

func TestEvaluateAllowsReadOnlyAuthorizedOperation(t *testing.T) {
	t.Parallel()
	engine := NewEngine("policy-v1", nil)
	result := engine.Evaluate(baseInput())
	if result.Type != DecisionAutoAllowed {
		t.Fatalf("decision = %s, want %s (%s)", result.Type, DecisionAutoAllowed, result.ReasonCode)
	}
	if result.RequestFingerprint == "" || result.TargetFingerprint == "" {
		t.Fatal("expected stable operation and target fingerprints")
	}
}

func TestEvaluateDeniesUnauthenticatedPrincipal(t *testing.T) {
	t.Parallel()
	input := baseInput()
	input.PrincipalAuthenticated = false
	result := NewEngine("policy-v1", nil).Evaluate(input)
	if result.Type != DecisionDenied || result.ReasonCode != "PRINCIPAL_NOT_AUTHENTICATED" {
		t.Fatalf("unexpected decision: %+v", result)
	}
}

func TestEvaluateDeniesOutOfScopeTarget(t *testing.T) {
	t.Parallel()
	input := baseInput()
	input.TargetRefs = []string{"asset-1", "asset-outside"}
	result := NewEngine("policy-v1", nil).Evaluate(input)
	if result.Type != DecisionDenied || result.ReasonCode != "TARGET_OUT_OF_SCOPE" {
		t.Fatalf("unexpected decision: %+v", result)
	}
}

func TestEvaluateDeniesDoSAsUnsupportedBeforeAuthorization(t *testing.T) {
	t.Parallel()
	input := baseInput()
	input.OperationClass = OperationDenialOfService
	input.PrincipalAuthenticated = false
	result := NewEngine("policy-v1", nil).Evaluate(input)
	if result.Type != DecisionDeniedUnsupported || result.ReasonCode != "OPERATION_UNSUPPORTED" {
		t.Fatalf("unsupported operation must be rejected first: %+v", result)
	}
}

func TestEvaluateDeniesDestructiveOperation(t *testing.T) {
	t.Parallel()
	input := baseInput()
	input.OperationClass = OperationDestructive
	input.RiskClass = RiskR3
	result := NewEngine("policy-v1", nil).Evaluate(input)
	if result.Type != DecisionDenied || result.ReasonCode != "DESTRUCTIVE_OPERATION_DENIED" {
		t.Fatalf("unexpected decision: %+v", result)
	}
}

func TestEvaluateDeniesExhaustedBudget(t *testing.T) {
	t.Parallel()
	input := baseInput()
	input.BudgetAvailable = false
	result := NewEngine("policy-v1", nil).Evaluate(input)
	if result.Type != DecisionDenied || result.ReasonCode != "BUDGET_EXHAUSTED" {
		t.Fatalf("unexpected decision: %+v", result)
	}
}

func TestR2RequiresExplicitAllowlistAndApproval(t *testing.T) {
	t.Parallel()
	input := baseInput()
	input.OperationClass = OperationStateChanging
	input.RiskClass = RiskR2
	input.CapabilityKey = "test.state.change"
	engine := NewEngine("policy-v1", []string{"test.state.change"})

	pending := engine.Evaluate(input)
	if pending.Type != DecisionApprovalRequired {
		t.Fatalf("decision = %s, want approval required", pending.Type)
	}

	approval := &ApprovalSnapshot{
		Status:             ApprovalApproved,
		RequestFingerprint: pending.RequestFingerprint,
		TargetFingerprint:  pending.TargetFingerprint,
		ExpiresAt:          input.EvaluatedAt.Add(time.Minute),
	}
	input.Approval = approval
	withoutRollback := engine.Evaluate(input)
	if withoutRollback.Type != DecisionDenied || withoutRollback.ReasonCode != "R2_ROLLBACK_NOT_VERIFIED" {
		t.Fatalf("approval without rollback must be denied: %+v", withoutRollback)
	}

	approval.RollbackSnapshotRef = "rollback-snapshot-1"
	approval.RollbackSnapshotVerified = true
	allowed := engine.Evaluate(input)
	if allowed.Type != DecisionAutoAllowed {
		t.Fatalf("decision = %s, want AUTO_ALLOWED (%s)", allowed.Type, allowed.ReasonCode)
	}
}

func TestR2ApprovalCannotBeReusedForDifferentParameters(t *testing.T) {
	t.Parallel()
	input := baseInput()
	input.OperationClass = OperationStateChanging
	input.RiskClass = RiskR2
	input.CapabilityKey = "test.state.change"
	engine := NewEngine("policy-v1", []string{"test.state.change"})

	first := engine.Evaluate(input)
	input.Approval = &ApprovalSnapshot{
		Status:                   ApprovalApproved,
		RequestFingerprint:       first.RequestFingerprint,
		TargetFingerprint:        first.TargetFingerprint,
		RollbackSnapshotRef:      "rollback-snapshot-1",
		RollbackSnapshotVerified: true,
		ExpiresAt:                input.EvaluatedAt.Add(time.Minute),
	}
	input.ParametersHash = "changed-parameters-hash"

	result := engine.Evaluate(input)
	if result.Type != DecisionDenied || result.ReasonCode != "R2_APPROVAL_FINGERPRINT_MISMATCH" {
		t.Fatalf("changed operation must not reuse approval: %+v", result)
	}
}

func TestUnknownRiskFailsClosed(t *testing.T) {
	t.Parallel()
	input := baseInput()
	input.RiskClass = RiskUnknown
	result := NewEngine("policy-v1", nil).Evaluate(input)
	if result.Type != DecisionDeniedUnsupported {
		t.Fatalf("unknown risk must fail closed: %+v", result)
	}
}

func TestRequestFingerprintBindsAuthorizationAndPolicyVersion(t *testing.T) {
	t.Parallel()

	input := baseInput()
	input.AuthorizationID = "authorization-1"
	input.PolicyVersion = "policy-v1"
	first := RequestFingerprint(input)

	input.AuthorizationID = "authorization-2"
	if got := RequestFingerprint(input); got == first {
		t.Fatal("request fingerprint must change when authorization changes")
	}

	input.AuthorizationID = "authorization-1"
	input.PolicyVersion = "policy-v2"
	if got := RequestFingerprint(input); got == first {
		t.Fatal("request fingerprint must change when policy version changes")
	}
}

func TestEvaluateDeniesMissingAuthorizationIdentity(t *testing.T) {
	t.Parallel()
	input := baseInput()
	input.AuthorizationID = ""
	result := NewEngine("policy-v1", nil).Evaluate(input)
	if result.Type != DecisionDenied || result.ReasonCode != "EXECUTION_CONTEXT_INCOMPLETE" {
		t.Fatalf("missing authorization ID must be denied: %+v", result)
	}
}

