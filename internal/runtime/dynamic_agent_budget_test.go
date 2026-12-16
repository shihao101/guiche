package runtime

import "testing"

func TestApplyDynamicAgentBudgetOverridesDoesNotInventCeilingsFromProfilesOrModels(t *testing.T) {
	result, err := applyDynamicAgentBudgetOverrides(
		map[string]int64{"max_tool_calls": 4},
		nil,
		map[string]int64{"max_tool_calls": 90},
	)
	if err != nil {
		t.Fatalf("unconfigured model-proposed budget should not fail planning: %v", err)
	}
	if result["max_tool_calls"] != 0 {
		t.Fatalf("dynamic Agent budget = %d, want zero/unlimited without Operator configuration", result["max_tool_calls"])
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
	for _, test := range []struct {
		requested map[string]int64
		want int64
	}{
		{requested: nil, want: 8},
		{requested: map[string]int64{"max_tool_calls": 0}, want: 8},
		{requested: map[string]int64{"max_tool_calls": 8}, want: 8},
		{requested: map[string]int64{"max_tool_calls": 4}, want: 4},
	} {
		result, err := applyDynamicAgentBudgetOverrides(
			map[string]int64{"max_tool_calls": 4},
			map[string]int64{"max_tool_calls": 8},
			test.requested,
		)
		if err != nil || result["max_tool_calls"] != test.want {
			t.Fatalf("operator ceiling allocation for request %v = %v, error=%v; want %d", test.requested, result, err, test.want)
		}
	}
}

func TestApplyDynamicAgentBudgetOverridesTreatsZeroAsUnlimited(t *testing.T) {
	result, err := applyDynamicAgentBudgetOverrides(
		nil,
		map[string]int64{"max_model_calls": 0},
		map[string]int64{"max_model_calls": 100000},
	)
	if err != nil || result["max_model_calls"] != 0 {
		t.Fatalf("zero Operator budget should remain unlimited: result=%v error=%v", result, err)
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
