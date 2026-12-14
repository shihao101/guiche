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
