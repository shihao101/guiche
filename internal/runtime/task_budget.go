package runtime

type AgentExecutionBudget struct {
	MaxDurationSeconds int
	MaxIterations      int
	MaxToolCalls       int
	MaxModelCalls      int
	MaxRetries         int
	MaxConcurrency     int
	MaxOutputBytes     int64
	MaxCPUMillis       int64
	MaxMemoryBytes     int64
	MaxDiskBytes       int64
	MaxModelTokensPerCall int64
	MaxPlanOutputTokens int64
	MaxAnalysisOutputTokens int64
}

func executionBudgetFromProfile(defaults map[string]int64) AgentExecutionBudget {
	budget := AgentExecutionBudget{}
	if defaults == nil {
		return budget
	}
	if value, ok := defaults["max_duration_seconds"]; ok && value >= 0 {
		budget.MaxDurationSeconds = int(value)
	}
	if value, ok := defaults["max_iterations"]; ok && value >= 0 {
		budget.MaxIterations = int(value)
	}
	if value, ok := defaults["max_tool_calls"]; ok && value >= 0 {
		budget.MaxToolCalls = int(value)
	}
	if value, ok := defaults["max_model_calls"]; ok && value >= 0 {
		budget.MaxModelCalls = int(value)
	}
	if value, ok := defaults["max_retries"]; ok && value >= 0 {
		budget.MaxRetries = int(value)
	}
	if value, ok := defaults["max_concurrency"]; ok && value >= 0 {
		budget.MaxConcurrency = int(value)
	}
	if value, ok := defaults["max_output_bytes"]; ok && value >= 0 {
		budget.MaxOutputBytes = value
	}
	if value, ok := defaults["max_cpu_millis"]; ok && value >= 0 { budget.MaxCPUMillis = value }
	if value, ok := defaults["max_memory_bytes"]; ok && value >= 0 { budget.MaxMemoryBytes = value }
	if value, ok := defaults["max_disk_bytes"]; ok && value >= 0 { budget.MaxDiskBytes = value }
	if value, ok := defaults["max_model_tokens_per_call"]; ok && value >= 0 { budget.MaxModelTokensPerCall = value }
	if value, ok := defaults["max_plan_output_tokens"]; ok && value >= 0 { budget.MaxPlanOutputTokens = value }
	if value, ok := defaults["max_analysis_output_tokens"]; ok && value >= 0 { budget.MaxAnalysisOutputTokens = value }
	return budget
}

func mergeAgentBudgetDefaults(profileDefaults, configuredDefaults map[string]int64) map[string]int64 {
	merged := make(map[string]int64, len(profileDefaults)+len(configuredDefaults))
	for key, value := range profileDefaults {
		merged[key] = value
	}
	// Operator configuration is authoritative for global Agent budget defaults.
	for key, value := range configuredDefaults {
		merged[key] = value
	}
	return merged
}
