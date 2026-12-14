package dockerexec

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	networkNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,62}$`)
	digestPattern = regexp.MustCompile(`^(?:sha256:[a-fA-F0-9]{64}|[^\s@]+@sha256:[a-fA-F0-9]{64})$`)
)

func ConfigFromEnvironment() (Config, error) {
	image := strings.TrimSpace(os.Getenv("GQ_KALI_IMAGE"))
	if image == "" { return Config{}, ErrDisabled }
	cfg := Config{
		SocketPath: strings.TrimSpace(envOr("GQ_DOCKER_SOCKET", "/var/run/docker.sock")),
		ImageReference: image,
		NetworkName: strings.TrimSpace(envOr("GQ_KALI_NETWORK", "guiche-egress")),
		WorkRoot: strings.TrimSpace(envOr("GQ_KALI_WORK_ROOT", "./data/execution")),
		HTTPProxy: strings.TrimSpace(os.Getenv("GQ_HTTP_PROXY")),
		HTTPSProxy: strings.TrimSpace(os.Getenv("GQ_HTTPS_PROXY")),
		AllProxy: strings.TrimSpace(os.Getenv("GQ_ALL_PROXY")),
		NoProxy: strings.TrimSpace(os.Getenv("GQ_NO_PROXY")),
		MemoryBytes: int64Env("GQ_KALI_MEMORY_BYTES", 1073741824),
		NanoCPUs: int64Env("GQ_KALI_NANO_CPUS", 1000000000),
		PidsLimit: int64Env("GQ_KALI_PIDS_LIMIT", 256),
		OutputLimit: int64Env("GQ_KALI_OUTPUT_LIMIT_BYTES", 262144),
		ExecutionTimeout: durationEnv("GQ_KALI_EXECUTION_TIMEOUT", 90*time.Second),
		StopTimeoutSeconds: int(int64Env("GQ_KALI_STOP_TIMEOUT_SECONDS", 5)),
	}
	if err := cfg.Validate(); err != nil { return Config{}, err }
	return cfg, nil
}

func (c Config) Validate() error {
	if !filepath.IsAbs(c.SocketPath) || !digestPattern.MatchString(c.ImageReference) ||
		!networkNamePattern.MatchString(c.NetworkName) || c.WorkRoot == "" ||
		(c.NetworkName == "host" || c.NetworkName == "none") {
		return ErrInvalidConfig
	}
	if !filepath.IsAbs(c.WorkRoot) {
		absolute, err := filepath.Abs(c.WorkRoot)
		if err != nil { return fmt.Errorf("%w: resolve work root: %v", ErrInvalidConfig, err) }
		c.WorkRoot = absolute
	}
	if c.MemoryBytes < 134217728 || c.MemoryBytes > 17179869184 ||
		c.NanoCPUs < 250000000 || c.NanoCPUs > 8000000000 ||
		c.PidsLimit < 32 || c.PidsLimit > 4096 ||
		c.OutputLimit < 1024 || c.OutputLimit > 4194304 ||
		c.ExecutionTimeout < 5*time.Second || c.ExecutionTimeout > 15*time.Minute ||
		c.StopTimeoutSeconds < 1 || c.StopTimeoutSeconds > 30 {
		return ErrInvalidConfig
	}
	for name, proxy := range map[string]string{
		"GQ_HTTP_PROXY": c.HTTPProxy, "GQ_HTTPS_PROXY": c.HTTPSProxy, "GQ_ALL_PROXY": c.AllProxy,
	} {
		if proxy == "" { continue }
		parsed, err := url.Parse(proxy)
		if err != nil || parsed.Hostname() == "" ||
			(parsed.Scheme != "http" && parsed.Scheme != "https" && parsed.Scheme != "socks5" && parsed.Scheme != "socks5h") {
			return fmt.Errorf("%w: %s must be an HTTP(S) or SOCKS5 proxy URL", ErrInvalidConfig, name)
		}
	}
	if strings.ContainsAny(c.NoProxy, "\r\n") { return ErrInvalidConfig }
	return nil
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" { return value }
	return fallback
}
func int64Env(key string, fallback int64) int64 {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" { return fallback }
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil { return fallback }
	return value
}
func durationEnv(key string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" { return fallback }
	value, err := time.ParseDuration(raw)
	if err != nil { return fallback }
	return value
}
