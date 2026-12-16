package dockerexec

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type fakeEngine struct {
	networkEnsured bool
	imageEnsured   bool
	created        *ContainerCreate
	startedID      string
	removedID      string
	waitCode       int
	stdout         []byte
	stderr         []byte
}

func (f *fakeEngine) EnsureNetwork(context.Context, string) error {
	f.networkEnsured = true
	return nil
}
func (f *fakeEngine) EnsureImage(context.Context, string) error {
	f.imageEnsured = true
	return nil
}
func (f *fakeEngine) CreateContainer(_ context.Context, input ContainerCreate) (string, error) {
	f.created = &input
	return "container-test-id", nil
}
func (f *fakeEngine) StartContainer(_ context.Context, id string) error {
	f.startedID = id
	return nil
}
func (f *fakeEngine) WaitContainer(context.Context, string) (int, error) {
	return f.waitCode, nil
}
func (f *fakeEngine) ContainerLogs(context.Context, string, int64) ([]byte, []byte, error) {
	return f.stdout, f.stderr, nil
}
func (f *fakeEngine) StopContainer(context.Context, string, int) error { return nil }
func (f *fakeEngine) RemoveContainer(_ context.Context, id string) error {
	f.removedID = id
	return nil
}

func testConfig(t *testing.T) Config {
	t.Helper()
	return Config{
		SocketPath:         filepath.Join(t.TempDir(), "docker.sock"),
		ImageReference:     "sha256:" + strings.Repeat("a", 64),
		NetworkName:        "guiche-test-egress",
		WorkRoot:           filepath.Join(t.TempDir(), "work"),
		MemoryBytes:         1024 * 1024 * 1024,
		NanoCPUs:            1_000_000_000,
		PidsLimit:           256,
		OutputLimit:         262144,
		ExecutionTimeout:    90_000_000_000,
		StopTimeoutSeconds: 5,
	}
}


func TestConfigAllowsUnlimitedResourceBudgets(t *testing.T) {
	config := testConfig(t)
	config.MemoryBytes = 0
	config.NanoCPUs = 0
	config.PidsLimit = 0
	config.OutputLimit = 0
	config.ExecutionTimeout = 0
	if err := config.Validate(); err != nil {
		t.Fatalf("zero resource budgets should mean unlimited: %v", err)
	}
}

func validExecutionInput() ExecutionInput {
	return ExecutionInput{
		RequestID:        "11111111-1111-4111-8111-111111111111",
		ToolRunID:        "66666666-6666-4666-8666-666666666666",
		PolicyDecisionID: "77777777-7777-4777-8777-777777777777",
		TargetRef:        "IP:192.0.2.10",
		ProjectID:        "22222222-2222-4222-8222-222222222222",
		EngagementID:     "33333333-3333-4333-8333-333333333333",
		TaskID:           "44444444-4444-4444-8444-444444444444",
		AgentRunID:       "55555555-5555-4555-8555-555555555555",
		ToolKey:          "builtin.kali.nmap_tcp_fingerprint",
		Target:           "192.0.2.10",
		ResolvedIP:       "192.0.2.10",
	}
}

func TestManagerPreparePinsExactlyOneIPv4AddressForDomain(t *testing.T) {
	t.Parallel()
	manager, err := NewManagerWithEngine(testConfig(t), &fakeEngine{})
	if err != nil {
		t.Fatalf("NewManagerWithEngine: %v", err)
	}
	manager.lookupIPv4 = func(_ context.Context, host string) ([]net.IP, error) {
		if host != "example.test" {
			t.Fatalf("resolver host = %q, want example.test", host)
		}
		return []net.IP{net.ParseIP("192.0.2.10").To4()}, nil
	}
	input := validExecutionInput()
	input.TargetRef = "DOMAIN:example.test"
	input.Target = "example.test"
	input.ResolvedIP = ""
	prepared, err := manager.Prepare(context.Background(), input)
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if prepared.ResolvedIP != "192.0.2.10" {
		t.Fatalf("pinned IPv4 = %q, want 192.0.2.10", prepared.ResolvedIP)
	}
}

func TestManagerPrepareRejectsAmbiguousOrUnusableDNSAnswers(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		ips []net.IP
	}{
		{name: "multiple addresses", ips: []net.IP{net.ParseIP("192.0.2.10").To4(), net.ParseIP("192.0.2.11").To4()}},
		{name: "no addresses", ips: nil},
		{name: "only IPv6", ips: []net.IP{net.ParseIP("2001:db8::1")}},
		{name: "unspecified", ips: []net.IP{net.ParseIP("0.0.0.0").To4()}},
		{name: "multicast", ips: []net.IP{net.ParseIP("224.0.0.1").To4()}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			manager, err := NewManagerWithEngine(testConfig(t), &fakeEngine{})
			if err != nil {
				t.Fatalf("NewManagerWithEngine: %v", err)
			}
			manager.lookupIPv4 = func(context.Context, string) ([]net.IP, error) { return tc.ips, nil }
			input := validExecutionInput()
			input.TargetRef = "DOMAIN:example.test"
			input.Target = "example.test"
			input.ResolvedIP = ""
			if _, err := manager.Prepare(context.Background(), input); !errors.Is(err, ErrInvalidExecution) {
				t.Fatalf("Prepare error = %v, want ErrInvalidExecution", err)
			}
		})
	}
}

func TestBuildCommandUsesFixedBoundedProfile(t *testing.T) {
	command, target, err := buildCommand("builtin.kali.nmap_tcp_fingerprint", "192.0.2.10")
	if err != nil {
		t.Fatalf("buildCommand returned error: %v", err)
	}
	if target != "192.0.2.10" {
		t.Fatalf("target = %q, want 192.0.2.10", target)
	}
	want := []string{
		"nmap", "-n", "-Pn", "-sT", "-sV", "-T3",
		"--top-ports", "100", "--max-retries", "1",
		"--host-timeout", "25s", "--reason", "-oX", "-", "192.0.2.10",
	}
	if !reflect.DeepEqual(command, want) {
		t.Fatalf("command = %#v, want %#v", command, want)
	}
}

func TestBuildCommandSupportsOnlyReviewedBoundedTCPProfiles(t *testing.T) {
	command, target, err := buildCommandWithProfile("builtin.kali.nmap_tcp_fingerprint", "192.0.2.10", "tcp-top1000")
	if err != nil { t.Fatalf("buildCommandWithProfile: %v", err) }
	if target != "192.0.2.10" { t.Fatalf("target = %q", target) }
	want := []string{"nmap", "-n", "-Pn", "-sT", "-sV", "-T3", "--top-ports", "1000", "--max-retries", "1", "--host-timeout", "60s", "--reason", "-oX", "-", "192.0.2.10"}
	if !reflect.DeepEqual(command, want) { t.Fatalf("command = %#v, want %#v", command, want) }
	if _, _, err := buildCommandWithProfile("builtin.kali.nmap_tcp_fingerprint", "192.0.2.10", "--script=default"); !errors.Is(err, ErrInvalidExecution) {
		t.Fatalf("unreviewed profile was accepted: %v", err)
	}
}

func TestBuildCommandRejectsUntrustedTargetsAndTools(t *testing.T) {
	targets := []string{
		"https://example.test",
		"example.test",
		"example.test;id",
		"example.test/../../etc/passwd",
		"127.0.0.1/24",
		"bad host.test",
		"bad..host.test",
		"2001:db8::1",
		"0.0.0.0",
		"224.0.0.1",
	}
	for _, target := range targets {
		t.Run(target, func(t *testing.T) {
			if _, _, err := buildCommand("builtin.kali.nmap_tcp_fingerprint", target); !errors.Is(err, ErrInvalidExecution) {
				t.Fatalf("expected ErrInvalidExecution, got %v", err)
			}
		})
	}
	if _, _, err := buildCommand("agent.supplied.shell", "192.0.2.10"); !errors.Is(err, ErrInvalidExecution) {
		t.Fatalf("arbitrary tool key was not rejected: %v", err)
	}
}

func TestManagerExecuteUsesIsolatedContainerAndCleansUp(t *testing.T) {
	engine := &fakeEngine{stdout: []byte("<nmaprun />"), stderr: []byte{}}
	manager, err := NewManagerWithEngine(testConfig(t), engine)
	if err != nil {
		t.Fatalf("NewManagerWithEngine: %v", err)
	}
	result, err := manager.Execute(context.Background(), validExecutionInput())
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !engine.networkEnsured || !engine.imageEnsured {
		t.Fatal("network and digest-pinned image must be checked before execution")
	}
	if engine.created == nil {
		t.Fatal("container was not created")
	}
	if engine.startedID != "container-test-id" || engine.removedID != "container-test-id" {
		t.Fatalf("container lifecycle mismatch: started=%q removed=%q", engine.startedID, engine.removedID)
	}
	if !reflect.DeepEqual(engine.created.Command, []string{
		"nmap", "-n", "-Pn", "-sT", "-sV", "-T3",
		"--top-ports", "100", "--max-retries", "1",
		"--host-timeout", "25s", "--reason", "-oX", "-", "192.0.2.10",
	}) {
		t.Fatalf("unexpected container command: %#v", engine.created.Command)
	}
	if engine.created.User != "1000:1000" || engine.created.MemoryBytes != 1024*1024*1024 ||
		engine.created.PidsLimit != 256 || engine.created.Network != "guiche-test-egress" {
		t.Fatalf("unexpected container restrictions: %#v", engine.created)
	}
	if result.Stdout != "<nmaprun />" || result.Target != "192.0.2.10" || result.ExitCode != 0 {
		t.Fatalf("unexpected execution result: %#v", result)
	}
}

func TestManagerExecuteAppliesSelectedTCPProfile(t *testing.T) {
	engine := &fakeEngine{stdout: []byte("<nmaprun />")}
	manager, err := NewManagerWithEngine(testConfig(t), engine)
	if err != nil { t.Fatalf("NewManagerWithEngine: %v", err) }
	input := validExecutionInput()
	input.Profile = "tcp-top1000"
	result, err := manager.Execute(context.Background(), input)
	if err != nil { t.Fatalf("Execute: %v", err) }
	if result.Profile != "tcp-top1000" {
		t.Fatalf("result profile = %q", result.Profile)
	}
	if engine.created == nil || !reflect.DeepEqual(engine.created.Command, []string{
		"nmap", "-n", "-Pn", "-sT", "-sV", "-T3", "--top-ports", "1000",
		"--max-retries", "1", "--host-timeout", "60s", "--reason", "-oX", "-", "192.0.2.10",
	}) {
		t.Fatalf("unexpected selected profile command: %#v", engine.created)
	}
}

func TestValidateExecutionRequiresUUIDContext(t *testing.T) {
	input := validExecutionInput()
	input.TaskID = "not-a-uuid"
	if !errors.Is(validateExecutionRequest(input), ErrInvalidExecution) {
		t.Fatal("invalid task id must be rejected")
	}
}
