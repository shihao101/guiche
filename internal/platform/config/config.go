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
}

type lookupEnv func(string) (string, bool)

// Load reads and validates process environment settings.
func Load() (Config, error) {
	return LoadFromLookup(os.LookupEnv)
}

// LoadFromLookup makes environment parsing deterministic and testable.
func LoadFromLookup(lookup lookupEnv) (Config, error) {
	cfg := Config{
		Environment:         valueOr(lookup, "GQ_ENV", "development"),
		ServiceName:         valueOr(lookup, "GQ_SERVICE_NAME", "guiche-api"),
		Version:             valueOr(lookup, "GQ_VERSION", "dev"),
		BuildID:             valueOr(lookup, "GQ_BUILD_ID", "local"),
		HTTPAddr:            valueOr(lookup, "GQ_HTTP_ADDR", "127.0.0.1:8080"),
		DatabaseURL:         valueOr(lookup, "GQ_DATABASE_URL", ""),
		ProjectStorageRoots: filepath.SplitList(valueOr(lookup, "GQ_PROJECT_STORAGE_ROOTS", "./data/projects")),
		AuthHMACKey:         []byte(valueOr(lookup, "GQ_AUTH_HMAC_KEY", "")),
		ModelEncryptionKey:  decodeHexSecret(valueOr(lookup, "GQ_MODEL_ENCRYPTION_KEY_HEX", "")),
		CookieSecure:        cfgCookieSecure(lookup, valueOr(lookup, "GQ_ENV", "development") == "production"),
		ReadHeaderTimeout:   5 * time.Second,
		ReadTimeout:         15 * time.Second,
		WriteTimeout:        30 * time.Second,
		IdleTimeout:         60 * time.Second,
		ShutdownTimeout:     20 * time.Second,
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


// decodeHexSecret decodes an optional hexadecimal key without echoing its value.
func decodeHexSecret(value string) []byte {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	decoded, err := hex.DecodeString(strings.TrimSpace(value))
	if err != nil {
		return nil
	}
	return decoded
}
