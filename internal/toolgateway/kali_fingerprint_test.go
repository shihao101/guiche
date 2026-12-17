package toolgateway

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/shihao101/guiche/internal/dockerexec"
)

type fakeKaliExecutor struct {
	input dockerexec.ExecutionInput
	calls int
	err   error
}

func (f *fakeKaliExecutor) Execute(_ context.Context, input dockerexec.ExecutionInput) (dockerexec.ExecutionResult, error) {
	f.calls++
	f.input = input
	if f.err != nil {
		return dockerexec.ExecutionResult{}, f.err
	}
	now := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	return dockerexec.ExecutionResult{
		ToolKey: input.ToolKey,
		Transport: map[bool]string{true:"UDP",false:"TCP"}[input.ToolKey == kaliUDPServiceFingerprintTool],
		Target: input.Target,
		ExitCode: 0,
		Stdout: "<nmaprun />",
		Duration: time.Second,
		StartedAt: now,
		CompletedAt: now.Add(time.Second),
	}, nil
}

func fingerprintRequest() Request {
	return Request{
		RequestID:        "11111111-1111-4111-8111-111111111111",
		ToolRunID:        "66666666-6666-4666-8666-666666666666",
		PolicyDecisionID: "77777777-7777-4777-8777-777777777777",
		ProjectID:        "22222222-2222-4222-8222-222222222222",
		EngagementID: "33333333-3333-4333-8333-333333333333",
		TaskID:       "44444444-4444-4444-8444-444444444444",
		AgentRunID:   "55555555-5555-4555-8555-555555555555",
		CapabilityKey: kaliTCPFingerprintCapability,
		TargetRefs: []string{"DOMAIN:example.test"},
		IncludedScopes: []TargetScope{{
			TargetType: "DOMAIN", TargetValue: "example.test", NormalizedValue: "example.test",
		}},
		Parameters: map[string]any{"target": "attacker.invalid", "command": "id", "ports": "80,443"},
	}
}

func TestKaliFingerprintUsesOnlyAuthorizedScopeTarget(t *testing.T) {
	executor := &fakeKaliExecutor{}
	handler, err := NewKaliTCPFingerprintHandler(executor)
	if err != nil {
		t.Fatalf("NewKaliTCPFingerprintHandler: %v", err)
	}
	request := fingerprintRequest()
	raw, err := handler.Execute(context.Background(), request)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if executor.calls != 1 || executor.input.Target != "example.test" {
		t.Fatalf("executor received an unexpected target: %#v", executor.input)
	}
	if executor.input.ToolKey != kaliTCPFingerprintTool {
		t.Fatalf("unexpected tool key: %q", executor.input.ToolKey)
	}
	var output map[string]any
	if err := json.Unmarshal(raw, &output); err != nil {
		t.Fatalf("invalid handler JSON: %v", err)
	}
	if output["status"] != "COMPLETED" || output["target"] != "example.test" {
		t.Fatalf("unexpected output: %s", raw)
	}
}

func TestKaliFingerprintPassesAISelectedTCPParameters(t *testing.T) {
	executor := &fakeKaliExecutor{}
	handler, _ := NewKaliTCPFingerprintHandler(executor)
	request := fingerprintRequest()
	request.Parameters = map[string]any{"ports":"22,80,443","service_detection":true,"timing_template":4,"max_retries":2,"host_timeout_seconds":180}
	request.MaxDuration = 45 * time.Second
	request.MaxOutputBytes = 4096
	if _, err := handler.Execute(context.Background(), request); err != nil {
		t.Fatalf("valid AI-selected parameters rejected: %v", err)
	}
	if executor.input.Ports != "22,80,443" || !executor.input.ServiceDetection ||
		executor.input.TimingTemplate == nil || *executor.input.TimingTemplate != 4 ||
		executor.input.MaxRetries == nil || *executor.input.MaxRetries != 2 ||
		executor.input.HostTimeoutSeconds != 180 || executor.input.MaxDurationSeconds != 45 || executor.input.MaxOutputBytes != 4096 {
		t.Fatalf("executor parameters mismatch: %#v", executor.input)
	}
	request.Parameters = map[string]any{"ports":"80;id"}
	if _, err := handler.Execute(context.Background(), request); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("shell-like port expression must be rejected: %v", err)
	}
	request.Parameters = map[string]any{"ports":"80","timing_template":6}
	if _, err := handler.Execute(context.Background(), request); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("invalid timing template must be rejected: %v", err)
	}
	if executor.calls != 1 { t.Fatalf("executor calls = %d, want only the valid request", executor.calls) }
}

func TestKaliFingerprintRejectsUnmatchedOrMultipleTargets(t *testing.T) {
	executor := &fakeKaliExecutor{}
	handler, _ := NewKaliTCPFingerprintHandler(executor)

	request := fingerprintRequest()
	request.TargetRefs = []string{"DOMAIN:other.test"}
	if _, err := handler.Execute(context.Background(), request); !errors.Is(err, ErrTargetNotAuthorized) {
		t.Fatalf("unmatched scope should be denied, got %v", err)
	}

	request = fingerprintRequest()
	request.TargetRefs = append(request.TargetRefs, "DOMAIN:other.test")
	if _, err := handler.Execute(context.Background(), request); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("multiple targets should be rejected, got %v", err)
	}
	if executor.calls != 0 {
		t.Fatalf("executor must not be called for rejected targets, calls=%d", executor.calls)
	}
}

func TestKaliFingerprintRejectsExcludedAndUnsupportedScope(t *testing.T) {
	executor := &fakeKaliExecutor{}
	handler, _ := NewKaliTCPFingerprintHandler(executor)

	request := fingerprintRequest()
	request.ExcludedScopes = []TargetScope{{
		TargetType: "DOMAIN", NormalizedValue: "example.test",
	}}
	if _, err := handler.Execute(context.Background(), request); !errors.Is(err, ErrTargetNotAuthorized) {
		t.Fatalf("excluded host should be denied, got %v", err)
	}

	request = fingerprintRequest()
	request.IncludedScopes = []TargetScope{{
		TargetType: "IP_RANGE", TargetValue: "192.0.2.0/24", NormalizedValue: "192.0.2.0/24",
	}}
	request.TargetRefs = []string{"IP_RANGE:192.0.2.0/24"}
	if _, err := handler.Execute(context.Background(), request); !errors.Is(err, ErrTargetNotAuthorized) {
		t.Fatalf("IP range is not an authorized single-host scope, got %v", err)
	}
	if executor.calls != 0 {
		t.Fatalf("executor must not be called for rejected scope, calls=%d", executor.calls)
	}
}

func TestKaliUDPServiceFingerprintUsesItsOwnToolAndCapability(t *testing.T) {
	executor:=&fakeKaliExecutor{}
	handler,err:=NewKaliUDPServiceFingerprintHandler(executor)
	if err!=nil { t.Fatalf("NewKaliUDPServiceFingerprintHandler: %v",err) }
	request:=fingerprintRequest()
	request.CapabilityKey=kaliUDPFingerprintCapability
	request.Parameters=map[string]any{"ports":"53,123,161","service_detection":true,"timing_template":3}
	raw,err:=handler.Execute(context.Background(),request)
	if err!=nil { t.Fatalf("Execute: %v",err) }
	if executor.calls!=1 || executor.input.ToolKey!=kaliUDPServiceFingerprintTool {
		t.Fatalf("wrong UDP Tool dispatch: %#v",executor.input)
	}
	if executor.input.CapabilityKey!=kaliUDPFingerprintCapability {
		t.Fatalf("executor capability=%q",executor.input.CapabilityKey)
	}
	if executor.input.Ports!="53,123,161" || !executor.input.ServiceDetection {
		t.Fatalf("wrong UDP parameters: %#v",executor.input)
	}
	var output map[string]any
	if err:=json.Unmarshal(raw,&output); err!=nil { t.Fatal(err) }
	if output["transport"]!="UDP" || output["capability"]!=kaliUDPFingerprintCapability {
		t.Fatalf("wrong UDP evidence metadata: %s",raw)
	}
}
