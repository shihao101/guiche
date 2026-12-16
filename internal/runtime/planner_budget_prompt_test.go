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
		"operator-configurable resource ceilings",
		"zero means no configured ceiling",
		"Do not infer budget ceilings from the base profile defaults",
		"parent Agent's remaining budget",
		"Positive operator-configured budget values are authoritative ceilings",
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
