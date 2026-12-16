package runtime

import "testing"

func TestApplyDynamicAgentBudgetOverridesDoesNotTreatBaseDefaultsAsCeilings(t *testing.T) {
	result, err := applyDynamicAgentBudgetOverrides(
		map[string]int64{"max_tool_calls": 4},
		nil,
		map[string]int64{"max_tool_calls": 90},
	)
	if err != nil {
		t.Fatalf("base profile default incorrectly limited the dynamic Agent: %v", err)
	}
	if result["max_tool_calls"] != 90 {
		t.Fatalf("dynamic Agent budget = %d, want 90", result["max_tool_calls"])
	}
}

func TestApplyDynamicAgentBudgetOverridesHonorsExplicitOperatorCeilings(t *testing.T) {
	if _, err := applyDynamicAgentBudgetOverrides(
		map[string]int64{"max_tool_calls": 4},
		map[string]int64{"max_tool_calls": 8},
		map[string]int64{"max_tool_calls": 9},
	); err == nil {
		t.Fatal("dynamic Agent exceeded an explicit operator-configured budget")
	}
	result, err := applyDynamicAgentBudgetOverrides(
		map[string]int64{"max_tool_calls": 4},
		map[string]int64{"max_tool_calls": 8},
		map[string]int64{"max_tool_calls": 8},
	)
	if err != nil || result["max_tool_calls"] != 8 {
		t.Fatalf("operator ceiling boundary was not accepted: result=%v error=%v", result, err)
	}
}

func TestApplyDynamicAgentBudgetOverridesTreatsZeroAsUnconfiguredCeiling(t *testing.T) {
	result, err := applyDynamicAgentBudgetOverrides(
		nil,
		map[string]int64{"max_model_calls": 0},
		map[string]int64{"max_model_calls": 100000},
	)
	if err != nil || result["max_model_calls"] != 100000 {
		t.Fatalf("zero operator budget should mean no configured ceiling: result=%v error=%v", result, err)
	}
}

func TestApplyDynamicAgentBudgetOverridesRejectsUnknownAndNegativeBudgets(t *testing.T) {
	for _, requested := range []map[string]int64{
		{"hidden_budget": 1},
		{"max_tool_calls": -1},
	} {
		if _, err := applyDynamicAgentBudgetOverrides(nil, nil, requested); err == nil {
			t.Errorf("invalid budget %v was accepted", requested)
		}
	}
}
