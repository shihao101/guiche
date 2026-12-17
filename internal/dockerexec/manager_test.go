package dockerexec

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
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
		ToolKey:          BuiltinKaliToolKey,
		CapabilityKey:    "web.tcp_service_fingerprint",
		Ports:            "1-65535",
		ServiceDetection: true,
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

func TestBuildCommandUsesAISelectedTCPParameters(t *testing.T) {
	timing, retries := 4, int64(3)
	input := validExecutionInput()
	input.Ports = "22,80,443,8000-8100"
	input.ServiceDetection = true
	input.TimingTemplate = &timing
	input.MaxRetries = &retries
	input.HostTimeoutSeconds = 120
	command, target, err := buildCommandWithOptions(input)
	if err != nil { t.Fatalf("buildCommandWithOptions: %v", err) }
	if target != "192.0.2.10" { t.Fatalf("target = %q", target) }
	want := []string{"nmap", "-n", "-Pn", "-sT", "-p", "22,80,443,8000-8100", "-sV", "-T4", "--max-retries", "3", "--host-timeout", "120s", "--reason", "-oX", "-", "192.0.2.10"}
	if !reflect.DeepEqual(command, want) { t.Fatalf("command = %#v, want %#v", command, want) }
}

func TestBuildCommandAcceptsFullTCPPortSetAndRejectsCommandInjection(t *testing.T) {
	input := validExecutionInput()
	input.Ports = "all"
	command, _, err := buildCommandWithOptions(input)
	if err != nil { t.Fatalf("all TCP ports should be accepted: %v", err) }
	if !reflect.DeepEqual(command[:6], []string{"nmap", "-n", "-Pn", "-sT", "-p", "-"}) {
		t.Fatalf("unexpected all-ports command prefix: %#v", command)
	}
	for _, ports := range []string{"", "-p 80", "80;id", "80 && whoami", "0", "65536", "80-1", "80,,443", "80/udp", "80\n--script=default"} {
		input.Ports = ports
		if _, _, err := buildCommandWithOptions(input); !errors.Is(err, ErrInvalidExecution) {
			t.Fatalf("invalid port expression %q accepted: %v", ports, err)
		}
	}
}

func TestBuildCommandSupportsOptionalScanSettings(t *testing.T) {
	input := validExecutionInput()
	input.ServiceDetection = false
	command, _, err := buildCommandWithOptions(input)
	if err != nil { t.Fatalf("buildCommandWithOptions: %v", err) }
	want := []string{"nmap", "-n", "-Pn", "-sT", "-p", "1-65535", "--reason", "-oX", "-", "192.0.2.10"}
	if !reflect.DeepEqual(command, want) { t.Fatalf("command = %#v, want %#v", command, want) }
	input.TimingTemplate = ptrInt(6)
	if !errors.Is(validateExecutionRequest(input), ErrInvalidExecution) { t.Fatal("invalid timing template accepted") }
}

func ptrInt(value int) *int { return &value }

func TestExecutionBudgetsUseConfiguredMinimumWithoutHiddenDefaults(t *testing.T) {
	if got := effectiveExecutionTimeout(0, 0); got != 0 { t.Fatalf("unconfigured timeout = %v", got) }
	if got := effectiveExecutionTimeout(0, 45); got != 45*time.Second { t.Fatalf("request timeout = %v", got) }
	if got := effectiveExecutionTimeout(90*time.Second, 45); got != 45*time.Second { t.Fatalf("minimum timeout = %v", got) }
	if got := effectiveExecutionTimeout(30*time.Second, 45); got != 30*time.Second { t.Fatalf("executor timeout = %v", got) }
	if got := effectiveOutputLimit(0, 0); got != 0 { t.Fatalf("unconfigured output limit = %d", got) }
	if got := effectiveOutputLimit(0, 4096); got != 4096 { t.Fatalf("request output limit = %d", got) }
	if got := effectiveOutputLimit(8192, 4096); got != 4096 { t.Fatalf("minimum output limit = %d", got) }
	if got := effectiveOutputLimit(2048, 4096); got != 2048 { t.Fatalf("executor output limit = %d", got) }
}

func TestManagerExecuteUsesIsolatedContainerAndSelectedParameters(t *testing.T) {
	engine := &fakeEngine{stdout: []byte("<nmaprun />")}
	manager, err := NewManagerWithEngine(testConfig(t), engine)
	if err != nil { t.Fatalf("NewManagerWithEngine: %v", err) }
	input := validExecutionInput()
	input.Ports = "80,443"
	input.ServiceDetection = true
	result, err := manager.Execute(context.Background(), input)
	if err != nil { t.Fatalf("Execute: %v", err) }
	if !engine.networkEnsured || !engine.imageEnsured { t.Fatal("network and digest-pinned image must be checked") }
	if engine.created == nil || engine.startedID != "container-test-id" || engine.removedID != "container-test-id" {
		t.Fatalf("container lifecycle mismatch: %#v", engine)
	}
	want := []string{"nmap", "-n", "-Pn", "-sT", "-p", "80,443", "-sV", "--reason", "-oX", "-", "192.0.2.10"}
	if !reflect.DeepEqual(engine.created.Command, want) { t.Fatalf("command = %#v, want %#v", engine.created.Command, want) }
	if len(engine.created.Capabilities) != 0 { t.Fatalf("TCP profile unexpectedly received Linux capabilities: %#v", engine.created.Capabilities) }
	if engine.created.User != "1000:1000" || engine.created.MemoryBytes != 1024*1024*1024 ||
		engine.created.PidsLimit != 256 || engine.created.Network != "guiche-test-egress" {
		t.Fatalf("unexpected container restrictions: %#v", engine.created)
	}
	if result.Stdout != "<nmaprun />" || result.Target != "192.0.2.10" || result.Ports != "80,443" || result.ExitCode != 0 {
		t.Fatalf("unexpected execution result: %#v", result)
	}
}

func TestValidateExecutionRequiresUUIDContext(t *testing.T) {
	input := validExecutionInput()
	input.TaskID = "not-a-uuid"
	if !errors.Is(validateExecutionRequest(input), ErrInvalidExecution) {
		t.Fatal("invalid task id must be rejected")
	}
}

func TestBuildCommandUsesUDPTransportOnlyForRegisteredUDPTool(t *testing.T) {
	input := validExecutionInput()
	input.ToolKey = BuiltinKaliUDPToolKey
	input.CapabilityKey = "web.udp_service_fingerprint"
	input.Ports = "53,123,161"
	input.ServiceDetection = true
	command, target, err := buildCommandWithOptions(input)
	if err != nil { t.Fatalf("buildCommandWithOptions: %v", err) }
	want := []string{"nmap", "-n", "-Pn", "-sU", "-p", "53,123,161", "-sV", "--reason", "-oX", "-", "192.0.2.10"}
	if !reflect.DeepEqual(command, want) { t.Fatalf("UDP command = %#v, want %#v", command, want) }
	if target != "192.0.2.10" { t.Fatalf("target = %q", target) }
}

func TestManagerExecuteGrantsNETRAWOnlyToUDPProfile(t *testing.T) {
	engine:=&fakeEngine{stdout:[]byte("<nmaprun />")}
	manager,err:=NewManagerWithEngine(testConfig(t),engine)
	if err!=nil { t.Fatalf("NewManagerWithEngine: %v",err) }
	input:=validExecutionInput()
	input.ToolKey=BuiltinKaliUDPToolKey
	input.CapabilityKey="web.udp_service_fingerprint"
	input.Ports="U:53,123,161"
	if _,err:=manager.Execute(context.Background(),input); err!=nil { t.Fatalf("Execute UDP: %v",err) }
	if !reflect.DeepEqual(engine.created.Capabilities,[]string{"NET_RAW"}) {
		t.Fatalf("UDP container capabilities=%#v, want only NET_RAW",engine.created.Capabilities)
	}
	if !reflect.DeepEqual(engine.created.Command[:4],[]string{"nmap","-n","-Pn","-sU"}) {
		t.Fatalf("unexpected UDP command: %#v",engine.created.Command)
	}
}

func TestPortExpressionsRejectWrongTransportPrefix(t *testing.T) {
	if _,err:=NormalizeTCPPortExpression("U:53"); err==nil { t.Fatal("TCP profile accepted UDP prefix") }
	if _,err:=NormalizeUDPPortExpression("T:53"); err==nil { t.Fatal("UDP profile accepted TCP prefix") }
	if got,err:=NormalizeUDPPortExpression("U:53,123"); err!=nil || got!="53,123" {
		t.Fatalf("NormalizeUDPPortExpression=%q,%v",got,err)
	}
}
