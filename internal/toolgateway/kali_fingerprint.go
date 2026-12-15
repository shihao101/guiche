package toolgateway

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"

	"github.com/shihao101/guiche/internal/dockerexec"
)

const kaliTCPFingerprintCapability = "web.tcp_service_fingerprint"
const kaliTCPFingerprintTool = "builtin.kali.nmap_tcp_fingerprint"

// KaliExecutor exposes only the fixed execution profile implemented by dockerexec.Manager.
// It intentionally has no generic command or argument passthrough.
type KaliExecutor interface {
	Execute(context.Context, dockerexec.ExecutionInput) (dockerexec.ExecutionResult, error)
}

type KaliTCPFingerprintHandler struct {
	executor KaliExecutor
}

func NewKaliTCPFingerprintHandler(executor KaliExecutor) (*KaliTCPFingerprintHandler, error) {
	if executor == nil {
		return nil, errors.New("Kali executor is required")
	}
	return &KaliTCPFingerprintHandler{executor: executor}, nil
}

func (h *KaliTCPFingerprintHandler) Execute(ctx context.Context, request Request) ([]byte, error) {
	if h == nil || h.executor == nil {
		return nil, ErrToolUnavailable
	}
	if request.CapabilityKey != kaliTCPFingerprintCapability || len(request.TargetRefs) != 1 {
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

	profile := "tcp-top100"
	if rawProfile, exists := request.Parameters["profile"]; exists {
		value, ok := rawProfile.(string)
		if !ok || (value != "tcp-top100" && value != "tcp-top1000") {
			return nil, ErrInvalidRequest
		}
		profile = value
	}

	// Target, executable, flags, port range and timeout are source-controlled.
	// The model may choose only one reviewed profile identifier, never argv.
	result, err := h.executor.Execute(ctx, dockerexec.ExecutionInput{
		RequestID:        request.RequestID,
		ToolRunID:        request.ToolRunID,
		PolicyDecisionID: request.PolicyDecisionID,
		TargetRef:        request.TargetRefs[0],
		ProjectID:        request.ProjectID,
		EngagementID: request.EngagementID,
		TaskID:       request.TaskID,
		AgentRunID:   request.AgentRunID,
		ToolKey:      kaliTCPFingerprintTool,
		Profile:      profile,
		Target:       target,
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
		"capability":   kaliTCPFingerprintCapability,
		"target":       result.Target,
		"resolved_ip": result.ResolvedIP,
		"profile":      result.Profile,
		"exit_code":    result.ExitCode,
		"stdout":       result.Stdout,
		"stderr":       result.Stderr,
		"duration_ms":  result.Duration.Milliseconds(),
		"started_at":   result.StartedAt,
		"completed_at": result.CompletedAt,
		"limitations": []string{
			"Single explicitly authorized host only. Domain targets are resolved once to exactly one IPv4 address.",
			"The resolved IPv4 address must independently appear in the active INCLUDE scope and must not match any EXCLUDE scope.",
			"Fixed TCP top-100 or top-1000 service fingerprint profile selected from a reviewed enum; Nmap receives the pinned IP and performs no DNS lookup. No UDP, exploit scripts, credential attacks or arbitrary commands.",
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
