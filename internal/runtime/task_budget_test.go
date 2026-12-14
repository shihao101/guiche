package runtime

import "testing"

func TestExecutionBudgetFromProfileAppliesDefaultsAndCaps(t *testing.T) {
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

func TestExecutionBudgetFromProfileRejectsUnsafeOutOfRangeValues(t *testing.T) {
	t.Parallel()
	got := executionBudgetFromProfile(map[string]int64{
		"max_duration_seconds": 999999,
		"max_iterations": 999,
		"max_tool_calls": 999,
		"max_model_calls": 999,
		"max_concurrency": 99,
		"max_output_bytes": 1 << 40,
	})
	if got.MaxDurationSeconds != 900 || got.MaxIterations != 4 ||
		got.MaxToolCalls != 12 || got.MaxModelCalls != 8 ||
		got.MaxConcurrency != 1 || got.MaxOutputBytes != 8<<20 {
		t.Fatalf("out-of-range values were not bounded by defaults: %+v", got)
	}
}
