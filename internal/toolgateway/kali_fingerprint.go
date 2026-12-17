package toolgateway

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/shihao101/guiche/internal/dockerexec"
)

const kaliTCPFingerprintCapability = "web.tcp_service_fingerprint"
const kaliTCPFingerprintTool = "builtin.kali.nmap_tcp_fingerprint"
const kaliUDPFingerprintCapability = "web.udp_service_fingerprint"
const kaliUDPServiceFingerprintTool = "builtin.kali.nmap_udp_service_fingerprint"

// KaliExecutor exposes schema-validated Nmap assessment parameters. It intentionally
// has no generic command, executable, script or raw argv passthrough.
type KaliExecutor interface {
	Execute(context.Context, dockerexec.ExecutionInput) (dockerexec.ExecutionResult, error)
}

type KaliTCPFingerprintHandler struct {
	executor KaliExecutor
	capabilityKey string
	toolKey string
	transport string
}

func NewKaliTCPFingerprintHandler(executor KaliExecutor) (*KaliTCPFingerprintHandler, error) {
	if executor == nil {
		return nil, errors.New("Kali executor is required")
	}
	return &KaliTCPFingerprintHandler{
		executor: executor, capabilityKey: kaliTCPFingerprintCapability,
		toolKey: kaliTCPFingerprintTool, transport: "TCP",
	}, nil
}

func NewKaliUDPServiceFingerprintHandler(executor KaliExecutor) (*KaliTCPFingerprintHandler, error) {
	if executor == nil { return nil, errors.New("Kali executor is required") }
	return &KaliTCPFingerprintHandler{
		executor: executor, capabilityKey: kaliUDPFingerprintCapability,
		toolKey: kaliUDPServiceFingerprintTool, transport: "UDP",
	}, nil
}

func (h *KaliTCPFingerprintHandler) Execute(ctx context.Context, request Request) ([]byte, error) {
	if h == nil || h.executor == nil {
		return nil, ErrToolUnavailable
	}
	if request.CapabilityKey != h.capabilityKey || len(request.TargetRefs) != 1 {
		return nil, ErrInvalidRequest
	}

	scope, ok := authorizedHostScope(request.TargetRefs[0], request.IncludedScopes)
	if !ok || excludedHostScope(scope, request.ExcludedScopes) {
		return nil, ErrTargetNotAuthorized
	}
	target := strings.TrimSpace(scope.NormalizedValue)
	if target == "" {
		return nil, ErrInvalidRequest
	}
	if strings.EqualFold(scope.TargetType, "IP") {
		if net.ParseIP(target) == nil {
			return nil, ErrInvalidRequest
		}
	} else if !strings.EqualFold(scope.TargetType, "DOMAIN") && !strings.EqualFold(scope.TargetType, "SUBDOMAIN") {
		return nil, ErrInvalidRequest
	}

	rawPorts, ok := request.Parameters["ports"].(string)
	if !ok {
		return nil, ErrInvalidRequest
	}
	var ports string
	var err error
	if h.transport == "UDP" {
		ports, err = dockerexec.NormalizeUDPPortExpression(rawPorts)
	} else {
		ports, err = dockerexec.NormalizeTCPPortExpression(rawPorts)
	}
	if err != nil {
		return nil, ErrInvalidRequest
	}
	serviceDetection := false
	if raw, exists := request.Parameters["service_detection"]; exists {
		value, ok := raw.(bool)
		if !ok { return nil, ErrInvalidRequest }
		serviceDetection = value
	}
	var timingTemplate *int
	if raw, exists := request.Parameters["timing_template"]; exists {
		value, ok := integerParameter(raw)
		if !ok || value < 0 || value > 5 { return nil, ErrInvalidRequest }
		timingTemplate = &value
	}
	var maxRetries *int64
	if raw, exists := request.Parameters["max_retries"]; exists {
		value, ok := integerParameter(raw)
		if !ok || value < 0 { return nil, ErrInvalidRequest }
		converted := int64(value)
		maxRetries = &converted
	}
	hostTimeoutSeconds := int64(0)
	if raw, exists := request.Parameters["host_timeout_seconds"]; exists {
		value, ok := integerParameter(raw)
		if !ok || value < 0 { return nil, ErrInvalidRequest }
		hostTimeoutSeconds = int64(value)
	}

	// The AI selects the transport-specific port set and optional fingerprinting
	// parameters. Only validated Nmap arguments are constructed by the Executor.
	result, err := h.executor.Execute(ctx, dockerexec.ExecutionInput{
		RequestID:        request.RequestID,
		ToolRunID:        request.ToolRunID,
		PolicyDecisionID: request.PolicyDecisionID,
		TargetRef:        request.TargetRefs[0],
		ProjectID:        request.ProjectID,
		EngagementID: request.EngagementID,
		TaskID:       request.TaskID,
		AgentRunID:   request.AgentRunID,
		ToolKey: h.toolKey,
		CapabilityKey: h.capabilityKey,
		Ports: ports,
		ServiceDetection: serviceDetection,
		TimingTemplate: timingTemplate,
		MaxRetries: maxRetries,
		HostTimeoutSeconds: hostTimeoutSeconds,
		MaxDurationSeconds: int64(request.MaxDuration / time.Second),
		MaxOutputBytes: request.MaxOutputBytes,
		Target: target,
	})
	if err != nil {
		return nil, err
	}

	status := "COMPLETED"
	if result.ExitCode != 0 {
		status = "COMPLETED_WITH_TOOL_ERRORS"
	}
	return json.Marshal(map[string]any{
		"status":       status,
		"capability":   h.capabilityKey,
		"transport": h.transport,
		"target":       result.Target,
		"resolved_ip": result.ResolvedIP,
		"ports": result.Ports,
		"service_detection": result.ServiceDetection,
		"timing_template": result.TimingTemplate,
		"max_retries": result.MaxRetries,
		"host_timeout_seconds": result.HostTimeoutSeconds,
		"exit_code":    result.ExitCode,
		"stdout":       result.Stdout,
		"stderr":       result.Stderr,
		"duration_ms":  result.Duration.Milliseconds(),
		"started_at":   result.StartedAt,
		"completed_at": result.CompletedAt,
		"limitations": []string{
			"Single explicitly authorized host only. Domain targets are resolved once to exactly one IPv4 address.",
			"The resolved IPv4 address must independently appear in the active INCLUDE scope and must not match any EXCLUDE scope.",
			"AI-selected "+h.transport+" port expression and validated service fingerprint options; Nmap receives the pinned IP and performs no DNS lookup. No NSE scripts, credential attacks or arbitrary commands.",
			"Tool output is evidence for later analysis, not a vulnerability conclusion.",
		},
	})
}

func authorizedHostScope(targetRef string, included []TargetScope) (TargetScope, bool) {
	for _, scope := range included {
		if scopeReference(scope) != strings.TrimSpace(targetRef) {
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(scope.TargetType)) {
		case "IP", "DOMAIN", "SUBDOMAIN":
			return scope, true
		default:
			return TargetScope{}, false
		}
	}
	return TargetScope{}, false
}

func excludedHostScope(target TargetScope, excluded []TargetScope) bool {
	targetType := strings.ToUpper(strings.TrimSpace(target.TargetType))
	targetValue := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(target.NormalizedValue), "."))
	for _, scope := range excluded {
		excludedType := strings.ToUpper(strings.TrimSpace(scope.TargetType))
		excludedValue := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(scope.NormalizedValue), "."))
		if targetType == "IP" || excludedType == "IP" {
			if targetType == excludedType && targetValue == excludedValue {
				return true
			}
			continue
		}
		if (targetType == "DOMAIN" || targetType == "SUBDOMAIN") &&
			(excludedType == "DOMAIN" || excludedType == "SUBDOMAIN") &&
			domainContains(excludedValue, targetValue) {
			return true
		}
	}
	return false
}

func integerParameter(raw any) (int, bool) {
	switch value := raw.(type) {
	case int:
		return value, true
	case int32:
		return int(value), true
	case int64:
		if int64(int(value)) != value { return 0, false }
		return int(value), true
	case float64:
		if value != float64(int(value)) { return 0, false }
		return int(value), true
	case json.Number:
		parsed, err := value.Int64()
		if err != nil || int64(int(parsed)) != parsed { return 0, false }
		return int(parsed), true
	default:
		return 0, false
	}
}
