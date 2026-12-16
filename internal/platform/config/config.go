package config

import (
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config contains non-secret settings required to start the Guiche API process.
type Config struct {
	Environment         string
	ServiceName         string
	Version             string
	BuildID             string
	HTTPAddr            string
	DatabaseURL         string
	ProjectStorageRoots []string
	AuthHMACKey         []byte
	ModelEncryptionKey  []byte
	CookieSecure        bool
	ReadHeaderTimeout   time.Duration
	ReadTimeout         time.Duration
	WriteTimeout        time.Duration
	IdleTimeout         time.Duration
	ShutdownTimeout     time.Duration
	AgentBudgetDefaults map[string]int64
	RuntimeBudgetDefaults map[string]int64
	ToolBudgetDefaults map[string]int64
}

type lookupEnv func(string) (string, bool)

// Load reads and validates process environment settings.
func Load() (Config, error) {
	return LoadFromLookup(os.LookupEnv)
}

// LoadFromLookup makes environment parsing deterministic and testable.
func LoadFromLookup(lookup lookupEnv) (Config, error) {
	var modelEncryptionKey []byte
	if raw := valueOr(lookup, "GQ_MODEL_ENCRYPTION_KEY_HEX", ""); raw != "" {
		decoded, err := hex.DecodeString(raw)
		if err != nil || len(decoded) != 32 {
			return Config{}, fmt.Errorf("GQ_MODEL_ENCRYPTION_KEY_HEX must be valid hexadecimal encoding of exactly 32 bytes")
		}
		modelEncryptionKey = decoded
	}
	cfg := Config{
		Environment:         valueOr(lookup, "GQ_ENV", "development"),
		ServiceName:         valueOr(lookup, "GQ_SERVICE_NAME", "guiche-api"),
		Version:             valueOr(lookup, "GQ_VERSION", "dev"),
		BuildID:             valueOr(lookup, "GQ_BUILD_ID", "local"),
		HTTPAddr:            valueOr(lookup, "GQ_HTTP_ADDR", "127.0.0.1:8080"),
		DatabaseURL:         valueOr(lookup, "GQ_DATABASE_URL", ""),
		ProjectStorageRoots: filepath.SplitList(valueOr(lookup, "GQ_PROJECT_STORAGE_ROOTS", "./data/projects")),
		AuthHMACKey:         []byte(valueOr(lookup, "GQ_AUTH_HMAC_KEY", "")),
		ModelEncryptionKey:  modelEncryptionKey,
		CookieSecure:        cfgCookieSecure(lookup, valueOr(lookup, "GQ_ENV", "development") == "production"),
		ReadHeaderTimeout:   5 * time.Second,
		ReadTimeout:         15 * time.Second,
		WriteTimeout:        30 * time.Second,
		IdleTimeout:         60 * time.Second,
		ShutdownTimeout:     20 * time.Second,
		AgentBudgetDefaults: make(map[string]int64),
		RuntimeBudgetDefaults: make(map[string]int64),
		ToolBudgetDefaults: make(map[string]int64),
	}

	budgetSettings := map[string]string{
		"max_duration_seconds": "GQ_AGENT_MAX_DURATION_SECONDS",
		"max_iterations": "GQ_AGENT_MAX_ITERATIONS",
		"max_tool_calls": "GQ_AGENT_MAX_TOOL_CALLS",
		"max_model_calls": "GQ_AGENT_MAX_MODEL_CALLS",
		"max_retries": "GQ_AGENT_MAX_RETRIES",
		"max_concurrency": "GQ_AGENT_MAX_CONCURRENCY",
		"max_output_bytes": "GQ_AGENT_MAX_OUTPUT_BYTES",
		"max_cpu_millis": "GQ_AGENT_MAX_CPU_MILLIS",
		"max_memory_bytes": "GQ_AGENT_MAX_MEMORY_BYTES",
		"max_disk_bytes": "GQ_AGENT_MAX_DISK_BYTES",
		"max_model_tokens_per_call": "GQ_AGENT_MAX_MODEL_TOKENS_PER_CALL",
		"max_plan_output_tokens": "GQ_AGENT_MAX_PLAN_OUTPUT_TOKENS",
		"max_analysis_output_tokens": "GQ_AGENT_MAX_ANALYSIS_OUTPUT_TOKENS",
	}
	for key, envName := range budgetSettings {
		if raw, ok := lookup(envName); ok && strings.TrimSpace(raw) != "" {
			value, parseErr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
			if parseErr != nil || value < 0 {
				return Config{}, fmt.Errorf("%s must be a non-negative integer (zero disables this budget)", envName)
			}
			cfg.AgentBudgetDefaults[key] = value
		}
	}


	 runtimeBudgetSettings := map[string]string{
		"TOTAL_RUNTIME_SECONDS": "GQ_RUNTIME_MAX_TOTAL_SECONDS",
		"MODEL_CALLS": "GQ_RUNTIME_MAX_MODEL_CALLS",
		"MODEL_TOKENS": "GQ_RUNTIME_MAX_MODEL_TOKENS",
		"TOOL_CALLS": "GQ_RUNTIME_MAX_TOOL_CALLS",
		"AGENT_COUNT": "GQ_RUNTIME_MAX_AGENT_COUNT",
		"AGENT_DEPTH": "GQ_RUNTIME_MAX_AGENT_DEPTH",
		"REPLAN_COUNT": "GQ_RUNTIME_MAX_REPLAN_COUNT",
		"RETRY_COUNT": "GQ_RUNTIME_MAX_RETRY_COUNT",
		"CONCURRENCY": "GQ_RUNTIME_MAX_CONCURRENCY",
		"OUTPUT_BYTES": "GQ_RUNTIME_MAX_OUTPUT_BYTES",
		"PLANNING_MODEL_TOKENS_PER_CALL": "GQ_RUNTIME_PLANNING_MODEL_TOKENS_PER_CALL",
		"PLANNING_OUTPUT_TOKENS": "GQ_RUNTIME_PLANNING_OUTPUT_TOKENS",
	}
	for key, envName := range runtimeBudgetSettings {
		if raw, ok := lookup(envName); ok && strings.TrimSpace(raw) != "" {
			value, parseErr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
			if parseErr != nil || value < 0 {
				return Config{}, fmt.Errorf("%s must be a non-negative integer (zero disables this budget)", envName)
			}
			cfg.RuntimeBudgetDefaults[key] = value
		}
	}

	toolBudgetSettings := map[string]string{
		"max_duration_seconds": "GQ_TOOL_MAX_DURATION_SECONDS",
		"max_output_bytes": "GQ_TOOL_MAX_OUTPUT_BYTES",
	}
	for key, envName := range toolBudgetSettings {
		if raw, ok := lookup(envName); ok && strings.TrimSpace(raw) != "" {
			value, parseErr := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
			if parseErr != nil || value < 0 {
				return Config{}, fmt.Errorf("%s must be a non-negative integer (zero disables this budget)", envName)
			}
			cfg.ToolBudgetDefaults[key] = value
		}
	}
	var err error
	if cfg.ReadHeaderTimeout, err = durationOr(lookup, "GQ_READ_HEADER_TIMEOUT", cfg.ReadHeaderTimeout); err != nil {
		return Config{}, err
	}
	if cfg.ReadTimeout, err = durationOr(lookup, "GQ_READ_TIMEOUT", cfg.ReadTimeout); err != nil {
		return Config{}, err
	}
	if cfg.WriteTimeout, err = durationOr(lookup, "GQ_WRITE_TIMEOUT", cfg.WriteTimeout); err != nil {
		return Config{}, err
	}
	if cfg.IdleTimeout, err = durationOr(lookup, "GQ_IDLE_TIMEOUT", cfg.IdleTimeout); err != nil {
		return Config{}, err
	}
	if cfg.ShutdownTimeout, err = durationOr(lookup, "GQ_SHUTDOWN_TIMEOUT", cfg.ShutdownTimeout); err != nil {
		return Config{}, err
	}
	if raw, ok := lookup("GQ_COOKIE_SECURE"); ok && strings.TrimSpace(raw) != "" {
		parsed, parseErr := strconv.ParseBool(strings.TrimSpace(raw))
		if parseErr != nil {
			return Config{}, fmt.Errorf("GQ_COOKIE_SECURE must be a boolean: %w", parseErr)
		}
		cfg.CookieSecure = parsed
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate rejects invalid or unsafe process configuration.
func (c Config) Validate() error {
	switch c.Environment {
	case "development", "test", "staging", "production":
	default:
		return fmt.Errorf("GQ_ENV must be development, test, staging, or production")
	}
	if strings.TrimSpace(c.ServiceName) == "" {
		return fmt.Errorf("GQ_SERVICE_NAME must not be empty")
	}
	if c.AgentBudgetDefaults["max_model_tokens_per_call"] > 0 &&
		(c.AgentBudgetDefaults["max_plan_output_tokens"] > c.AgentBudgetDefaults["max_model_tokens_per_call"] ||
			c.AgentBudgetDefaults["max_analysis_output_tokens"] > c.AgentBudgetDefaults["max_model_tokens_per_call"]) {
		return fmt.Errorf("Agent per-phase output token budgets must not exceed GQ_AGENT_MAX_MODEL_TOKENS_PER_CALL")
	}
	if c.RuntimeBudgetDefaults["PLANNING_MODEL_TOKENS_PER_CALL"] > 0 &&
		c.RuntimeBudgetDefaults["PLANNING_OUTPUT_TOKENS"] > c.RuntimeBudgetDefaults["PLANNING_MODEL_TOKENS_PER_CALL"] {
		return fmt.Errorf("GQ_RUNTIME_PLANNING_OUTPUT_TOKENS must not exceed GQ_RUNTIME_PLANNING_MODEL_TOKENS_PER_CALL")
	}
	if c.RuntimeBudgetDefaults["MODEL_TOKENS"] > 0 &&
		(c.RuntimeBudgetDefaults["PLANNING_MODEL_TOKENS_PER_CALL"] > c.RuntimeBudgetDefaults["MODEL_TOKENS"] ||
			c.AgentBudgetDefaults["max_model_tokens_per_call"] > c.RuntimeBudgetDefaults["MODEL_TOKENS"]) {
		return fmt.Errorf("per-call model token reservations must not exceed GQ_RUNTIME_MAX_MODEL_TOKENS")
	}
	if len(c.ModelEncryptionKey) > 0 && len(c.ModelEncryptionKey) != 32 {
		return fmt.Errorf("GQ_MODEL_ENCRYPTION_KEY_HEX must be a 64-character hex encoding of 32 bytes")
	}
	if strings.TrimSpace(c.Environment) == "production" && len(c.ModelEncryptionKey) != 32 {
		return fmt.Errorf("GQ_MODEL_ENCRYPTION_KEY_HEX is required in production")
	}
	if len(c.AuthHMACKey) > 0 && len(c.AuthHMACKey) < 32 {
		return fmt.Errorf("GQ_AUTH_HMAC_KEY must contain at least 32 bytes")
	}
	if len(c.ProjectStorageRoots) == 0 {
		return fmt.Errorf("GQ_PROJECT_STORAGE_ROOTS must include at least one allowed directory")
	}
	for _, root := range c.ProjectStorageRoots {
		if strings.TrimSpace(root) == "" {
			return fmt.Errorf("GQ_PROJECT_STORAGE_ROOTS contains an empty path")
		}
	}
	if strings.TrimSpace(c.HTTPAddr) == "" {
		return fmt.Errorf("GQ_HTTP_ADDR must not be empty")
	}
	if _, _, err := net.SplitHostPort(c.HTTPAddr); err != nil {
		return fmt.Errorf("GQ_HTTP_ADDR must be host:port: %w", err)
	}

	timeouts := map[string]time.Duration{
		"GQ_READ_HEADER_TIMEOUT": c.ReadHeaderTimeout,
		"GQ_READ_TIMEOUT":        c.ReadTimeout,
		"GQ_WRITE_TIMEOUT":       c.WriteTimeout,
		"GQ_IDLE_TIMEOUT":        c.IdleTimeout,
		"GQ_SHUTDOWN_TIMEOUT":    c.ShutdownTimeout,
	}
	for name, value := range timeouts {
		if value <= 0 {
			return fmt.Errorf("%s must be greater than zero", name)
		}
	}
	return nil
}

func valueOr(lookup lookupEnv, key, fallback string) string {
	if value, ok := lookup(key); ok && strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return fallback
}

func durationOr(lookup lookupEnv, key string, fallback time.Duration) (time.Duration, error) {
	value, ok := lookup(key)
	if !ok || strings.TrimSpace(value) == "" {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(strings.TrimSpace(value))
	if err != nil {
		return 0, fmt.Errorf("%s is not a valid duration: %w", key, err)
	}
	if parsed <= 0 {
		return 0, fmt.Errorf("%s must be greater than zero", key)
	}
	return parsed, nil
}

// cfgCookieSecure defaults to Secure cookies in production while keeping local
// HTTP development usable unless the operator explicitly overrides it.
func cfgCookieSecure(lookup lookupEnv, fallback bool) bool {
	value, ok := lookup("GQ_COOKIE_SECURE")
	if !ok || strings.TrimSpace(value) == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(strings.TrimSpace(value))
	if err != nil {
		return fallback
	}
	return parsed
}
