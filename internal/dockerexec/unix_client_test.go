package dockerexec

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type fakeExecutorService struct {
	mu     sync.Mutex
	called bool
	input  ExecutionInput
	err    error
}

func (f *fakeExecutorService) Execute(_ context.Context, input ExecutionInput) (ExecutionResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.called = true
	f.input = input
	if f.err != nil {
		return ExecutionResult{}, f.err
	}
	return ExecutionResult{
		ToolKey: input.ToolKey,
		Target: input.Target,
		ExitCode: 0,
		Stdout: "bounded-output",
		Duration: time.Second,
		StartedAt: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		CompletedAt: time.Date(2026, 12, 14, 0, 0, 1, 0, time.UTC),
	}, nil
}

func TestUnixSocketExecutorRoundTripAndSocketPermissions(t *testing.T) {
	t.Parallel()
	socketPath := filepath.Join(t.TempDir(), "executor.sock")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	executor := &fakeExecutorService{}
	serverDone := make(chan error, 1)
	go func() { serverDone <- ServeUnix(ctx, socketPath, executor) }()

	deadline := time.Now().Add(3 * time.Second)
	for {
		conn, err := net.DialTimeout("unix", socketPath, 50*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("executor socket did not become ready: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	info, err := os.Stat(socketPath)
	if err != nil {
		t.Fatalf("stat executor socket: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("executor socket permissions = %o, want 600", info.Mode().Perm())
	}
	client, err := NewUnixSocketClient(socketPath)
	if err != nil {
		t.Fatalf("NewUnixSocketClient: %v", err)
	}
	input := ExecutionInput{
		RequestID: "11111111-1111-4111-8111-111111111111",
		ToolRunID: "66666666-6666-4666-8666-666666666666",
		PolicyDecisionID: "77777777-7777-4777-8777-777777777777",
		TargetRef: "DOMAIN:example.test",
		ProjectID: "22222222-2222-4222-8222-222222222222",
		EngagementID: "33333333-3333-4333-8333-333333333333",
		TaskID: "44444444-4444-4444-8444-444444444444",
		AgentRunID: "55555555-5555-4555-8555-555555555555",
		ToolKey: BuiltinKaliToolKey,
		CapabilityKey: "web.tcp_service_fingerprint",
		Ports: "80,443",
		Target: "example.test",
	}
	result, err := client.Execute(context.Background(), input)
	if err != nil {
		t.Fatalf("Execute through Unix socket: %v", err)
	}
	executor.mu.Lock()
	called, receivedInput := executor.called, executor.input
	executor.mu.Unlock()
	if !called || receivedInput != input {
		t.Fatalf("executor received unexpected input: called=%v input=%#v", called, receivedInput)
	}
	if result.Target != input.Target || result.Stdout != "bounded-output" {
		t.Fatalf("unexpected executor result: %#v", result)
	}

	cancel()
	select {
	case err := <-serverDone:
		if err != nil {
			t.Fatalf("ServeUnix shutdown: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("executor server did not shut down after context cancellation")
	}
	if _, err := os.Stat(socketPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("executor socket should be removed on shutdown, stat error = %v", err)
	}
}

func TestUnixSocketClientRejectsInvalidInputBeforeDial(t *testing.T) {
	t.Parallel()
	client, err := NewUnixSocketClient(filepath.Join(t.TempDir(), "missing.sock"))
	if err != nil {
		t.Fatalf("NewUnixSocketClient: %v", err)
	}
	input := ExecutionInput{ToolKey: "agent.supplied.shell", Target: "example.test"}
	if _, err := client.Execute(context.Background(), input); !errors.Is(err, ErrInvalidExecution) {
		t.Fatalf("invalid request should fail before IPC, got %v", err)
	}
}

func TestServeUnixWithGroupSetsRestrictedDirectoryAndSocketModes(t *testing.T) {
	t.Parallel()
	socketPath := filepath.Join(t.TempDir(), "executor-group", "executor.sock")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	executor := &fakeExecutorService{}
	serverDone := make(chan error, 1)
	go func() { serverDone <- ServeUnixWithGroup(ctx, socketPath, executor, os.Getgid()) }()

	deadline := time.Now().Add(3 * time.Second)
	for {
		_, err := os.Stat(socketPath)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("group executor socket did not become ready: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	socketInfo, err := os.Stat(socketPath)
	if err != nil {
		t.Fatalf("stat group socket: %v", err)
	}
	if socketInfo.Mode().Perm() != 0660 {
		t.Fatalf("group socket permissions = %o, want 660", socketInfo.Mode().Perm())
	}
	directoryInfo, err := os.Stat(filepath.Dir(socketPath))
	if err != nil {
		t.Fatalf("stat socket directory: %v", err)
	}
	if directoryInfo.Mode().Perm() != 0710 {
		t.Fatalf("group socket directory permissions = %o, want 710", directoryInfo.Mode().Perm())
	}

	cancel()
	select {
	case err := <-serverDone:
		if err != nil {
			t.Fatalf("ServeUnixWithGroup shutdown: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("group executor server did not shut down")
	}
}
