package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func validDelegationProposal() AgentDelegationProposal {
	return AgentDelegationProposal{
		ProjectID: "project", RuntimeRunID: "run", ParentAgentRunID: "parent-agent",
		ParentTaskID: "parent-task", ChildRole: "API Evidence Analyst",
		Objective: "Review the supplied API evidence for authorization gaps.",
		RequiredCapabilities: []string{"api.schema_review"},
		TargetRefs: []string{"API_ENDPOINT:https://api.example.test/openapi.json"},
		ContextReferences: []map[string]any{{"type": "EVIDENCE", "id": "evidence-1"}},
		ExpectedOutput: map[string]any{"schema": "agent_result_v1"},
		ProposedBudget: map[string]int64{"max_duration_seconds": 120, "max_iterations": 2, "max_tool_calls": 2, "max_model_calls": 2, "max_retries": 1, "max_concurrency": 1, "max_output_bytes": 65536, "max_cpu_millis": 10000, "max_memory_bytes": 16777216, "max_disk_bytes": 8388608},
		CompletionCriteria: []string{"Return evidence-linked observations."},
	}
}

func TestValidateAgentDelegationProposalEnforcesBoundedInputs(t *testing.T) {
	if err := validateAgentDelegationProposal(validDelegationProposal()); err != nil {
		t.Fatalf("valid proposal rejected: %v", err)
	}
	cases := map[string]func(*AgentDelegationProposal){
		"empty capability": func(p *AgentDelegationProposal) { p.RequiredCapabilities = nil },
		"duplicate capability": func(p *AgentDelegationProposal) { p.RequiredCapabilities = []string{"api.schema_review", "api.schema_review"} },
		"empty objective": func(p *AgentDelegationProposal) { p.Objective = "short" },
		"parent dependency": func(p *AgentDelegationProposal) { p.DependencyTaskIDs = []string{p.ParentTaskID} },
		"unsupported budget": func(p *AgentDelegationProposal) { p.ProposedBudget["docker_privileges"] = 1 },
		"duplicate target": func(p *AgentDelegationProposal) { p.TargetRefs = append(p.TargetRefs, p.TargetRefs[0]) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			proposal := validDelegationProposal()
			mutate(&proposal)
			if err := validateAgentDelegationProposal(proposal); !errors.Is(err, ErrAgentCollaborationInvalid) && !errors.Is(err, ErrAgentDelegationBudget) {
				t.Fatalf("validation error = %v, want bounded collaboration error", err)
			}
		})
	}
}


func TestAgentMessageExpiryAndDelegationTextHaveNoFixedTimeOrLengthCeilings(t *testing.T) {
	proposal := validDelegationProposal()
	proposal.ChildRole += strings.Repeat(" specialist", 20)
	proposal.Objective += strings.Repeat(" Additional detailed objective.", 100)
	if err := validateAgentDelegationProposal(proposal); err != nil {
		t.Fatalf("long Agent role or objective was rejected: %v", err)
	}
	message := AgentMessageInput{
		ProjectID: "project", RuntimeRunID: "run", SenderAgentRunID: "sender",
		ReceiverAgentRunID: "receiver", MessageType: AgentMessageResultReady,
		CorrelationID: "correlation", ContentSchema: "agent_result_v1",
		Content: json.RawMessage(`{"summary":"long-running specialist result"}`),
		IdempotencyKey: "message-key-0001",
		ExpiresInSeconds: 365 * 24 * 60 * 60,
	}
	if err := validateAgentMessageInput(message); err != nil {
		t.Fatalf("message expiry beyond seven days was rejected: %v", err)
	}
}

func TestValidateAgentMessageInputValidatesTrustAndPayload(t *testing.T) {
	valid := AgentMessageInput{
		ProjectID: "project", RuntimeRunID: "run", SenderAgentRunID: "sender",
		ReceiverAgentRunID: "receiver", MessageType: AgentMessageResultReady,
		CorrelationID: "correlation", ContentSchema: "agent_result_v1",
		Content: json.RawMessage(`{"summary":"evidence-backed result","evidence_refs":["e-1"]}`),
		TrustClassification: json.RawMessage(`{"summary":"ANALYSIS","evidence_refs":"REFERENCE_ONLY"}`),
		IdempotencyKey: "message-key-0001",
	}
	if err := validateAgentMessageInput(valid); err != nil {
		t.Fatalf("valid message rejected: %v", err)
	}
	invalid := valid
	invalid.ReceiverAgentRunID = invalid.SenderAgentRunID
	if err := validateAgentMessageInput(invalid); !errors.Is(err, ErrAgentCollaborationInvalid) {
		t.Fatalf("self-message error = %v", err)
	}
	largeContent := json.RawMessage(`{"payload":"` + strings.Repeat("x", 128*1024) + `"}`)
	largeMessage := valid
	largeMessage.Content = largeContent
	largeMessage.TrustClassification = json.RawMessage(`{"classification":"` + strings.Repeat("verified", 4096) + `"}`)
	if err := validateAgentMessageInput(largeMessage); err != nil {
		t.Fatalf("large valid collaboration payload was rejected by a fixed byte ceiling: %v", err)
	}
	invalid = valid
	invalid.MessageType = "UNTRUSTED_SYSTEM_OVERRIDE"
	if err := validateAgentMessageInput(invalid); !errors.Is(err, ErrAgentCollaborationInvalid) {
		t.Fatalf("unknown message type error = %v", err)
	}
}


func TestValidateAgentCheckpointInputDoesNotApplyFixedPendingReferenceCount(t *testing.T) {
	input := AgentCheckpointInput{
		ProjectID: "project", RuntimeRunID: "run", TaskID: "task", AgentRunID: "agent",
		WorkerID: "worker", LeaseToken: "opaque-token", LeaseGeneration: 1,
		CheckpointType: "RECOVERY", StateSnapshot: json.RawMessage(`{"recovery":true}`),
	}
	for i := 0; i < 96; i++ {
		input.PendingInvocationRefs = append(input.PendingInvocationRefs, fmt.Sprintf("invocation-%03d", i))
		input.PendingMessageIDs = append(input.PendingMessageIDs, fmt.Sprintf("message-%03d", i))
	}
	if _, err := validateAgentCheckpointInput(input); err != nil {
		t.Fatalf("checkpoint was rejected by a fixed pending-reference count ceiling: %v", err)
	}
}

func TestValidateAgentCheckpointInputHashesImmutableState(t *testing.T) {
	input := AgentCheckpointInput{
		ProjectID: "project", RuntimeRunID: "run", TaskID: "task", AgentRunID: "agent",
		WorkerID: "worker", LeaseToken: "opaque-token", LeaseGeneration: 1,
		CheckpointType: "PRE_TOOL", StateSnapshot: json.RawMessage(`{"turn":2,"step":4,"pending_tool":"tool-run-1"}`),
		CurrentTurn: 2, CurrentStep: 4, LastEventSequence: 18,
		PendingInvocationRefs: []string{"tool-run-1"},
		PendingMessageIDs: []string{"message-1"},
		BudgetSnapshot: json.RawMessage(`{"model_calls":2}`),
		ContextReference: json.RawMessage(`{"task_id":"task"}`),
	}
	hash, err := validateAgentCheckpointInput(input)
	if err != nil || len(hash) != 64 {
		t.Fatalf("checkpoint hash = %q error=%v", hash, err)
	}
	input.StateSnapshot = json.RawMessage(`{"turn":2,"step":4,"pending_tool":"tool-run-2"}`)
	nextHash, err := validateAgentCheckpointInput(input)
	if err != nil || nextHash == hash {
		t.Fatalf("different checkpoint state hash = %q error=%v", nextHash, err)
	}
	input.CheckpointType = "UNKNOWN"
	if _, err := validateAgentCheckpointInput(input); !errors.Is(err, ErrAgentCheckpointInvalid) {
		t.Fatalf("invalid checkpoint type error = %v", err)
	}
}

func TestValidateAgentDelegationProposalAllowsUnconfiguredBudgets(t *testing.T) {
	proposal := validDelegationProposal()
	proposal.ProposedBudget = nil
	if err := validateAgentDelegationProposal(proposal); err != nil {
		t.Fatalf("proposal without explicit budgets was rejected: %v", err)
	}
	proposal.ProposedBudget = map[string]int64{"max_tool_calls": 0, "max_model_calls": 12}
	if err := validateAgentDelegationProposal(proposal); err != nil {
		t.Fatalf("proposal with partial optional budgets was rejected: %v", err)
	}
}

func TestNormalizeAgentDelegationBudgetInheritsOnlyOperatorConfiguredParentLimits(t *testing.T) {
	parent := map[string]int64{"max_iterations": 100, "max_tool_calls": 0, "max_model_calls": 50}
	remaining := map[string]int64{"max_iterations": 73, "max_tool_calls": 0, "max_model_calls": 33}
	got, err := normalizeAgentDelegationBudget(
		map[string]int64{"max_model_calls": 20, "max_tool_calls": 5},
		parent, remaining)
	if err != nil {
		t.Fatalf("normalize optional budgets: %v", err)
	}
	if got["max_iterations"] != 73 || got["max_tool_calls"] != 0 || got["max_model_calls"] != 20 {
		t.Fatalf("normalized budget = %#v, want AI-selected allocation within explicit limits and zero/unlimited without an Operator ceiling", got)
	}
	if (parent["max_tool_calls"] > 0 && got["max_tool_calls"] > remaining["max_tool_calls"]) ||
		(parent["max_model_calls"] > 0 && got["max_model_calls"] > remaining["max_model_calls"]) {
		t.Fatalf("AI-selected child allocation exceeded Operator remaining allowance: %#v", got)
	}
	if len(got) != len(agentDelegationBudgetKeys) {
		t.Fatalf("normalized budget fields = %d, want %d canonical fields", len(got), len(agentDelegationBudgetKeys))
	}

	unlimited, err := normalizeAgentDelegationBudget(
		map[string]int64{"max_model_calls": 20},
		nil, nil)
	if err != nil || unlimited["max_model_calls"] != 0 {
		t.Fatalf("model proposal must not impose a ceiling without Operator configuration: budget=%#v error=%v", unlimited, err)
	}
	if _, err := normalizeAgentDelegationBudget(
		map[string]int64{"max_model_calls": 34}, parent, remaining); !errors.Is(err, ErrAgentDelegationBudget) {
		t.Fatalf("child budget above parent remaining allowance error=%v, want ErrAgentDelegationBudget", err)
	}
}

func TestNormalizeAgentDelegationBudgetRejectsExhaustedConfiguredParent(t *testing.T) {
	_, err := normalizeAgentDelegationBudget(nil,
		map[string]int64{"max_iterations": 10},
		map[string]int64{"max_iterations": 0})
	if !errors.Is(err, ErrAgentDelegationBudget) {
		t.Fatalf("exhausted parent budget error = %v", err)
	}
}

func TestValidateAgentDelegationProposalAllowsConfiguredBudgetsAboveLegacyCeilings(t *testing.T) {
	proposal := validDelegationProposal()
	proposal.ProposedBudget["max_iterations"] = 40
	proposal.ProposedBudget["max_tool_calls"] = 80
	proposal.ProposedBudget["max_model_calls"] = 32
	if err := validateAgentDelegationProposal(proposal); err != nil {
		t.Fatalf("configurable budget values were rejected by a hard-coded ceiling: %v", err)
	}
}

func TestValidateAgentDelegationProposalDoesNotImposeFixedListCountBudgets(t *testing.T) {
	proposal := validDelegationProposal()
	for i := 0; i < 130; i++ {
		proposal.RequiredCapabilities = append(proposal.RequiredCapabilities, fmt.Sprintf("capability.extension_%03d", i))
	}
	for i := 0; i < 520; i++ {
		proposal.TargetRefs = append(proposal.TargetRefs, fmt.Sprintf("API_ENDPOINT:https://api-%03d.example.test/openapi.json", i))
	}
	for i := 0; i < 70; i++ {
		proposal.DependencyTaskIDs = append(proposal.DependencyTaskIDs, fmt.Sprintf("dependency-%03d", i))
	}
	for i := 0; i < 250; i++ {
		proposal.CompletionCriteria = append(proposal.CompletionCriteria, fmt.Sprintf("Return evidence observation %03d.", i))
		proposal.ContextReferences = append(proposal.ContextReferences, map[string]any{"type": "EVIDENCE", "id": fmt.Sprintf("evidence-%03d", i)})
	}
	if err := validateAgentDelegationProposal(proposal); err != nil {
		t.Fatalf("valid delegation proposal was rejected by a fixed list-count ceiling: %v", err)
	}
}

func TestValidateAgentDelegationProposalAllowsZeroAsUnlimitedBudget(t *testing.T) {
	proposal := validDelegationProposal()
	for key := range proposal.ProposedBudget {
		proposal.ProposedBudget[key] = 0
	}
	if err := validateAgentDelegationProposal(proposal); err != nil {
		t.Fatalf("zero-valued unlimited Agent budgets were rejected: %v", err)
	}
}
