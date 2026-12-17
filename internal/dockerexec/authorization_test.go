package dockerexec

import (
	"context"
	"errors"
	"testing"
)

type authorizerFunc func(context.Context, ExecutionInput) error

func (f authorizerFunc) Authorize(ctx context.Context, input ExecutionInput) error {
	return f(ctx, input)
}

type executorFunc func(context.Context, ExecutionInput) (ExecutionResult, error)

func (f executorFunc) Execute(ctx context.Context, input ExecutionInput) (ExecutionResult, error) {
	return f(ctx, input)
}

func TestAuthorizedExecutorRejectsBeforeCallingDockerExecutor(t *testing.T) {
	t.Parallel()
	input := validExecutionInput()
	called := false
	denied := errors.New("authorization denied")
	guarded, err := NewAuthorizedExecutor(
		authorizerFunc(func(context.Context, ExecutionInput) error { return denied }),
		executorFunc(func(context.Context, ExecutionInput) (ExecutionResult, error) {
			called = true
			return ExecutionResult{}, nil
		}),
	)
	if err != nil {
		t.Fatalf("NewAuthorizedExecutor: %v", err)
	}
	if _, err := guarded.Execute(context.Background(), input); !errors.Is(err, denied) {
		t.Fatalf("denied authorization error = %v, want %v", err, denied)
	}
	if called {
		t.Fatal("Docker executor was invoked after authorization denial")
	}
}

func TestAuthorizedExecutorRunsOnlyAfterAuthorization(t *testing.T) {
	t.Parallel()
	input := validExecutionInput()
	authorized := false
	guarded, err := NewAuthorizedExecutor(
		authorizerFunc(func(_ context.Context, received ExecutionInput) error {
			if received != input {
				t.Fatalf("authorizer input = %#v, want %#v", received, input)
			}
			authorized = true
			return nil
		}),
		executorFunc(func(_ context.Context, received ExecutionInput) (ExecutionResult, error) {
			if !authorized {
				t.Fatal("Docker executor ran before authorization")
			}
			return ExecutionResult{Target: received.Target}, nil
		}),
	)
	if err != nil {
		t.Fatalf("NewAuthorizedExecutor: %v", err)
	}
	result, err := guarded.Execute(context.Background(), input)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if result.Target != input.Target {
		t.Fatalf("result target = %q, want %q", result.Target, input.Target)
	}
}

func TestParseAuthorizedTargetRefRequiresExactTargetBinding(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		targetRef  string
		target     string
		wantType   string
		wantTarget string
		wantErr    bool
	}{
		{name: "domain", targetRef: "DOMAIN:example.test", target: "example.test", wantType: "DOMAIN", wantTarget: "example.test"},
		{name: "subdomain", targetRef: "SUBDOMAIN:api.example.test", target: "api.example.test", wantType: "SUBDOMAIN", wantTarget: "api.example.test"},
		{name: "IPv4", targetRef: "IP:192.0.2.10", target: "192.0.2.10", wantType: "IP", wantTarget: "192.0.2.10"},
		{name: "wrong domain", targetRef: "DOMAIN:other.test", target: "example.test", wantErr: true},
		{name: "IPv6 is unsupported for this profile", targetRef: "IP:2001:db8::1", target: "2001:db8::1", wantErr: true},
		{name: "network range is not a host", targetRef: "IP_RANGE:192.0.2.0/24", target: "192.0.2.0/24", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotType, gotTarget, err := parseAuthorizedTargetRef(tc.targetRef, tc.target)
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected target reference to be rejected")
				}
				return
			}
			if err != nil {
				t.Fatalf("parseAuthorizedTargetRef: %v", err)
			}
			if gotType != tc.wantType || gotTarget != tc.wantTarget {
				t.Fatalf("got (%q,%q), want (%q,%q)", gotType, gotTarget, tc.wantType, tc.wantTarget)
			}
		})
	}
}


func TestKaliToolRiskClassRequiresExactToolCapabilityPair(t *testing.T) {
	cases := []struct {
		name string
		input ExecutionInput
		want string
		valid bool
	}{
		{name:"tcp",input:ExecutionInput{ToolKey:BuiltinKaliToolKey,CapabilityKey:"web.tcp_service_fingerprint"},want:"R1",valid:true},
		{name:"udp",input:ExecutionInput{ToolKey:BuiltinKaliUDPToolKey,CapabilityKey:"web.udp_service_fingerprint"},want:"R1",valid:true},
		{name:"tcp with udp capability",input:ExecutionInput{ToolKey:BuiltinKaliToolKey,CapabilityKey:"web.udp_service_fingerprint"}},
		{name:"udp with tcp capability",input:ExecutionInput{ToolKey:BuiltinKaliUDPToolKey,CapabilityKey:"web.tcp_service_fingerprint"}},
		{name:"unregistered tool",input:ExecutionInput{ToolKey:"builtin.kali.custom",CapabilityKey:"web.tcp_service_fingerprint"}},
	}
	for _,tc:=range cases {
		t.Run(tc.name,func(t *testing.T){
			got,ok:=kaliToolRiskClass(tc.input)
			if ok!=tc.valid || got!=tc.want { t.Fatalf("kaliToolRiskClass=%q,%v want %q,%v",got,ok,tc.want,tc.valid) }
		})
	}
}
