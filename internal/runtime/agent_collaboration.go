package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var (
	ErrAgentCollaborationInvalid = errors.New("Agent collaboration request is invalid")
	ErrAgentDelegationDepth = errors.New("Agent delegation depth limit exceeded")
	ErrAgentDelegationCycle = errors.New("Agent delegation cycle detected")
	ErrAgentDelegationBudget = errors.New("Agent delegation budget exceeded")
	ErrAgentMessageUnavailable = errors.New("Agent message is unavailable")
	ErrAgentCheckpointInvalid = errors.New("Agent checkpoint is invalid")
	ErrAgentDelegationPending = errors.New("Agent has non-terminal child delegations")
	ErrAgentInboxPending = errors.New("Agent inbox still has unprocessed messages")
)

type AgentMessageType string

const (
	AgentMessageTaskRequest AgentMessageType = "TASK_REQUEST"
	AgentMessageTaskAccepted AgentMessageType = "TASK_ACCEPTED"
	AgentMessageProgressUpdate AgentMessageType = "PROGRESS_UPDATE"
	AgentMessageResultReady AgentMessageType = "RESULT_READY"
	AgentMessageEvidenceReference AgentMessageType = "EVIDENCE_REFERENCE"
	AgentMessageBlockedNotice AgentMessageType = "BLOCKED_NOTICE"
	AgentMessageClarificationRequest AgentMessageType = "CLARIFICATION_REQUEST"
	AgentMessageHandoffRequest AgentMessageType = "HANDOFF_REQUEST"
	AgentMessageHandoffAccepted AgentMessageType = "HANDOFF_ACCEPTED"
	AgentMessageReviewRequest AgentMessageType = "REVIEW_REQUEST"
	AgentMessageReviewResult AgentMessageType = "REVIEW_RESULT"
	AgentMessageCancelNotice AgentMessageType = "CANCEL_NOTICE"
	AgentMessageErrorNotice AgentMessageType = "ERROR_NOTICE"
)

type AgentRelatedRun struct {
	AgentRunID string `json:"agent_run_id"`
	Role string `json:"role"`
	TaskTitle string `json:"task_title"`
	Status string `json:"status"`
}

type AgentMessageInput struct {
	ProjectID string
	RuntimeRunID string
	SenderAgentRunID string
	ReceiverAgentRunID string
	DelegationID string
	MessageType AgentMessageType
	CorrelationID string
	ContentSchema string
	Content json.RawMessage
	TrustClassification json.RawMessage
	IdempotencyKey string
	ExpiresInSeconds int
}

type AgentMessage struct {
	ID string `json:"id"`
	ProjectID string `json:"project_id"`
	RuntimeRunID string `json:"runtime_run_id"`
	SenderAgentRunID string `json:"sender_agent_run_id"`
	ReceiverAgentRunID string `json:"receiver_agent_run_id"`
	DelegationID string `json:"delegation_id,omitempty"`
	MessageType AgentMessageType `json:"message_type"`
	CorrelationID string `json:"correlation_id"`
	ContentSchema string `json:"content_schema"`
	Content json.RawMessage `json:"content"`
	TrustClassification json.RawMessage `json:"trust_classification"`
	Status string `json:"status"`
	Attempts int `json:"attempts"`
	LeaseOwner string `json:"-"`
	LeaseGeneration int64 `json:"-"`
	LeaseExpiresAt string `json:"-"`
	CreatedAt string `json:"created_at"`
	ExpiresAt string `json:"expires_at"`
}

type AgentDelegationProposal struct {
	ProjectID string
	RuntimeRunID string
	ParentAgentRunID string
	ParentTaskID string
	ParentDelegationID string
	ChildRole string
	Objective string
	RequiredCapabilities []string
	TargetRefs []string
	DependencyTaskIDs []string
	ContextReferences []map[string]any
	ExpectedOutput map[string]any
	ProposedBudget map[string]int64
	CompletionCriteria []string
}

type AgentDelegation struct {
	ID string `json:"id"`
	ProjectID string `json:"project_id"`
	RuntimeRunID string `json:"runtime_run_id"`
	ParentAgentRunID string `json:"parent_agent_run_id"`
	ChildAgentRunID string `json:"child_agent_run_id,omitempty"`
	ParentTaskID string `json:"parent_task_id"`
	ChildTaskID string `json:"child_task_id,omitempty"`
	ParentDelegationID string `json:"parent_delegation_id,omitempty"`
	DelegationKey string `json:"delegation_key"`
	ChildRole string `json:"child_role"`
	Depth int `json:"depth"`
	Status string `json:"status"`
	Objective string `json:"objective"`
	RequiredCapabilities []string `json:"required_capabilities"`
	TargetRefs []string `json:"target_refs"`
	DependencyTaskIDs []string `json:"dependency_task_ids"`
	ContextReferences []map[string]any `json:"context_references"`
	ExpectedOutput map[string]any `json:"expected_output"`
	ProposedBudget map[string]int64 `json:"proposed_budget"`
	CompletionCriteria []string `json:"completion_criteria"`
	ResultSummary map[string]any `json:"result_summary,omitempty"`
	CreatedAt string `json:"created_at"`
	AcceptedAt string `json:"accepted_at,omitempty"`
	CompletedAt string `json:"completed_at,omitempty"`
}

type AgentCheckpointInput struct {
	ProjectID string
	RuntimeRunID string
	TaskID string
	AgentRunID string
	WorkerID string
	LeaseToken string
	LeaseGeneration int64
	CheckpointType string
	StateSnapshot json.RawMessage
	CurrentTurn int
	CurrentStep int
	LastEventSequence int64
	PendingInvocationRefs []string
	PendingMessageIDs []string
	BudgetSnapshot json.RawMessage
	ContextReference json.RawMessage
}

type AgentCheckpoint struct {
	ID string `json:"id"`
	ProjectID string `json:"project_id"`
	RuntimeRunID string `json:"runtime_run_id"`
	TaskID string `json:"task_id"`
	AgentRunID string `json:"agent_run_id"`
	CheckpointNumber int64 `json:"checkpoint_number"`
	CheckpointType string `json:"checkpoint_type"`
	StateSnapshot json.RawMessage `json:"state_snapshot"`
	StateHash string `json:"state_hash"`
	CurrentTurn int `json:"current_turn"`
	CurrentStep int `json:"current_step"`
	LastEventSequence int64 `json:"last_event_sequence"`
	PendingInvocationRefs []string `json:"pending_invocation_refs"`
	PendingMessageIDs []string `json:"pending_message_ids"`
	BudgetSnapshot json.RawMessage `json:"budget_snapshot"`
	ContextReference json.RawMessage `json:"context_reference"`
	CreatedAt string `json:"created_at"`
}

func validateAgentMessageInput(input AgentMessageInput) error {
	if input.ProjectID == "" || input.RuntimeRunID == "" ||
		input.SenderAgentRunID == "" || input.ReceiverAgentRunID == "" ||
		input.SenderAgentRunID == input.ReceiverAgentRunID ||
		input.CorrelationID == "" || len(input.ContentSchema) == 0 ||
		len(input.ContentSchema) > 120 || len(input.IdempotencyKey) < 8 ||
		len(input.IdempotencyKey) > 160 {
		return ErrAgentCollaborationInvalid
	}
	switch input.MessageType {
	case AgentMessageTaskRequest, AgentMessageTaskAccepted, AgentMessageProgressUpdate,
		AgentMessageResultReady, AgentMessageEvidenceReference, AgentMessageBlockedNotice,
		AgentMessageClarificationRequest, AgentMessageHandoffRequest, AgentMessageHandoffAccepted,
		AgentMessageReviewRequest, AgentMessageReviewResult, AgentMessageCancelNotice, AgentMessageErrorNotice:
	default:
		return fmt.Errorf("%w: unsupported message type", ErrAgentCollaborationInvalid)
	}
	if len(input.Content) == 0 || !json.Valid(input.Content) {
		return fmt.Errorf("%w: message content must be valid JSON", ErrAgentCollaborationInvalid)
	}
	if len(input.TrustClassification) == 0 {
		input.TrustClassification = json.RawMessage("{}")
	}
	if !json.Valid(input.TrustClassification) {
		return fmt.Errorf("%w: trust metadata must be valid JSON", ErrAgentCollaborationInvalid)
	}
	if input.ExpiresInSeconds < 0 {
		return fmt.Errorf("%w: message expiry must be within seven days", ErrAgentCollaborationInvalid)
	}
	return nil
}

func validateAgentDelegationProposal(input AgentDelegationProposal) error {
	if input.ProjectID == "" || input.RuntimeRunID == "" ||
		input.ParentAgentRunID == "" || input.ParentTaskID == "" ||
		len(input.ChildRole) < 3 ||
		strings.TrimSpace(input.ChildRole) != input.ChildRole ||
		len(input.Objective) < 8 ||
		strings.TrimSpace(input.Objective) != input.Objective {
		return ErrAgentCollaborationInvalid
	}
	if err := validateUniqueValues(input.RequiredCapabilities, 1, 0, 120); err != nil {
		return fmt.Errorf("%w: required capabilities: %v", ErrAgentCollaborationInvalid, err)
	}
	if err := validateUniqueValues(input.TargetRefs, 1, 0, 512); err != nil {
		return fmt.Errorf("%w: target references: %v", ErrAgentCollaborationInvalid, err)
	}
	if err := validateUniqueValues(input.DependencyTaskIDs, 0, 0, 64); err != nil {
		return fmt.Errorf("%w: dependency task IDs: %v", ErrAgentCollaborationInvalid, err)
	}
	if containsString(input.DependencyTaskIDs, input.ParentTaskID) {
		return fmt.Errorf("%w: a delegation cannot depend on its parent Task", ErrAgentCollaborationInvalid)
	}
	if err := validateUniqueValues(input.CompletionCriteria, 1, 0, 240); err != nil {
		return fmt.Errorf("%w: completion criteria: %v", ErrAgentCollaborationInvalid, err)
	}
	for key, value := range input.ProposedBudget {
		if !isAgentDelegationBudgetKey(key) || value < 0 {
			return fmt.Errorf("%w: proposed budget %s must be a supported non-negative value", ErrAgentDelegationBudget, key)
		}
	}
	if _, err := json.Marshal(input); err != nil {
		return fmt.Errorf("%w: delegation proposal is not serializable", ErrAgentCollaborationInvalid)
	}
	return nil
}

var agentDelegationBudgetKeys = []string{
	"max_duration_seconds", "max_iterations", "max_tool_calls", "max_model_calls",
	"max_retries", "max_concurrency", "max_output_bytes", "max_cpu_millis",
	"max_memory_bytes", "max_disk_bytes",
}

func isAgentDelegationBudgetKey(key string) bool {
	for _, supported := range agentDelegationBudgetKeys {
		if key == supported {
			return true
		}
	}
	return false
}

// normalizeAgentDelegationBudget preserves optional operator limits. A child
// inherits the parent's remaining configured allowance; an unlimited parent
// leaves the corresponding child field at zero (the runtime's unlimited value).
func normalizeAgentDelegationBudget(requested, parentMaximum, remaining map[string]int64) (map[string]int64, error) {
	normalized := make(map[string]int64, len(agentDelegationBudgetKeys))
	for key, value := range requested {
		if !isAgentDelegationBudgetKey(key) || value < 0 {
			return nil, fmt.Errorf("%w: proposed budget %s must be a supported non-negative value", ErrAgentDelegationBudget, key)
		}
	}
	for _, key := range agentDelegationBudgetKeys {
		value := requested[key]
		maximum := parentMaximum[key]
		available := remaining[key]
		if maximum <= 0 {
			normalized[key] = 0
			continue
		}
		if available <= 0 {
			return nil, fmt.Errorf("%w: parent Task has exhausted its %s budget", ErrAgentDelegationBudget, key)
		}
		if value > 0 && value > available {
			return nil, fmt.Errorf("%w: %s requested=%d remaining=%d", ErrAgentDelegationBudget, key, value, available)
		}
		// Under an explicit Operator ceiling, AI may allocate a smaller
		// specialist share. Omitted/zero inherits the full remaining allowance.
		if value > 0 {
			normalized[key] = value
		} else {
			normalized[key] = available
		}
	}
	return normalized, nil
}

func validateAgentCheckpointInput(input AgentCheckpointInput) (string, error) {
	if input.ProjectID == "" || input.RuntimeRunID == "" || input.TaskID == "" ||
		input.AgentRunID == "" || input.WorkerID == "" || input.LeaseToken == "" || input.LeaseGeneration <= 0 || input.CurrentTurn < 0 || input.CurrentStep < 0 ||
		input.LastEventSequence < 0 {
		return "", ErrAgentCheckpointInvalid
	}
	switch input.CheckpointType {
	case "PERIODIC", "PAUSE", "WAITING_APPROVAL", "PRE_TOOL", "POST_TOOL", "RECOVERY":
	default:
		return "", ErrAgentCheckpointInvalid
	}
	if len(input.StateSnapshot) == 0 || !json.Valid(input.StateSnapshot) {
		return "", ErrAgentCheckpointInvalid
	}
	for _, raw := range []json.RawMessage{input.BudgetSnapshot, input.ContextReference} {
		if len(raw) > 0 && !json.Valid(raw) {
			return "", ErrAgentCheckpointInvalid
		}
	}
	hash := sha256.Sum256(input.StateSnapshot)
	return hex.EncodeToString(hash[:]), nil
}

func validateUniqueValues(values []string, minimum, maximum, maxLength int) error {
	if len(values) < minimum || (maximum > 0 && len(values) > maximum) {
		return errors.New("value count is outside the supported range")
	}
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value == "" || len(value) > maxLength || strings.TrimSpace(value) != value {
			return errors.New("value is empty, too long or not normalized")
		}
		if _, exists := seen[value]; exists {
			return errors.New("duplicate value")
		}
		seen[value] = struct{}{}
	}
	return nil
}
