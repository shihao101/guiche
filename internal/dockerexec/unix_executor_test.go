package dockerexec

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type fakeRunner struct {
	mu     sync.Mutex
	input  ExecutionInput
	calls  int
	result ExecutionResult
}

func (f *fakeRunner) Execute(_ context.Context, input ExecutionInput) (ExecutionResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.input = input
	f.calls++
	result := f.result
	result.ToolKey = input.ToolKey
	result.Target = input.Target
	return result, nil
}

func TestUnixExecutorRoundTripUsesRestrictedSocket(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "executor.sock")
	runner := &fakeRunner{result: ExecutionResult{
		ExitCode: 0, Stdout: "<nmaprun />", Duration: time.Second,
	}}
	server, err := NewUnixExecutorServer(socketPath, runner)
	if err != nil {
		t.Fatalf("NewUnixExecutorServer: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx) }()

	client, err := NewUnixExecutor(socketPath)
	if err != nil {
		cancel()
		t.Fatalf("NewUnixExecutor: %v", err)
	}
	defer client.CloseIdleConnections()

	result, err := client.Execute(context.Background(), validExecutionInput())
	if err != nil {
		cancel()
		t.Fatalf("Execute: %v", err)
	}
	runner.mu.Lock()
	calls, receivedTarget := runner.calls, runner.input.Target
	runner.mu.Unlock()
	if calls != 1 || receivedTarget != "Example.Test" {
		t.Fatalf("unexpected runner invocation: calls=%d target=%q", calls, receivedTarget)
	}
	if result.Target != "Example.Test" || result.Stdout != "<nmaprun />" {
		t.Fatalf("unexpected response: %#v", result)
	}
	info, err := os.Lstat(socketPath)
	if err != nil {
		t.Fatalf("socket file missing while server is running: %v", err)
	}
	if info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0660 {
		t.Fatalf("unexpected socket mode: %v", info.Mode())
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve shutdown: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("executor server did not shut down")
	}
	if _, err := os.Lstat(socketPath); !os.IsNotExist(err) {
		t.Fatalf("socket file should be removed on shutdown, stat error=%v", err)
	}
}

func TestUnixExecutorServerRefusesAnAlreadyActiveSocket(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "active.sock")
	first, err := NewUnixExecutorServer(socketPath, &fakeRunner{})
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if _, err := NewUnixExecutorServer(socketPath, &fakeRunner{}); err == nil {
		t.Fatal("second executor must not unlink and replace an active socket")
	}
	if info, err := os.Lstat(socketPath); err != nil || info.Mode()&os.ModeSocket == 0 {
		t.Fatalf("active socket should remain in place, info=%v err=%v", info, err)
	}
}

func TestUnixExecutorServerRefusesToReplaceRegularFile(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "not-a-socket")
	if err := os.WriteFile(socketPath, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewUnixExecutorServer(socketPath, &fakeRunner{}); err == nil {
		t.Fatal("expected a regular file at the socket path to be rejected")
	}
	content, err := os.ReadFile(socketPath)
	if err != nil || string(content) != "keep" {
		t.Fatal("existing regular file was modified")
	}
}

func TestUnixExecutorClientRequiresAbsolutePath(t *testing.T) {
	if _, err := NewUnixExecutor("relative.sock"); err == nil {
		t.Fatal("expected relative Unix socket path to be rejected")
	}
	if _, err := NewUnixExecutorServer("relative.sock", &fakeRunner{}); err == nil {
		t.Fatal("expected relative Unix socket server path to be rejected")
	}
}

func TestExecutorServerRejectsUnknownJSONFields(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "executor.sock")
	runner := &fakeRunner{}
	server, err := NewUnixExecutorServer(socketPath, runner)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx) }()
	defer func() {
		cancel()
		<-done
	}()

	transport := &httpTransportForUnix{socketPath: socketPath}
	body := []byte(`{"RequestID":"11111111-1111-4111-8111-111111111111","ProjectID":"22222222-2222-4222-8222-222222222222","EngagementID":"33333333-3333-4333-8333-333333333333","TaskID":"44444444-4444-4444-8444-444444444444","AgentRunID":"55555555-5555-4555-8555-555555555555","ToolKey":"builtin.kali.nmap_tcp_fingerprint","Target":"example.test","Command":"id"}`)
	req, err := http.NewRequest(http.MethodPost, "http://guiche-executor/v1/execute", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := transport.client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", response.StatusCode, http.StatusBadRequest)
	}
	runner.mu.Lock()
	calls := runner.calls
	runner.mu.Unlock()
	if calls != 0 {
		t.Fatal("runner must not receive requests with unknown fields")
	}
}

type httpTransportForUnix struct{ socketPath string }

func (t *httpTransportForUnix) client() *http.Client {
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", t.socketPath)
		},
	}}
}

func TestExecutionInputIsJSONRoundTrippable(t *testing.T) {
	input := validExecutionInput()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	var decoded ExecutionInput
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded != input {
		t.Fatalf("round-trip mismatch: %#v != %#v", decoded, input)
	}
}
