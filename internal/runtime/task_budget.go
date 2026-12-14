package runtime

type AgentExecutionBudget struct {
	MaxDurationSeconds int
	MaxIterations      int
	MaxToolCalls       int
	MaxModelCalls      int
	MaxRetries         int
	MaxConcurrency     int
	MaxOutputBytes     int64
}

func executionBudgetFromProfile(defaults map[string]int64) AgentExecutionBudget {
	budget := AgentExecutionBudget{
		MaxDurationSeconds: 900,
		MaxIterations:      4,
		MaxToolCalls:       12,
		MaxModelCalls:      8,
		MaxRetries:         2,
		MaxConcurrency:     1,
		MaxOutputBytes:     8 << 20,
	}
	if defaults == nil {
		return budget
	}
	if value := defaults["max_duration_seconds"]; value > 0 && value <= 3600 {
		budget.MaxDurationSeconds = int(value)
	}
	if value, ok := defaults["max_iterations"]; ok && value >= 0 && value <= 50 {
		budget.MaxIterations = int(value)
	}
	if value, ok := defaults["max_tool_calls"]; ok && value >= 0 && value <= 100 {
		budget.MaxToolCalls = int(value)
	}
	if value := defaults["max_model_calls"]; value > 0 && value <= 64 {
		budget.MaxModelCalls = int(value)
	}
	if value, ok := defaults["max_retries"]; ok && value >= 0 && value <= 10 {
		budget.MaxRetries = int(value)
	}
	if value := defaults["max_concurrency"]; value > 0 && value <= 8 {
		budget.MaxConcurrency = int(value)
	}
	if value := defaults["max_output_bytes"]; value > 0 && value <= 10<<20 {
		budget.MaxOutputBytes = value
	}
	return budget
}
