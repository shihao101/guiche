package runtime

import "testing"

func TestExecutionBudgetFromProfileAppliesConfiguredValues(t *testing.T) {
	t.Parallel()
	got := executionBudgetFromProfile(map[string]int64{
		"max_duration_seconds": 180,
		"max_iterations": 3,
		"max_tool_calls": 2,
		"max_model_calls": 2,
		"max_concurrency": 1,
		"max_output_bytes": 524288,
	})
	if got.MaxDurationSeconds != 180 || got.MaxIterations != 3 ||
		got.MaxToolCalls != 2 || got.MaxModelCalls != 2 ||
		got.MaxConcurrency != 1 || got.MaxOutputBytes != 524288 {
		t.Fatalf("profile budget not projected into execution limits: %+v", got)
	}
}

func TestExecutionBudgetFromProfileDoesNotApplyCodeDefinedUpperCaps(t *testing.T) {
	t.Parallel()
	got := executionBudgetFromProfile(map[string]int64{
		"max_duration_seconds": 999999,
		"max_iterations": 999,
		"max_tool_calls": 999,
		"max_model_calls": 999,
		"max_concurrency": 99,
		"max_output_bytes": 1 << 40,
	})
	if got.MaxDurationSeconds != 999999 || got.MaxIterations != 999 ||
		got.MaxToolCalls != 999 || got.MaxModelCalls != 999 ||
		got.MaxConcurrency != 99 || got.MaxOutputBytes != 1<<40 {
		t.Fatalf("configured values were unexpectedly capped in code: %+v", got)
	}
}
