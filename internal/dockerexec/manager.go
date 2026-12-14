package dockerexec

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	uuidPattern = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)
	hostLabelPattern = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?package dockerexec

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	uuidPattern = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)
	hostLabelPattern = )
)

type Manager struct {
	config Config
	engine Engine
	readyMu sync.Mutex
	ready bool
}

func NewManager(config Config) (*Manager, error) {
	if err := config.Validate(); err != nil { return nil, err }
	engine, err := NewHTTPDockerEngine(config.SocketPath)
	if err != nil { return nil, err }
	return NewManagerWithEngine(config, engine)
}

func NewManagerWithEngine(config Config, engine Engine) (*Manager, error) {
	if err := config.Validate(); err != nil { return nil, err }
	if engine == nil { return nil, errors.New("Docker Engine adapter is required") }
	absoluteWorkRoot, err := filepath.Abs(config.WorkRoot)
	if err != nil { return nil, fmt.Errorf("resolve Kali work root: %w", err) }
	config.WorkRoot = absoluteWorkRoot
	if err := os.MkdirAll(config.WorkRoot, 0700); err != nil { return nil, fmt.Errorf("create Kali work root: %w", err) }
	info, err := os.Lstat(config.WorkRoot)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, fmt.Errorf("%w: Kali work root must be a real directory", ErrInvalidConfig)
	}
	if err := os.Chmod(config.WorkRoot, 0700); err != nil { return nil, fmt.Errorf("secure Kali work root: %w", err) }
	return &Manager{config: config, engine: engine}, nil
}

// Execute runs only the fixed, source-controlled TCP service fingerprint profile.
// No Agent-authored shell command or executable name is accepted.
func (m *Manager) Execute(ctx context.Context, input ExecutionInput) (ExecutionResult, error) {
	if m == nil || m.engine == nil { return ExecutionResult{}, ErrDisabled }
	if err := validateExecution(input); err != nil { return ExecutionResult{}, err }
	command, target, err := buildCommand(input.ToolKey, input.Target)
	if err != nil { return ExecutionResult{}, err }

	started := time.Now().UTC()
	runCtx, cancel := context.WithTimeout(ctx, m.config.ExecutionTimeout)
	defer cancel()
	if err := m.ensureRuntime(runCtx); err != nil { return ExecutionResult{}, err }

	workspace, err := os.MkdirTemp(m.config.WorkRoot, "gq-task-")
	if err != nil { return ExecutionResult{}, fmt.Errorf("create isolated Kali workspace: %w", err) }
	defer func(){ _ = os.RemoveAll(workspace) }()
	inputPath, outputPath := filepath.Join(workspace, "input"), filepath.Join(workspace, "output")
	if err := os.Mkdir(inputPath, 0700); err != nil { return ExecutionResult{}, err }
	if err := os.Mkdir(outputPath, 0700); err != nil { return ExecutionResult{}, err }

	labels := map[string]string{
		"com.guiche.managed": "true",
		"com.guiche.project_id": input.ProjectID,
		"com.guiche.engagement_id": input.EngagementID,
		"com.guiche.task_id": input.TaskID,
		"com.guiche.agent_run_id": input.AgentRunID,
		"com.guiche.request_id": input.RequestID,
		"com.guiche.tool_key": input.ToolKey,
	}
	containerName := "gq-" + strings.ReplaceAll(input.RequestID, "-", "")[:20]
	containerID, err := m.engine.CreateContainer(runCtx, ContainerCreate{
		Name: containerName, Image: m.config.ImageReference, Command: command,
		Environment: m.environment(), Labels: labels, Network: m.config.NetworkName,
		WorkingDirectory: "/tmp", User: "1000:1000",
		MemoryBytes: m.config.MemoryBytes, NanoCPUs: m.config.NanoCPUs, PidsLimit: m.config.PidsLimit,
		InputPath: inputPath, OutputPath: outputPath,
	})
	if err != nil { return ExecutionResult{}, fmt.Errorf("create isolated Kali container: %w", err) }
	result := ExecutionResult{
		ToolKey: input.ToolKey, Target: target, ContainerID: containerID, StartedAt: started,
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cleanupCancel()
		_ = m.engine.RemoveContainer(cleanupCtx, containerID)
	}()

	if err := m.engine.StartContainer(runCtx, containerID); err != nil {
		return result, fmt.Errorf("start isolated Kali container: %w", err)
	}
	exitCode, err := m.engine.WaitContainer(runCtx, containerID)
	if err != nil {
		stopCtx, stopCancel := context.WithTimeout(context.Background(), time.Duration(m.config.StopTimeoutSeconds+3)*time.Second)
		_ = m.engine.StopContainer(stopCtx, containerID, m.config.StopTimeoutSeconds)
		stopCancel()
		return result, fmt.Errorf("wait for Kali tool process: %w", err)
	}
	stdout, stderr, err := m.engine.ContainerLogs(runCtx, containerID, m.config.OutputLimit)
	if err != nil { return result, err }
	if int64(len(stdout)+len(stderr)) > m.config.OutputLimit { return result, ErrOutputLimit }
	result.ExitCode = exitCode
	result.Stdout = string(stdout)
	result.Stderr = string(stderr)
	result.CompletedAt = time.Now().UTC()
	result.Duration = result.CompletedAt.Sub(started)
	return result, nil
}

func (m *Manager) ensureRuntime(ctx context.Context) error {
	m.readyMu.Lock()
	defer m.readyMu.Unlock()
	if m.ready { return nil }
	if err := m.engine.EnsureNetwork(ctx, m.config.NetworkName); err != nil {
		return fmt.Errorf("ensure isolated Kali bridge network: %w", err)
	}
	if err := m.engine.EnsureImage(ctx, m.config.ImageReference); err != nil {
		return fmt.Errorf("ensure pinned Kali image: %w", err)
	}
	m.ready = true
	return nil
}

func (m *Manager) environment() []string {
	values := []string{"HOME=/tmp", "TMPDIR=/tmp", "TZ=UTC"}
	if m.config.HTTPProxy != "" { values = append(values, "HTTP_PROXY="+m.config.HTTPProxy, "http_proxy="+m.config.HTTPProxy) }
	if m.config.HTTPSProxy != "" { values = append(values, "HTTPS_PROXY="+m.config.HTTPSProxy, "https_proxy="+m.config.HTTPSProxy) }
	if m.config.AllProxy != "" { values = append(values, "ALL_PROXY="+m.config.AllProxy, "all_proxy="+m.config.AllProxy) }
	if m.config.NoProxy != "" { values = append(values, "NO_PROXY="+m.config.NoProxy, "no_proxy="+m.config.NoProxy) }
	return values
}

func validateExecution(input ExecutionInput) error {
	for _, id := range []string{input.RequestID, input.ProjectID, input.EngagementID, input.TaskID, input.AgentRunID} {
		if !uuidPattern.MatchString(id) { return ErrInvalidExecution }
	}
	if input.ToolKey == "" || len(input.ToolKey) > 120 || strings.ContainsAny(input.ToolKey, "\r\n") ||
		strings.TrimSpace(input.Target) != input.Target || input.Target == "" || len(input.Target) > 253 {
		return ErrInvalidExecution
	}
	return nil
}

func buildCommand(toolKey, target string) ([]string, string, error) {
	if toolKey != "builtin.kali.nmap_tcp_fingerprint" { return nil, "", ErrInvalidExecution }
	normalized := strings.TrimSuffix(strings.ToLower(target), ".")
	if ip := net.ParseIP(target); ip != nil { normalized = ip.String() } else {
		if normalized == "" || len(normalized) > 253 || strings.ContainsAny(normalized, "/?#@:*") { return nil, "", ErrInvalidExecution }
		for _, label := range strings.Split(normalized, ".") {
			if label == "" || len(label) > 63 || !hostLabelPattern.MatchString(label) { return nil, "", ErrInvalidExecution }
		}
	}
	command := []string{"nmap", "-n", "-Pn", "-sT", "-sV", "-T3", "--top-ports", "100", "--max-retries", "1", "--host-timeout", "25s", "--reason", "-oX", "-", normalized}
	return command, normalized, nil
}
