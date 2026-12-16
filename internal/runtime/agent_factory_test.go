package runtime

import (
	"fmt"
	"strings"
	"testing"
)

func validDynamicAgentFixture() (PlanningContext, TaskProposal) {
	planning := PlanningContext{
		AvailableAgentProfiles: []AgentProfileDefinition{{
			ID: "profile-web-base",
			Name: "WEB_SECURITY_SPECIALIST",
			Domain: "WEB",
			Version: "1.0.0",
			RequestedCapabilities: []string{
				"web.passive_surface_review",
				"evidence.analysis",
				"coverage.review",
			},
			BudgetDefaults: map[string]int64{
				"max_model_calls": 8,
				"max_tool_calls": 4,
				"max_iterations": 4,
				"max_duration_seconds": 180,
				"max_output_bytes": 524288,
			},
		}},
	}
	task := TaskProposal{
		TemporaryID: "web-authz-review",
		Domain: "WEB",
		SuggestedAgentRole: "WEB_SECURITY_SPECIALIST",
		RequiredCapabilities: []string{
			"web.passive_surface_review",
			"evidence.analysis",
			"coverage.review",
		},
		DynamicAgent: &AgentCreationProposal{
			ProposedRole: "Authorization Boundary Analyst",
			Objective: "Analyze the authorization boundaries of the in-scope Web application.",
			Domain: "WEB",
			InputRequirements: []string{
				"authorized target references",
				"existing project evidence",
			},
			RequiredCapabilities: []string{
				"web.passive_surface_review",
				"evidence.analysis",
				"coverage.review",
			},
			ModelProfile: "default",
			BudgetDefaults: map[string]int64{
				"max_model_calls": 4,
				"max_tool_calls": 2,
				"max_iterations": 3,
			},
		},
	}
	return planning, task
}

func TestValidateDynamicAgentProposalAcceptsSpecialization(t *testing.T) {
	t.Parallel()
	planning, task := validDynamicAgentFixture()
	if err := validateAgentCreationProposal(planning, task); err != nil {
		t.Fatalf("valid dynamic Agent proposal rejected: %v", err)
	}
}


func TestValidateDynamicAgentProposalAllowsUnlimitedBaseAndChildBudgets(t *testing.T) {
	t.Parallel()
	planning, task := validDynamicAgentFixture()
	for key := range planning.AvailableAgentProfiles[0].BudgetDefaults {
		planning.AvailableAgentProfiles[0].BudgetDefaults[key] = 0
	}
	for key := range task.DynamicAgent.BudgetDefaults {
		task.DynamicAgent.BudgetDefaults[key] = 0
	}
	if err := validateAgentCreationProposal(planning, task); err != nil {
		t.Fatalf("unlimited base and child Agent budgets were rejected: %v", err)
	}
	task.DynamicAgent.BudgetDefaults["max_tool_calls"] = 75
	if err := validateAgentCreationProposal(planning, task); err != nil {
		t.Fatalf("finite child budget under unlimited base was rejected: %v", err)
	}
}


func TestValidateDynamicAgentProposalDoesNotImposeFixedCapabilityOrInputCount(t *testing.T) {
	t.Parallel()
	planning, task := validDynamicAgentFixture()
	for i := 0; i < 24; i++ {
		capability := fmt.Sprintf("web.additional_capability_%d", i)
		planning.AvailableAgentProfiles[0].RequestedCapabilities = append(planning.AvailableAgentProfiles[0].RequestedCapabilities, capability)
		task.RequiredCapabilities = append(task.RequiredCapabilities, capability)
		task.DynamicAgent.RequiredCapabilities = append(task.DynamicAgent.RequiredCapabilities, capability)
		task.DynamicAgent.InputRequirements = append(task.DynamicAgent.InputRequirements, fmt.Sprintf("additional evidence input requirement %d", i))
	}
	task.DynamicAgent.Objective += strings.Repeat(" Additional contextual objective.", 100)
	task.DynamicAgent.ProposedRole += strings.Repeat(" Extended", 20)
	if err := validateAgentCreationProposal(planning, task); err != nil {
		t.Fatalf("proposal with more than the former fixed count was rejected: %v", err)
	}
}

func TestValidateDynamicAgentProposalRejectsCapabilityEscalation(t *testing.T) {
	t.Parallel()
	planning, task := validDynamicAgentFixture()
	task.DynamicAgent.RequiredCapabilities = append(
		task.DynamicAgent.RequiredCapabilities,
		"builtin.shell",
	)
	if err := validateAgentCreationProposal(planning, task); err == nil {
		t.Fatal("dynamic Agent capability escalation was accepted")
	}
}

func TestValidateDynamicAgentProposalAllowsBudgetOverridesFromOperatorConfiguration(t *testing.T) {
	t.Parallel()
	planning, task := validDynamicAgentFixture()
	task.DynamicAgent.BudgetDefaults["max_model_calls"] = 9
	if err := validateAgentCreationProposal(planning, task); err != nil {
		t.Fatalf("operator-configured dynamic Agent budget was rejected by a base profile ceiling: %v", err)
	}
	task.DynamicAgent.BudgetDefaults["max_model_calls"] = 0
	if err := validateAgentCreationProposal(planning, task); err != nil {
		t.Fatalf("unlimited dynamic Agent budget was rejected: %v", err)
	}
}


func TestValidateDynamicAgentProposalAllowsCanonicalBudgetsAbsentFromBaseProfile(t *testing.T) {
	t.Parallel()
	planning, task := validDynamicAgentFixture()
	planning.AvailableAgentProfiles[0].BudgetDefaults = nil
	task.DynamicAgent.BudgetDefaults = map[string]int64{
		"max_model_calls": 0,
		"max_tool_calls": 75,
		"max_cpu_millis": 900000,
		"max_memory_bytes": 2147483648,
		"max_disk_bytes": 4294967296,
		"max_model_tokens_per_call": 64000,
		"max_plan_output_tokens": 24000,
		"max_analysis_output_tokens": 32000,
	}
	if err := validateAgentCreationProposal(planning, task); err != nil {
		t.Fatalf("canonical operator-configurable budgets absent from base profile were rejected: %v", err)
	}
	task.DynamicAgent.BudgetDefaults["hidden_budget"] = 1
	if err := validateAgentCreationProposal(planning, task); err == nil {
		t.Fatal("unknown resource budget key was accepted")
	}
}

func TestValidateDynamicAgentProposalRejectsDynamicBaseDefinition(t *testing.T) {
	t.Parallel()
	planning, task := validDynamicAgentFixture()
	planning.AvailableAgentProfiles[0].IsDynamic = true
	if err := validateAgentCreationProposal(planning, task); err == nil {
		t.Fatal("a dynamic Agent was allowed to create another profile from a dynamic base")
	}
}

func TestDynamicAgentProfileIdentityIsIdempotentAndRunScoped(t *testing.T) {
	t.Parallel()
	_, task := validDynamicAgentFixture()
	nameA, keyA, err := dynamicAgentProfileIdentity("run-a", task.TemporaryID, *task.DynamicAgent)
	if err != nil {
		t.Fatal(err)
	}
	nameA2, keyA2, err := dynamicAgentProfileIdentity("run-a", task.TemporaryID, *task.DynamicAgent)
	if err != nil {
		t.Fatal(err)
	}
	nameB, keyB, err := dynamicAgentProfileIdentity("run-b", task.TemporaryID, *task.DynamicAgent)
	if err != nil {
		t.Fatal(err)
	}
	if nameA != nameA2 || keyA != keyA2 {
		t.Fatal("same Run, Task and proposal did not produce a stable idempotency identity")
	}
	if nameA == nameB || keyA == keyB {
		t.Fatal("dynamic Agent profile identity was not scoped to the Runtime Run")
	}
	if len(nameA) > 64 {
		t.Fatalf("generated profile name length = %d, want <= 64", len(nameA))
	}
}
