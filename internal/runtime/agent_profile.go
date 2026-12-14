package runtime

import (
	"fmt"
	"strings"
)

const agentTaskExecutionOutputSchema = "agent_task_execution.v1"

var agentProfileInputRequirements = map[string]struct{}{
	"task": {}, "authorization_scopes": {}, "existing_evidence": {},
	"knowledge_references": {}, "memory_context": {}, "coverage_test_cases": {},
}

func validateAgentProfileProposal(task TaskProposal) error {
	invalid := func(reason string) error { return fmt.Errorf("%w: dynamic Agent profile %s", ErrPlanInvalid, reason) }
	profile := task.AgentProfile
	if profile == nil { return invalid("is required for every planned Task") }
	role := strings.TrimSpace(profile.ProposedRole)
	if role != profile.ProposedRole || len(role) < 4 || len(role) > 120 ||
		strings.EqualFold(role, strings.TrimSpace(task.SuggestedAgentRole)) {
		return invalid("must have a bounded specialist role distinct from its registered base Definition")
	}
	objective := strings.TrimSpace(profile.Objective)
	if objective != profile.Objective || objective == "" || len(objective) > 2000 {
		return invalid("objective is empty, untrimmed or too long")
	}
	if profile.OutputSchema != agentTaskExecutionOutputSchema {
		return invalid("must use the registered agent_task_execution.v1 output schema")
	}
	if len(profile.InputRequirements) < 3 || len(profile.InputRequirements) > 6 {
		return invalid("must declare between three and six approved input requirements")
	}
	seenInputs := make(map[string]struct{}, len(profile.InputRequirements))
	for _, requirement := range profile.InputRequirements {
		if requirement != strings.TrimSpace(requirement) { return invalid("contains an invalid input requirement") }
		if _, ok := agentProfileInputRequirements[requirement]; !ok { return invalid("requests an unsupported context input") }
		if _, duplicate := seenInputs[requirement]; duplicate { return invalid("contains a duplicate input requirement") }
		seenInputs[requirement] = struct{}{}
	}
	for _, required := range []string{"task", "authorization_scopes", "existing_evidence"} {
		if _, ok := seenInputs[required]; !ok { return invalid("omits a mandatory task, authorization or evidence context") }
	}
	if len(profile.RequiredCapabilities) == 0 || len(profile.RequiredCapabilities) > 12 {
		return invalid("must select between one and twelve capabilities")
	}
	allowed := make(map[string]struct{}, len(task.RequiredCapabilities))
	for _, capability := range task.RequiredCapabilities { allowed[capability] = struct{}{} }
	seen := make(map[string]struct{}, len(profile.RequiredCapabilities))
	for _, capability := range profile.RequiredCapabilities {
		if capability == "" || capability != strings.TrimSpace(capability) { return invalid("contains an invalid capability key") }
		if _, ok := allowed[capability]; !ok { return invalid("requests a capability outside the Task's validated capability set") }
		if _, duplicate := seen[capability]; duplicate { return invalid("contains a duplicate capability key") }
		seen[capability] = struct{}{}
	}
	return nil
}

func validateAgentProfileSnapshot(snapshot AgentProfileSnapshot, baseDefinition, definitionVersion string, taskCapabilities, capabilitySnapshot []string) error {
	if snapshot.BaseDefinition != baseDefinition || snapshot.DefinitionVersion != definitionVersion {
		return fmt.Errorf("Agent profile snapshot does not match the leased base Definition and version")
	}
	proposal := AgentProfileProposal{
		ProposedRole: snapshot.ProposedRole, Objective: snapshot.Objective,
		InputRequirements: snapshot.InputRequirements, RequiredCapabilities: snapshot.RequiredCapabilities,
		OutputSchema: snapshot.OutputSchema,
	}
	if err := validateAgentProfileProposal(TaskProposal{
		SuggestedAgentRole: baseDefinition, RequiredCapabilities: taskCapabilities, AgentProfile: &proposal,
	}); err != nil { return fmt.Errorf("Agent profile snapshot is invalid: %w", err) }
	if !equalStringSets(snapshot.RequiredCapabilities, capabilitySnapshot) {
		return fmt.Errorf("Agent profile capabilities do not match the immutable execution capability snapshot")
	}
	return nil
}

func agentProfileRequiresInput(snapshot AgentProfileSnapshot, requirement string) bool {
	for _, item := range snapshot.InputRequirements { if item == requirement { return true } }
	return false
}

func equalStringSets(left, right []string) bool {
	if len(left) != len(right) { return false }
	seen := make(map[string]struct{}, len(left))
	for _, value := range left {
		if _, duplicate := seen[value]; duplicate { return false }
		seen[value] = struct{}{}
	}
	for _, value := range right { if _, ok := seen[value]; !ok { return false } }
	return true
}
