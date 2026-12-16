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
		"max_cpu_millis": 60000, "max_memory_bytes": 268435456, "max_disk_bytes": 52428800,
		"max_model_tokens_per_call": 20000, "max_plan_output_tokens": 7000, "max_analysis_output_tokens": 9000,
	})
	if got.MaxDurationSeconds != 180 || got.MaxIterations != 3 ||
		got.MaxToolCalls != 2 || got.MaxModelCalls != 2 ||
		got.MaxConcurrency != 1 || got.MaxOutputBytes != 524288 ||
		got.MaxCPUMillis != 60000 || got.MaxMemoryBytes != 268435456 || got.MaxDiskBytes != 52428800 ||
		got.MaxModelTokensPerCall != 20000 || got.MaxPlanOutputTokens != 7000 || got.MaxAnalysisOutputTokens != 9000 {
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
		"max_cpu_millis": 1 << 40, "max_memory_bytes": 1 << 40, "max_disk_bytes": 1 << 40,
		"max_model_tokens_per_call": 1 << 40, "max_plan_output_tokens": 1 << 40, "max_analysis_output_tokens": 1 << 40,
	})
	if got.MaxDurationSeconds != 999999 || got.MaxIterations != 999 ||
		got.MaxToolCalls != 999 || got.MaxModelCalls != 999 ||
		got.MaxConcurrency != 99 || got.MaxOutputBytes != 1<<40 ||
		got.MaxCPUMillis != 1<<40 || got.MaxMemoryBytes != 1<<40 || got.MaxDiskBytes != 1<<40 ||
		got.MaxModelTokensPerCall != 1<<40 || got.MaxPlanOutputTokens != 1<<40 || got.MaxAnalysisOutputTokens != 1<<40 {
		t.Fatalf("configured values were unexpectedly capped in code: %+v", got)
	}
}

func TestMergeAgentBudgetDefaultsUsesOperatorConfiguration(t *testing.T) {
	profile := map[string]int64{
		"max_iterations": 2,
		"max_tool_calls": 3,
		"max_model_calls": 4,
		"profile_extension": 7,
	}
	configured := map[string]int64{
		"max_iterations": 30,
		"max_tool_calls": 60,
		"max_model_calls": 24,
	}
	got := mergeAgentBudgetDefaults(profile, configured)
	if got["max_iterations"] != 30 || got["max_tool_calls"] != 60 ||
		got["max_model_calls"] != 24 || got["profile_extension"] != 7 {
		t.Fatalf("merged budget defaults = %#v; configured values must override profile defaults", got)
	}
}

func TestMergeRunBudgetsUsesOperatorConfiguration(t *testing.T) {
	got := mergeRunBudgets(map[string]int64{"MODEL_CALLS": 100, "AGENT_DEPTH": 2},
		map[string]int64{"MODEL_CALLS": 500, "AGENT_DEPTH": 6})
	if got["MODEL_CALLS"] != 500 || got["AGENT_DEPTH"] != 6 {
		t.Fatalf("merged Run budgets = %#v", got)
	}
}
