package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoadFromLookupDefaults(t *testing.T) {
	t.Parallel()
	cfg, err := LoadFromLookup(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatalf("LoadFromLookup() error = %v", err)
	}
	if cfg.HTTPAddr != "127.0.0.1:8080" {
		t.Fatalf("HTTPAddr = %q, want loopback default", cfg.HTTPAddr)
	}
	if cfg.ShutdownTimeout != 20*time.Second {
		t.Fatalf("ShutdownTimeout = %s, want 20s", cfg.ShutdownTimeout)
	}
	if len(cfg.AgentBudgetDefaults) != 0 || len(cfg.RuntimeBudgetDefaults) != 0 || len(cfg.ToolBudgetDefaults) != 0 {
		t.Fatalf("resource budgets must be unlimited unless explicitly configured: agent=%#v runtime=%#v tool=%#v", cfg.AgentBudgetDefaults, cfg.RuntimeBudgetDefaults, cfg.ToolBudgetDefaults)
	}
}

func TestLoadFromLookupRejectsInvalidEnvironment(t *testing.T) {
	t.Parallel()
	_, err := LoadFromLookup(mapLookup(map[string]string{"GQ_ENV": "prod"}))
	if err == nil || !strings.Contains(err.Error(), "GQ_ENV") {
		t.Fatalf("expected GQ_ENV validation error, got %v", err)
	}
}

func TestLoadFromLookupRejectsInvalidDuration(t *testing.T) {
	t.Parallel()
	_, err := LoadFromLookup(mapLookup(map[string]string{"GQ_READ_TIMEOUT": "soon"}))
	if err == nil || !strings.Contains(err.Error(), "GQ_READ_TIMEOUT") {
		t.Fatalf("expected duration validation error, got %v", err)
	}
}

func TestConfiguredBindingAddressIsPreserved(t *testing.T) {
	t.Parallel()
	cfg, err := LoadFromLookup(mapLookup(map[string]string{"GQ_HTTP_ADDR": "0.0.0.0:8080"}))
	if err != nil {
		t.Fatalf("parsing explicitly configured bind address: %v", err)
	}
	if cfg.HTTPAddr != "0.0.0.0:8080" {
		t.Fatalf("HTTPAddr = %q", cfg.HTTPAddr)
	}
}

func mapLookup(values map[string]string) lookupEnv {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}

func TestLoadFromLookupAllowsAgentBudgetOverrides(t *testing.T) {
	t.Parallel()
	cfg, err := LoadFromLookup(mapLookup(map[string]string{
		"GQ_AGENT_MAX_ITERATIONS": "24",
		"GQ_AGENT_MAX_TOOL_CALLS": "80",
		"GQ_AGENT_MAX_MODEL_CALLS": "40",
		"GQ_AGENT_MAX_CPU_MILLIS": "500000",
		"GQ_AGENT_MAX_MEMORY_BYTES": "1073741824",
		"GQ_AGENT_MAX_DISK_BYTES": "2147483648",
		"GQ_AGENT_MAX_MODEL_TOKENS_PER_CALL": "24000",
		"GQ_AGENT_MAX_PLAN_OUTPUT_TOKENS": "8000",
		"GQ_AGENT_MAX_ANALYSIS_OUTPUT_TOKENS": "10000",
	}))
	if err != nil {
		t.Fatalf("LoadFromLookup() error = %v", err)
	}
	if cfg.AgentBudgetDefaults["max_iterations"] != 24 ||
		cfg.AgentBudgetDefaults["max_tool_calls"] != 80 ||
		cfg.AgentBudgetDefaults["max_model_calls"] != 40 ||
		cfg.AgentBudgetDefaults["max_cpu_millis"] != 500000 ||
		cfg.AgentBudgetDefaults["max_memory_bytes"] != 1073741824 ||
		cfg.AgentBudgetDefaults["max_disk_bytes"] != 2147483648 ||
		cfg.AgentBudgetDefaults["max_model_tokens_per_call"] != 24000 ||
		cfg.AgentBudgetDefaults["max_plan_output_tokens"] != 8000 ||
		cfg.AgentBudgetDefaults["max_analysis_output_tokens"] != 10000 {
		t.Fatalf("Agent budget overrides not applied: %#v", cfg.AgentBudgetDefaults)
	}
}


func TestLoadFromLookupAllowsZeroToDisableResourceBudgets(t *testing.T) {
	t.Parallel()
	cfg, err := LoadFromLookup(mapLookup(map[string]string{
		"GQ_AGENT_MAX_ITERATIONS": "0",
		"GQ_AGENT_MAX_TOOL_CALLS": "0",
		"GQ_RUNTIME_MAX_AGENT_DEPTH": "0",
		"GQ_RUNTIME_MAX_CONCURRENCY": "0",
		"GQ_TOOL_MAX_DURATION_SECONDS": "0",
		"GQ_TOOL_MAX_OUTPUT_BYTES": "0",
	}))
	if err != nil {
		t.Fatalf("zero budget should disable the configured limit: %v", err)
	}
	if cfg.AgentBudgetDefaults["max_iterations"] != 0 || cfg.AgentBudgetDefaults["max_tool_calls"] != 0 ||
		cfg.RuntimeBudgetDefaults["AGENT_DEPTH"] != 0 || cfg.RuntimeBudgetDefaults["CONCURRENCY"] != 0 ||
		cfg.ToolBudgetDefaults["max_duration_seconds"] != 0 || cfg.ToolBudgetDefaults["max_output_bytes"] != 0 {
		t.Fatalf("zero budget values were not preserved: agent=%#v runtime=%#v tool=%#v", cfg.AgentBudgetDefaults, cfg.RuntimeBudgetDefaults, cfg.ToolBudgetDefaults)
	}
}


func TestLoadFromLookupParsesToolExecutionBudgetOverrides(t *testing.T) {
	t.Parallel()
	cfg, err := LoadFromLookup(mapLookup(map[string]string{
		"GQ_TOOL_MAX_DURATION_SECONDS": "3600",
		"GQ_TOOL_MAX_OUTPUT_BYTES": "1073741824",
	}))
	if err != nil {
		t.Fatalf("LoadFromLookup() error = %v", err)
	}
	if cfg.ToolBudgetDefaults["max_duration_seconds"] != 3600 ||
		cfg.ToolBudgetDefaults["max_output_bytes"] != 1073741824 {
		t.Fatalf("Tool budget overrides not applied: %#v", cfg.ToolBudgetDefaults)
	}
}

func TestLoadFromLookupRejectsInvalidAgentBudget(t *testing.T) {
	t.Parallel()
	_, err := LoadFromLookup(mapLookup(map[string]string{"GQ_AGENT_MAX_ITERATIONS": "many"}))
	if err == nil || !strings.Contains(err.Error(), "GQ_AGENT_MAX_ITERATIONS") {
		t.Fatalf("expected Agent budget validation error, got %v", err)
	}
}

func TestLoadFromLookupAllowsRuntimeBudgetOverrides(t *testing.T) {
	t.Parallel()
	cfg, err := LoadFromLookup(mapLookup(map[string]string{
		"GQ_RUNTIME_MAX_TOTAL_SECONDS": "28800",
		"GQ_RUNTIME_MAX_MODEL_CALLS": "400",
		"GQ_RUNTIME_MAX_MODEL_TOKENS": "800000",
		"GQ_RUNTIME_MAX_TOOL_CALLS": "300",
		"GQ_RUNTIME_MAX_AGENT_COUNT": "40",
		"GQ_RUNTIME_MAX_AGENT_DEPTH": "5",
		"GQ_RUNTIME_MAX_REPLAN_COUNT": "20",
		"GQ_RUNTIME_MAX_RETRY_COUNT": "12",
		"GQ_RUNTIME_MAX_CONCURRENCY": "10",
		"GQ_RUNTIME_MAX_OUTPUT_BYTES": "104857600",
		"GQ_RUNTIME_PLANNING_MODEL_TOKENS_PER_CALL": "32000",
		"GQ_RUNTIME_PLANNING_OUTPUT_TOKENS": "12000",
	}))
	if err != nil { t.Fatalf("LoadFromLookup() error = %v", err) }
	if cfg.RuntimeBudgetDefaults["TOTAL_RUNTIME_SECONDS"] != 28800 ||
		cfg.RuntimeBudgetDefaults["MODEL_CALLS"] != 400 ||
		cfg.RuntimeBudgetDefaults["MODEL_TOKENS"] != 800000 ||
		cfg.RuntimeBudgetDefaults["AGENT_DEPTH"] != 5 ||
		cfg.RuntimeBudgetDefaults["OUTPUT_BYTES"] != 104857600 ||
		cfg.RuntimeBudgetDefaults["PLANNING_MODEL_TOKENS_PER_CALL"] != 32000 ||
		cfg.RuntimeBudgetDefaults["PLANNING_OUTPUT_TOKENS"] != 12000 {
		t.Fatalf("Runtime budget overrides not applied: %#v", cfg.RuntimeBudgetDefaults)
	}
}

func TestLoadFromLookupRejectsOutputTokenBudgetAboveReservation(t *testing.T) {
	t.Parallel()
	_, err := LoadFromLookup(mapLookup(map[string]string{
		"GQ_AGENT_MAX_MODEL_TOKENS_PER_CALL": "1000",
		"GQ_AGENT_MAX_PLAN_OUTPUT_TOKENS": "2000",
	}))
	if err == nil || !strings.Contains(err.Error(), "per-phase output token budgets") {
		t.Fatalf("expected Agent output-token consistency error, got %v", err)
	}
	_, err = LoadFromLookup(mapLookup(map[string]string{
		"GQ_RUNTIME_PLANNING_MODEL_TOKENS_PER_CALL": "1000",
		"GQ_RUNTIME_PLANNING_OUTPUT_TOKENS": "2000",
	}))
	if err == nil || !strings.Contains(err.Error(), "GQ_RUNTIME_PLANNING_OUTPUT_TOKENS") {
		t.Fatalf("expected Planner output-token consistency error, got %v", err)
	}
}
