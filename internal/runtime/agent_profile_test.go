package runtime

import "testing"

func validAgentProfileTask() TaskProposal {
	return TaskProposal{
		SuggestedAgentRole: "API_SECURITY_SPECIALIST",
		RequiredCapabilities: []string{"api.schema_review", "evidence.analysis"},
		AgentProfile: &AgentProfileProposal{
			ProposedRole: "API Authorization Specialist",
			Objective: "Review the supplied API schema for authorization declarations and evidence gaps.",
			InputRequirements: []string{"task", "authorization_scopes", "existing_evidence", "coverage_test_cases"},
			RequiredCapabilities: []string{"api.schema_review"},
			OutputSchema: "agent_task_execution.v1",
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
		{"overlong role", func(task *TaskProposal) { task.AgentProfile.ProposedRole = string(make([]byte, 121)) }},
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
