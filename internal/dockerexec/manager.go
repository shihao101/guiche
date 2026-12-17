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
	"strconv"
	"sync"
	"time"
)

var (
	uuidPattern = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)
	hostLabelPattern = regexp.MustCompile(`^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
)

type Manager struct {
	config Config
	engine Engine
	lookupIPv4 func(context.Context, string) ([]net.IP, error)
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
	return &Manager{
		config: config,
		engine: engine,
		lookupIPv4: func(ctx context.Context, host string) ([]net.IP, error) {
			return net.DefaultResolver.LookupIP(ctx, "ip4", host)
		},
	}, nil
}

// Prepare resolves an authorized domain to exactly one IPv4 address before
// the database authorization check. Nmap receives only this pinned address,
// preventing in-container re-resolution and DNS rebinding between policy
// evaluation and the network connection.
func (m *Manager) Prepare(ctx context.Context, input ExecutionInput) (ExecutionInput, error) {
	if m == nil || m.engine == nil {
		return ExecutionInput{}, ErrDisabled
	}
	if err := validateExecutionRequest(input); err != nil {
		return ExecutionInput{}, err
	}
	targetType, normalizedTarget, err := parseAuthorizedTargetRef(input.TargetRef, input.Target)
	if err != nil {
		return ExecutionInput{}, err
	}
	if targetType == "IP" {
		input.ResolvedIP = normalizedTarget
		return input, nil
	}
	if m.lookupIPv4 == nil {
		return ExecutionInput{}, errors.New("Executor IPv4 resolver is unavailable")
	}
	addresses, err := m.lookupIPv4(ctx, normalizedTarget)
	if err != nil {
		return ExecutionInput{}, fmt.Errorf("resolve authorized domain to IPv4: %w", err)
	}
	unique := make(map[string]struct{})
	for _, address := range addresses {
		ipv4 := address.To4()
		if ipv4 == nil || ipv4.IsUnspecified() || ipv4.IsMulticast() {
			continue
		}
		unique[ipv4.String()] = struct{}{}
	}
	if len(unique) != 1 {
		return ExecutionInput{}, fmt.Errorf("%w: domain must resolve to exactly one usable IPv4 address; authorize a specific IP when the name is multi-address or ambiguous", ErrInvalidExecution)
	}
	for resolved := range unique {
		input.ResolvedIP = resolved
	}
	return input, nil
}

// Execute runs one authorized TCP or UDP fingerprint assessment with AI-selected,
// schema-validated port and scan settings. Executable and argv construction
// remain source-controlled; no arbitrary command or Nmap script is accepted.
func (m *Manager) Execute(ctx context.Context, input ExecutionInput) (ExecutionResult, error) {
	if m == nil || m.engine == nil { return ExecutionResult{}, ErrDisabled }
	if err := validatePreparedExecution(input); err != nil { return ExecutionResult{}, err }
	command, commandTarget, err := buildCommandWithOptions(input)
	if err != nil { return ExecutionResult{}, err }

	started := time.Now().UTC()
	runCtx := ctx
	cancel := func() {}
	if timeout := effectiveExecutionTimeout(m.config.ExecutionTimeout, input.MaxDurationSeconds); timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, timeout)
	}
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
	capabilities := []string(nil)
	if input.ToolKey == BuiltinKaliUDPToolKey {
		// Nmap UDP raw probes need NET_RAW; TCP connect scans receive no extra capability.
		capabilities = []string{"NET_RAW"}
	}
	containerID, err := m.engine.CreateContainer(runCtx, ContainerCreate{
		Name: containerName, Image: m.config.ImageReference, Command: command,
		Capabilities: capabilities,
		Environment: m.environment(), Labels: labels, Network: m.config.NetworkName,
		WorkingDirectory: "/tmp", User: "1000:1000",
		MemoryBytes: m.config.MemoryBytes, NanoCPUs: m.config.NanoCPUs, PidsLimit: m.config.PidsLimit,
		InputPath: inputPath, OutputPath: outputPath,
	})
	if err != nil { return ExecutionResult{}, fmt.Errorf("create isolated Kali container: %w", err) }
	result := ExecutionResult{
		ToolKey: input.ToolKey, Transport: map[bool]string{true:"UDP",false:"TCP"}[input.ToolKey == BuiltinKaliUDPToolKey],
		Ports: input.Ports, ServiceDetection: input.ServiceDetection,
		TimingTemplate: input.TimingTemplate, MaxRetries: input.MaxRetries,
		HostTimeoutSeconds: input.HostTimeoutSeconds, Target: input.Target, ResolvedIP: commandTarget,
		ContainerID: containerID, StartedAt: started,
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
	outputLimit := effectiveOutputLimit(m.config.OutputLimit, input.MaxOutputBytes)
	stdout, stderr, err := m.engine.ContainerLogs(runCtx, containerID, outputLimit)
	if err != nil { return result, err }
	if outputLimit > 0 && int64(len(stdout)+len(stderr)) > outputLimit { return result, ErrOutputLimit }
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


func kaliToolRiskClass(input ExecutionInput) (string, bool) {
	switch {
	case input.ToolKey == BuiltinKaliToolKey && input.CapabilityKey == "web.tcp_service_fingerprint":
		return "R1", true
	case input.ToolKey == BuiltinKaliUDPToolKey && input.CapabilityKey == "web.udp_service_fingerprint":
		return "R1", true
	default:
		return "", false
	}
}

func validateExecutionRequest(input ExecutionInput) error {
	for _, id := range []string{
		input.RequestID, input.ToolRunID, input.PolicyDecisionID,
		input.ProjectID, input.EngagementID, input.TaskID, input.AgentRunID,
	} {
		if !uuidPattern.MatchString(id) {
			return ErrInvalidExecution
		}
	}
	if _, ok := kaliToolRiskClass(input); !ok ||
		strings.TrimSpace(input.Target) != input.Target || input.Target == "" || len(input.Target) > 253 {
		return ErrInvalidExecution
	}
	var portErr error
	if input.ToolKey == BuiltinKaliUDPToolKey {
		_, portErr = normalizeUDPPortExpression(input.Ports)
	} else {
		_, portErr = normalizeTCPPortExpression(input.Ports)
	}
	if portErr != nil {
		return ErrInvalidExecution
	}
	if input.TimingTemplate != nil && (*input.TimingTemplate < 0 || *input.TimingTemplate > 5) {
		return ErrInvalidExecution
	}
	if input.MaxRetries != nil && *input.MaxRetries < 0 {
		return ErrInvalidExecution
	}
	if input.HostTimeoutSeconds < 0 || input.MaxDurationSeconds < 0 || input.MaxOutputBytes < 0 {
		return ErrInvalidExecution
	}
	if _, _, err := parseAuthorizedTargetRef(input.TargetRef, input.Target); err != nil {
		return ErrInvalidExecution
	}
	return nil
}

func validatePreparedExecution(input ExecutionInput) error {
	if err := validateExecutionRequest(input); err != nil {
		return err
	}
	resolved := net.ParseIP(input.ResolvedIP)
	if resolved == nil || resolved.To4() == nil || resolved.IsUnspecified() || resolved.IsMulticast() {
		return ErrInvalidExecution
	}
	targetType, normalizedTarget, err := parseAuthorizedTargetRef(input.TargetRef, input.Target)
	if err != nil {
		return err
	}
	if targetType == "IP" && resolved.To4().String() != normalizedTarget {
		return ErrInvalidExecution
	}
	return nil
}

func NormalizeTCPPortExpression(expression string) (string, error) {
	return normalizeTCPPortExpression(expression)
}

func normalizeTCPPortExpression(expression string) (string, error) {
	return normalizePortExpression(expression, "TCP")
}

func normalizeUDPPortExpression(expression string) (string, error) {
	return normalizePortExpression(expression, "UDP")
}

// NormalizeUDPPortExpression validates an AI-selected UDP port expression
// without accepting a TCP transport prefix.
func NormalizeUDPPortExpression(expression string) (string, error) {
	return normalizeUDPPortExpression(expression)
}

func normalizePortExpression(expression, transport string) (string, error) {
	if expression == "all" {
		return "-", nil
	}
	value := expression
	if strings.HasPrefix(value, "T:") || strings.HasPrefix(value, "U:") {
		prefix := value[:2]
		if (prefix == "T:" && transport != "TCP") || (prefix == "U:" && transport != "UDP") {
			return "", ErrInvalidExecution
		}
		value = value[2:]
	}
	if value == "" || strings.TrimSpace(value) != value || strings.ContainsAny(value, " \t\r\n") {
		return "", ErrInvalidExecution
	}
	for _, item := range strings.Split(value, ",") {
		if item == "" || strings.Count(item, "-") > 1 {
			return "", ErrInvalidExecution
		}
		parts := strings.Split(item, "-")
		start, err := strconv.Atoi(parts[0])
		if err != nil || start < 1 || start > 65535 {
			return "", ErrInvalidExecution
		}
		end := start
		if len(parts) == 2 {
			end, err = strconv.Atoi(parts[1])
			if err != nil || end < start || end > 65535 {
				return "", ErrInvalidExecution
			}
		}
	}
	return value, nil
}

func buildCommandWithOptions(input ExecutionInput) ([]string, string, error) {
	if _, ok := kaliToolRiskClass(input); !ok {
		return nil, "", ErrInvalidExecution
	}
	ip := net.ParseIP(input.ResolvedIP)
	if ip == nil || ip.To4() == nil || ip.IsUnspecified() || ip.IsMulticast() {
		return nil, "", ErrInvalidExecution
	}
	transport := "TCP"
	transportFlag := "-sT"
	if input.ToolKey == BuiltinKaliUDPToolKey {
		transport, transportFlag = "UDP", "-sU"
	}
	ports, err := normalizePortExpression(input.Ports, transport)
	if err != nil {
		return nil, "", err
	}
	normalized := ip.To4().String()
	command := []string{"nmap", "-n", "-Pn", transportFlag, "-p", ports}
	if input.ServiceDetection {
		command = append(command, "-sV")
	}
	if input.TimingTemplate != nil {
		command = append(command, "-T"+strconv.Itoa(*input.TimingTemplate))
	}
	if input.MaxRetries != nil {
		command = append(command, "--max-retries", strconv.FormatInt(*input.MaxRetries, 10))
	}
	if input.HostTimeoutSeconds > 0 {
		command = append(command, "--host-timeout", strconv.FormatInt(input.HostTimeoutSeconds, 10)+"s")
	}
	command = append(command, "--reason", "-oX", "-", normalized)
	return command, normalized, nil
}


func effectiveExecutionTimeout(configured time.Duration, requestedSeconds int64) time.Duration {
	requested := time.Duration(0)
	if requestedSeconds > 0 {
		maxSeconds := int64((1<<63 - 1) / int64(time.Second))
		if requestedSeconds > maxSeconds {
			requested = time.Duration(1<<63 - 1)
		} else {
			requested = time.Duration(requestedSeconds) * time.Second
		}
	}
	if configured <= 0 { return requested }
	if requested <= 0 || configured < requested { return configured }
	return requested
}

func effectiveOutputLimit(configured, requested int64) int64 {
	if configured <= 0 { return requested }
	if requested <= 0 || configured < requested { return configured }
	return requested
}
