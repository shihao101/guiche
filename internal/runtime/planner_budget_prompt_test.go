package runtime

import (
	"strings"
	"testing"
)

func TestPlannerBudgetGuidanceMatchesDynamicAgentValidation(t *testing.T) {
	request, err := buildPlanningModelRequest(PlanningContext{}, ModelReference{}, "budget-guidance-test")
	if err != nil {
		t.Fatalf("buildPlanningModelRequest: %v", err)
	}
	payload := request.Messages[1].Content
	system := request.Messages[0].Content

	for _, want := range []string{
		"budget_defaults only carry explicit Operator resource budgets using canonical budget keys",
		"missing or zero means no configured ceiling",
		"Base profile defaults are not hard ceilings",
		"parent Agent's remaining budget",
		"Positive operator-configured budget values are authoritative ceilings",
		"Never invent positive resource ceilings",
	} {
		if !strings.Contains(payload, want) {
			t.Errorf("Planner payload is missing budget guidance %q", want)
		}
	}
	if strings.Contains(payload, "budget_defaults (each value no greater than the base Definition)") ||
		strings.Contains(system, "budget_defaults (each value no greater than the base Definition)") {
		t.Fatal("Planner guidance still imposes a base-profile budget ceiling")
	}
}

func TestPlannerAllowsMultipleSpecialistsThroughAgentDelegation(t *testing.T) {
	request, err := buildPlanningModelRequest(PlanningContext{}, ModelReference{}, "delegation-guidance-test")
	if err != nil {
		t.Fatalf("buildPlanningModelRequest: %v", err)
	}
	payload := request.Messages[1].Content
	for _, want := range []string{
		"this does not limit Agent-to-Agent delegation",
		"When multiple independent specialists are warranted",
		"use Agent collaboration/delegation",
	} {
		if !strings.Contains(payload, want) {
			t.Errorf("Planner payload is missing delegation guidance %q", want)
		}
	}
}
