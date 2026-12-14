package runtime

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/shihao101/guiche/internal/evidence"
)

func validAgentProfileTask() TaskProposal {
	return TaskProposal{
		SuggestedAgentRole: "API_SECURITY_SPECIALIST",
		RequiredCapabilities: []string{"api.schema_review", "evidence.analysis"},
		AgentProfile: &AgentProfileProposal{
			ProposedRole: "API Authorization Specialist",
			Objective: "Review the supplied API schema for authorization declarations and evidence gaps.",
			InputRequirements: []string{"task", "authorization_scopes", "existing_evidence", "coverage_test_cases"},
			RequiredCapabilities: []string{"api.schema_review"},
			OutputSchema: agentTaskExecutionOutputSchema,
		},
	}
}

func TestValidateAgentProfileProposal(t *testing.T) {
	if err := validateAgentProfileProposal(validAgentProfileTask()); err != nil {
		t.Fatalf("valid profile rejected: %v", err)
	}
}

func TestValidateAgentProfileProposalRejectsInvalidProfiles(t *testing.T) {
	tests := []struct {
		name string
		mutate func(*TaskProposal)
	}{
		{"missing profile", func(task *TaskProposal) { task.AgentProfile = nil }},
		{"base role impersonation", func(task *TaskProposal) { task.AgentProfile.ProposedRole = task.SuggestedAgentRole }},
		{"capability escalation", func(task *TaskProposal) { task.AgentProfile.RequiredCapabilities = append(task.AgentProfile.RequiredCapabilities, "unregistered.command_execution") }},
		{"unsupported input", func(task *TaskProposal) { task.AgentProfile.InputRequirements = append(task.AgentProfile.InputRequirements, "host_shell") }},
		{"missing authorization", func(task *TaskProposal) { task.AgentProfile.InputRequirements = []string{"task", "existing_evidence", "memory_context"} }},
		{"duplicate capability", func(task *TaskProposal) { task.AgentProfile.RequiredCapabilities = []string{"api.schema_review", "api.schema_review"} }},
		{"duplicate input", func(task *TaskProposal) { task.AgentProfile.InputRequirements = append(task.AgentProfile.InputRequirements, "task") }},
		{"blank objective", func(task *TaskProposal) { task.AgentProfile.Objective = "  " }},
		{"overlong role", func(task *TaskProposal) { task.AgentProfile.ProposedRole = strings.Repeat("x", 121) }},
		{"arbitrary output schema", func(task *TaskProposal) { task.AgentProfile.OutputSchema = "arbitrary.shell.output.v9" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			task := validAgentProfileTask()
			test.mutate(&task)
			if err := validateAgentProfileProposal(task); err == nil {
				t.Fatal("invalid profile was accepted")
			}
		})
	}
}

func TestValidateAgentProfileSnapshotPinsDefinitionAndCapabilities(t *testing.T) {
	task := validAgentProfileTask()
	profile := task.AgentProfile
	snapshot := AgentProfileSnapshot{
		BaseDefinition: "API_SECURITY_SPECIALIST",
		DefinitionVersion: "1.0.0",
		ProposedRole: profile.ProposedRole,
		Objective: profile.Objective,
		InputRequirements: profile.InputRequirements,
		RequiredCapabilities: profile.RequiredCapabilities,
		OutputSchema: profile.OutputSchema,
	}
	if err := validateAgentProfileSnapshot(snapshot, "API_SECURITY_SPECIALIST", "1.0.0", task.RequiredCapabilities, []string{"api.schema_review"}); err != nil {
		t.Fatalf("valid snapshot rejected: %v", err)
	}
	if err := validateAgentProfileSnapshot(snapshot, "WEB_SECURITY_SPECIALIST", "1.0.0", task.RequiredCapabilities, []string{"api.schema_review"}); err == nil {
		t.Fatal("wrong base Definition accepted")
	}
	if err := validateAgentProfileSnapshot(snapshot, "API_SECURITY_SPECIALIST", "different-version", task.RequiredCapabilities, []string{"api.schema_review"}); err == nil {
		t.Fatal("wrong Definition version accepted")
	}
	if err := validateAgentProfileSnapshot(snapshot, "API_SECURITY_SPECIALIST", "1.0.0", task.RequiredCapabilities, []string{"evidence.analysis"}); err == nil {
		t.Fatal("mismatched capability snapshot accepted")
	}
}

func TestAgentDecisionRoundLimitUsesPersistedTaskBudgetAndHardCeiling(t *testing.T) {
	cases := []struct {
		name string
		limits map[string]int64
		want int
	}{
		{name: "missing limit is one", limits: map[string]int64{}, want: 1},
		{name: "zero limit is one", limits: map[string]int64{"max_iterations": 0}, want: 1},
		{name: "configured task budget", limits: map[string]int64{"max_iterations": 3, "max_model_calls": 8}, want: 3},
		{name: "model-call budget preserves analysis pass", limits: map[string]int64{"max_iterations": 4, "max_model_calls": 3}, want: 2},
		{name: "hard ceiling", limits: map[string]int64{"max_iterations": 50, "max_model_calls": 10}, want: 4},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := agentDecisionRoundLimit(test.limits); got != test.want {
				t.Fatalf("agentDecisionRoundLimit() = %d, want %d", got, test.want)
			}
		})
	}
}

func TestAgentToolCallFingerprintChangesWhenEvidenceChanges(t *testing.T) {
	base := agentToolCall{
		CapabilityKey: "api.schema_review",
		TargetRefs: []string{"DOMAIN:api.example.test"},
		EvidenceIDs: []string{"evidence-1"},
		Parameters: map[string]any{"schema_ref": "asset-1"},
	}
	first, err := agentToolCallFingerprint(base)
	if err != nil { t.Fatal(err) }
	changed := base
	changed.EvidenceIDs = []string{"evidence-2"}
	second, err := agentToolCallFingerprint(changed)
	if err != nil { t.Fatal(err) }
	if first == second { t.Fatal("different Evidence references shared a fingerprint") }
	reordered := base
	reordered.Parameters = map[string]any{"schema_ref": "asset-1"}
	reorderedFingerprint, err := agentToolCallFingerprint(reordered)
	if err != nil { t.Fatal(err) }
	if first != reorderedFingerprint { t.Fatal("equivalent parameter maps produced unstable fingerprints") }
}

func TestCompactAgentToolResultsBoundsPriorRoundContext(t *testing.T) {
	large, err := json.Marshal(map[string]string{"detail": strings.Repeat("x", 9000)})
	if err != nil { t.Fatal(err) }
	results := []agentToolResult{{CapabilityKey: "web.passive_surface_review", Status: "COMPLETED", Output: large}}
	compacted := compactAgentToolResults(results)
	if len(compacted) != 1 || len(compacted[0].Output) >= len(results[0].Output) {
		t.Fatal("large prior tool output was not compacted")
	}
	var envelope map[string]any
	if err := json.Unmarshal(compacted[0].Output, &envelope); err != nil {
		t.Fatalf("compacted output is not valid JSON: %v", err)
	}
	if envelope["truncated"] != true { t.Fatal("compacted output did not record truncation") }
}

func TestBuildAgentPlanRequestCarriesPriorEvidenceRoundAndCapabilitySubset(t *testing.T) {
	proposal := validAgentProfileTask()
	profile := proposal.AgentProfile
	snapshot := AgentProfileSnapshot{
		BaseDefinition: "API_SECURITY_SPECIALIST",
		DefinitionVersion: "1.0.0",
		ProposedRole: profile.ProposedRole,
		Objective: profile.Objective,
		InputRequirements: profile.InputRequirements,
		RequiredCapabilities: profile.RequiredCapabilities,
		OutputSchema: profile.OutputSchema,
	}
	task := AgentTaskContext{
		Run: RuntimeRun{Objective: "Review the synthetic API definition."},
		Task: PlannedTask{
			ID: "task-1", Title: "Review API schema", Description: "Inspect a synthetic schema.",
			Domain: "API", TargetRefs: []string{"DOMAIN:api.example.test"},
			RequiredCapabilities: proposal.RequiredCapabilities,
		},
		AgentProfileName: "API_SECURITY_SPECIALIST",
		AgentProfileSnapshot: snapshot,
		AgentAllowedCapabilities: []string{"api.schema_review"},
	}
	prior := []agentToolResult{{CapabilityKey: "api.schema_review", Status: "COMPLETED", EvidenceID: "evidence-1"}}
	request, err := buildAgentPlanRequest(task, ModelReference{}, "request-1", []evidence.Record{{ID: "evidence-1"}}, nil, nil, 2, prior)
	if err != nil { t.Fatal(err) }
	if len(request.Messages) != 2 { t.Fatalf("model request has %d messages, want 2", len(request.Messages)) }
	var payload map[string]any
	if err := json.Unmarshal([]byte(request.Messages[1].Content), &payload); err != nil {
		t.Fatalf("decode planner payload: %v", err)
	}
	if payload["decision_round"] != float64(2) { t.Fatalf("decision_round = %v, want 2", payload["decision_round"]) }
	priorResults, ok := payload["prior_tool_results"].([]any)
	if !ok || len(priorResults) != 1 { t.Fatalf("prior_tool_results = %v, want one prior result", payload["prior_tool_results"]) }
	allowed, ok := payload["allowed_capabilities"].([]any)
	if !ok || len(allowed) != 1 || allowed[0] != "api.schema_review" {
		t.Fatalf("allowed_capabilities = %v, want the pinned one-capability subset", payload["allowed_capabilities"])
	}
	if _, exists := payload["knowledge_references"]; exists {
		t.Fatal("planner received Knowledge context not requested by the Agent profile")
	}
}
