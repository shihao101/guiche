package runtime

import (
	"encoding/json"
	"testing"
)


func TestExecutionBudgetFromProfileDoesNotInventResourceLimits(t *testing.T) {
	t.Parallel()
	if got := executionBudgetFromProfile(nil); got != (AgentExecutionBudget{}) {
		t.Fatalf("missing Agent budget configuration must not invent resource ceilings: %+v", got)
	}
	if got := executionBudgetFromProfile(map[string]int64{"max_iterations": 0, "max_output_bytes": 0}); got != (AgentExecutionBudget{}) {
		t.Fatalf("zero Agent budgets must disable resource ceilings: %+v", got)
	}
}


func TestAgentDecisionAndToolLimitsAreUnlimitedWhenUnsetOrZero(t *testing.T) {
	t.Parallel()
	for _, limits := range []map[string]int64{
		nil,
		{"max_iterations": 0, "max_tool_calls": 0},
	} {
		if got := agentDecisionRoundLimit(limits); got != 0 {
			t.Fatalf("decision-round limit = %d; want zero to represent unlimited", got)
		}
		if got := agentToolCallLimit(limits); got != 0 {
			t.Fatalf("tool-call limit = %d; want zero to represent unlimited", got)
		}
	}
}

func TestAgentDecisionAndToolLimitsHonorConfiguredValues(t *testing.T) {
	t.Parallel()
	limits := map[string]int64{"max_iterations": 18, "max_model_calls": 30, "max_tool_calls": 45}
	if got := agentDecisionRoundLimit(limits); got != 18 {
		t.Fatalf("decision-round limit = %d; want configured 18", got)
	}
	if got := agentToolCallLimit(limits); got != 45 {
		t.Fatalf("tool-call limit = %d; want configured 45", got)
	}
}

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

func TestAgentPromptEvidenceCompactionUsesConfiguredBudgets(t *testing.T) {
	results := []agentToolResult{
		{CapabilityKey: "web.probe", Output: json.RawMessage(`{"item":1}`)},
		{CapabilityKey: "AGENT_DELEGATION", Output: json.RawMessage(`{"delegation":1,"evidence":"first"}`)},
		{CapabilityKey: "AGENT_DELEGATION", Output: json.RawMessage(`{"delegation":2,"evidence":"second"}`)},
	}
	limits := map[string]int64{"max_tool_calls": 2, "max_output_bytes": 16}
	compacted := compactAgentToolResults(results, limits)
	if len(compacted) != 2 || compacted[0].CapabilityKey != "AGENT_DELEGATION" {
		t.Fatalf("tool results were not retained according to configured count budget: %+v", compacted)
	}
	var marker map[string]any
	if err := json.Unmarshal(compacted[0].Output, &marker); err != nil || marker["truncated"] != true {
		t.Fatalf("tool output was not compacted according to configured byte budget: output=%s error=%v", compacted[0].Output, err)
	}
	delegations := compactAgentDelegationResults(results, limits)
	if len(delegations) != 2 {
		t.Fatalf("delegation outcomes count=%d; want configured maximum 2", len(delegations))
	}
	if err := json.Unmarshal(delegations[0].Output, &marker); err != nil || marker["truncated"] != true {
		t.Fatalf("delegation evidence was not compacted according to configured byte budget: output=%s error=%v", delegations[0].Output, err)
	}
}

func TestAgentPromptEvidenceCompactionDoesNotApplyHiddenDefaults(t *testing.T) {
	results := make([]agentToolResult, 20)
	for i := range results {
		results[i] = agentToolResult{CapabilityKey: "web.probe", Output: json.RawMessage(`{"evidence":"preserve"}`)}
	}
	compacted := compactAgentToolResults(results, nil)
	if len(compacted) != len(results) {
		t.Fatalf("unconfigured compaction dropped results: got=%d want=%d", len(compacted), len(results))
	}
	for i := range compacted {
		if string(compacted[i].Output) != string(results[i].Output) {
			t.Fatalf("unconfigured compaction changed result %d: %s", i, compacted[i].Output)
		}
	}
}
