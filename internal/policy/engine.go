package policy

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"time"
)

type DecisionType string

const (
	DecisionAutoAllowed       DecisionType = "AUTO_ALLOWED"
	DecisionApprovalRequired DecisionType = "APPROVAL_REQUIRED"
	DecisionDenied            DecisionType = "DENIED"
	DecisionDeniedUnsupported DecisionType = "DENIED_UNSUPPORTED"
)

type RiskClass string

const (
	RiskR0          RiskClass = "R0"
	RiskR1          RiskClass = "R1"
	RiskR2          RiskClass = "R2"
	RiskR3          RiskClass = "R3"
	RiskUnsupported RiskClass = "UNSUPPORTED"
	RiskUnknown     RiskClass = "UNKNOWN"
)

type OperationClass string

const (
	OperationReadOnly       OperationClass = "READ_ONLY"
	OperationControlled     OperationClass = "CONTROLLED_ACTIVE"
	OperationStateChanging  OperationClass = "STATE_CHANGE"
	OperationDestructive    OperationClass = "DESTRUCTIVE"
	OperationDenialOfService OperationClass = "DENIAL_OF_SERVICE"
	OperationCredential     OperationClass = "CREDENTIAL_ATTACK"
	OperationOTICS           OperationClass = "OT_ICS"
	OperationUnknown         OperationClass = "UNKNOWN"
)

type ApprovalStatus string

const (
	ApprovalPending  ApprovalStatus = "PENDING"
	ApprovalApproved ApprovalStatus = "APPROVED"
	ApprovalRejected ApprovalStatus = "REJECTED"
	ApprovalExpired  ApprovalStatus = "EXPIRED"
	ApprovalRevoked  ApprovalStatus = "REVOKED"
	ApprovalConsumed ApprovalStatus = "CONSUMED"
)

// ApprovalSnapshot is populated only from a server-side approval repository.
// Model or Agent output must never be mapped directly into this structure.
type ApprovalSnapshot struct {
	Status                   ApprovalStatus
	RequestFingerprint       string
	TargetFingerprint        string
	RollbackSnapshotRef      string
	RollbackSnapshotVerified bool
	ExpiresAt                time.Time
}

// EvaluationInput must be assembled from trusted server-side repositories.
// It must not be populated from an LLM plan without independent validation.
type EvaluationInput struct {
	PrincipalAuthenticated bool
	ProjectActive           bool
	AuthorizationActive     bool
	CapabilityRegistered    bool
	ToolRegistered          bool
	BudgetAvailable         bool

	ProjectID       string
	AuthorizationID string
	EngagementID    string
	TaskID          string
	AgentRunID      string
	CapabilityKey   string
	OperationClass  OperationClass
	RiskClass       RiskClass
	TargetRefs      []string
	AuthorizedRefs  []string
	ParametersHash  string
	PolicyVersion   string
	EvaluatedAt     time.Time
	Approval        *ApprovalSnapshot
}

type Decision struct {
	Type                DecisionType
	ReasonCode          string
	Reason              string
	PolicyVersion       string
	RequestFingerprint  string
	TargetFingerprint   string
	EvaluatedAt         time.Time
	ApprovalRequired    bool
}

type Engine struct {
	policyVersion  string
	r2AllowedKeys  map[string]struct{}
}

func NewEngine(policyVersion string, r2AllowedCapabilityKeys []string) *Engine {
	allowlist := make(map[string]struct{}, len(r2AllowedCapabilityKeys))
	for _, key := range r2AllowedCapabilityKeys {
		normalized := strings.TrimSpace(key)
		if normalized != "" {
			allowlist[normalized] = struct{}{}
		}
	}
	if strings.TrimSpace(policyVersion) == "" {
		policyVersion = "policy-v1"
	}
	return &Engine{policyVersion: policyVersion, r2AllowedKeys: allowlist}
}

// Evaluate applies policy checks in deny-first order. No LLM call is made here.
func (e *Engine) Evaluate(input EvaluationInput) Decision {
	now := input.EvaluatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}

	version := input.PolicyVersion
	if strings.TrimSpace(version) == "" {
		version = e.policyVersion
	}

	input.PolicyVersion = version
	requestFingerprint := RequestFingerprint(input)
	targetFingerprint := TargetFingerprint(input.TargetRefs)
	decision := func(kind DecisionType, code, reason string, approvalRequired bool) Decision {
		return Decision{
			Type:               kind,
			ReasonCode:         code,
			Reason:             reason,
			PolicyVersion:      version,
			RequestFingerprint: requestFingerprint,
			TargetFingerprint:  targetFingerprint,
			EvaluatedAt:        now,
			ApprovalRequired:   approvalRequired,
		}
	}

	if !input.CapabilityRegistered || !input.ToolRegistered {
		return decision(DecisionDeniedUnsupported, "CAPABILITY_OR_TOOL_UNREGISTERED",
			"Capability and Tool must both be registered and enabled.", false)
	}

	switch input.OperationClass {
	case OperationDenialOfService, OperationCredential, OperationOTICS:
		return decision(DecisionDeniedUnsupported, "OPERATION_UNSUPPORTED",
			"This operation class is outside the supported V1.0 execution scope.", false)
	case OperationDestructive:
		return decision(DecisionDenied, "DESTRUCTIVE_OPERATION_DENIED",
			"Destructive or irreversible operations are denied.", false)
	case OperationUnknown:
		return decision(DecisionDeniedUnsupported, "UNKNOWN_OPERATION_CLASS",
			"Unknown operation classes are denied by default.", false)
	case OperationReadOnly, OperationControlled, OperationStateChanging:
	default:
		return decision(DecisionDeniedUnsupported, "UNKNOWN_OPERATION_CLASS",
			"Unknown operation classes are denied by default.", false)
	}

	switch input.RiskClass {
	case RiskUnsupported:
		return decision(DecisionDeniedUnsupported, "RISK_CLASS_UNSUPPORTED",
			"This risk class is not supported in V1.0.", false)
	case RiskUnknown:
		return decision(DecisionDeniedUnsupported, "RISK_CLASS_UNKNOWN",
			"Unknown risk classes are denied by default.", false)
	case RiskR3:
		return decision(DecisionDenied, "R3_OPERATION_DENIED",
			"R3 high-risk, destructive, or non-recoverable operations are denied.", false)
	case RiskR0, RiskR1, RiskR2:
	default:
		return decision(DecisionDeniedUnsupported, "RISK_CLASS_UNKNOWN",
			"Unknown risk classes are denied by default.", false)
	}

	if !input.PrincipalAuthenticated {
		return decision(DecisionDenied, "PRINCIPAL_NOT_AUTHENTICATED",
			"An authenticated principal is required.", false)
	}
	if !input.ProjectActive {
		return decision(DecisionDenied, "PROJECT_NOT_ACTIVE",
			"The project is not active.", false)
	}
	if !input.AuthorizationActive {
		return decision(DecisionDenied, "AUTHORIZATION_NOT_ACTIVE",
			"A current active authorization is required.", false)
	}
	if strings.TrimSpace(input.ProjectID) == "" ||
		strings.TrimSpace(input.AuthorizationID) == "" ||
		strings.TrimSpace(input.EngagementID) == "" ||
		strings.TrimSpace(input.TaskID) == "" {
		return decision(DecisionDenied, "EXECUTION_CONTEXT_INCOMPLETE",
			"Project, Authorization, Engagement, and Task context are required.", false)
	}
	if len(input.TargetRefs) == 0 {
		return decision(DecisionDenied, "TARGETS_REQUIRED",
			"At least one authorized target reference is required.", false)
	}
	if !targetsWithinScope(input.TargetRefs, input.AuthorizedRefs) {
		return decision(DecisionDenied, "TARGET_OUT_OF_SCOPE",
			"One or more target references are outside the active authorization scope.", false)
	}
	if !input.BudgetAvailable {
		return decision(DecisionDenied, "BUDGET_EXHAUSTED",
			"The task execution budget is unavailable or exhausted.", false)
	}

	if input.RiskClass == RiskR2 {
		return e.evaluateR2(input, now, version, requestFingerprint, targetFingerprint)
	}
	if input.OperationClass == OperationStateChanging {
		return decision(DecisionDenied, "STATE_CHANGE_REQUIRES_R2",
			"State-changing operations must use an explicitly approved R2 operation.", false)
	}
	if input.RiskClass == RiskR0 && input.OperationClass != OperationReadOnly {
		return decision(DecisionDenied, "RISK_OPERATION_MISMATCH",
			"R0 is reserved for read-only operations.", false)
	}
	return decision(DecisionAutoAllowed, "POLICY_AUTO_ALLOWED",
		"All deterministic policy checks passed.", false)
}

func (e *Engine) evaluateR2(
	input EvaluationInput,
	now time.Time,
	version string,
	requestFingerprint string,
	targetFingerprint string,
) Decision {
	makeDecision := func(kind DecisionType, code, reason string, required bool) Decision {
		return Decision{
			Type:               kind,
			ReasonCode:         code,
			Reason:             reason,
			PolicyVersion:      version,
			RequestFingerprint: requestFingerprint,
			TargetFingerprint:  targetFingerprint,
			EvaluatedAt:        now,
			ApprovalRequired:   required,
		}
	}

	if _, allowed := e.r2AllowedKeys[input.CapabilityKey]; !allowed {
		return makeDecision(DecisionDenied, "R2_OPERATION_NOT_ALLOWLISTED",
			"This R2 capability is not in the explicit operation allowlist.", false)
	}
	if input.OperationClass != OperationStateChanging {
		return makeDecision(DecisionDenied, "R2_OPERATION_CLASS_MISMATCH",
			"R2 is reserved for specifically allowlisted state-changing operations.", false)
	}
	if input.Approval == nil {
		return makeDecision(DecisionApprovalRequired, "R2_APPROVAL_REQUIRED",
			"A single-operation approval and verified rollback snapshot are required.", true)
	}

	approval := input.Approval
	if approval.Status == ApprovalPending {
		return makeDecision(DecisionApprovalRequired, "R2_APPROVAL_PENDING",
			"The single-operation approval has not been granted.", true)
	}
	if approval.Status != ApprovalApproved {
		return makeDecision(DecisionDenied, "R2_APPROVAL_NOT_VALID",
			"The approval is rejected, expired, revoked, consumed, or otherwise invalid.", false)
	}
	if approval.RequestFingerprint == "" || approval.RequestFingerprint != requestFingerprint {
		return makeDecision(DecisionDenied, "R2_APPROVAL_FINGERPRINT_MISMATCH",
			"The approval does not match the exact operation request.", false)
	}
	if approval.TargetFingerprint == "" || approval.TargetFingerprint != targetFingerprint {
		return makeDecision(DecisionDenied, "R2_APPROVAL_TARGET_MISMATCH",
			"The approval does not match the exact target set.", false)
	}
	if approval.ExpiresAt.IsZero() || !now.Before(approval.ExpiresAt) {
		return makeDecision(DecisionDenied, "R2_APPROVAL_EXPIRED",
			"The approval has expired.", false)
	}
	if strings.TrimSpace(approval.RollbackSnapshotRef) == "" || !approval.RollbackSnapshotVerified {
		return makeDecision(DecisionDenied, "R2_ROLLBACK_NOT_VERIFIED",
			"A verified temporary rollback snapshot is mandatory.", false)
	}
	return makeDecision(DecisionAutoAllowed, "R2_APPROVED_AND_VERIFIED",
		"The exact operation is allowlisted, approved, in scope, and has a verified rollback snapshot.", false)
}

func targetsWithinScope(requested, authorized []string) bool {
	allowed := make(map[string]struct{}, len(authorized))
	for _, target := range authorized {
		if value := strings.TrimSpace(target); value != "" {
			allowed[value] = struct{}{}
		}
	}
	if len(allowed) == 0 {
		return false
	}
	for _, target := range requested {
		value := strings.TrimSpace(target)
		if value == "" {
			return false
		}
		if _, ok := allowed[value]; !ok {
			return false
		}
	}
	return true
}

func TargetFingerprint(targetRefs []string) string {
	values := append([]string(nil), targetRefs...)
	for i := range values {
		values[i] = strings.TrimSpace(values[i])
	}
	sort.Strings(values)
	hash := sha256.Sum256([]byte(strings.Join(values, "\n")))
	return hex.EncodeToString(hash[:])
}

// RequestFingerprint binds an approval to the project, task, capability, risk,
// target set, and a hash of the validated tool parameters.
func RequestFingerprint(input EvaluationInput) string {
	parts := []string{
		strings.TrimSpace(input.ProjectID),
		strings.TrimSpace(input.AuthorizationID),
		strings.TrimSpace(input.PolicyVersion),
		strings.TrimSpace(input.EngagementID),
		strings.TrimSpace(input.TaskID),
		strings.TrimSpace(input.AgentRunID),
		strings.TrimSpace(input.CapabilityKey),
		string(input.OperationClass),
		string(input.RiskClass),
		strings.TrimSpace(input.ParametersHash),
		TargetFingerprint(input.TargetRefs),
	}
	hash := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(hash[:])
}
