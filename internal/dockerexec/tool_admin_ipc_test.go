package dockerexec

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeToolAdminOperations struct {
	installedKey, installedVersion string
	healthcheckedKey, healthcheckedVersion string
	uninstalledKey, uninstalledVersion string
	installErr, healthcheckErr, uninstallErr error
}

func (f *fakeToolAdminOperations) Install(_ context.Context, key, version string) (ToolDeploymentResult, error) {
	f.installedKey, f.installedVersion = key, version
	if f.installErr != nil { return ToolDeploymentResult{}, f.installErr }
	return ToolDeploymentResult{ToolKey:key, Version:version, ImageVerified:true, Healthy:true}, nil
}
func (f *fakeToolAdminOperations) Healthcheck(_ context.Context, key, version string) (ToolDeploymentResult, error) {
	f.healthcheckedKey, f.healthcheckedVersion = key, version
	if f.healthcheckErr != nil { return ToolDeploymentResult{}, f.healthcheckErr }
	return ToolDeploymentResult{ToolKey:key, Version:version, ImageVerified:true, Healthy:true}, nil
}

func (f *fakeToolAdminOperations) Uninstall(_ context.Context, key, version string) error {
	f.uninstalledKey, f.uninstalledVersion = key, version
	return f.uninstallErr
}

func waitForToolAdminSocket(t *testing.T, socket string) {
	t.Helper()
	deadline := time.Now().Add(3*time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("unix", socket, 50*time.Millisecond)
		if err == nil { _ = conn.Close(); return }
		time.Sleep(10*time.Millisecond)
	}
	t.Fatalf("Tool admin socket %q did not become ready", socket)
}

func TestToolAdminSocketUsesManifestKeyedInstallAndUninstallProtocol(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "admin.sock")
	ops := &fakeToolAdminOperations{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- ServeToolAdminUnixWithGroup(ctx, socket, ops, -1) }()
	waitForToolAdminSocket(t, socket)
	client, err := NewUnixToolAdminClient(socket)
	if err != nil { t.Fatal(err) }
	result, err := client.Install(context.Background(), "builtin.kali.nmap_tcp_fingerprint", "1.0.0")
	if err != nil { t.Fatalf("Install() error = %v", err) }
	if !result.Healthy || !result.ImageVerified || ops.installedKey != "builtin.kali.nmap_tcp_fingerprint" || ops.installedVersion != "1.0.0" {
		t.Fatalf("unexpected install result/arguments: result=%#v ops=%#v", result, ops)
	}
	health, err := client.Healthcheck(context.Background(), "builtin.kali.nmap_tcp_fingerprint", "1.0.0")
	if err != nil || !health.Healthy || ops.healthcheckedKey != ops.installedKey || ops.healthcheckedVersion != ops.installedVersion {
		t.Fatalf("Healthcheck() did not use dedicated admin operation: result=%#v err=%v ops=%#v", health, err, ops)
	}
	if err := client.Uninstall(context.Background(), "builtin.kali.nmap_tcp_fingerprint", "1.0.0"); err != nil {
		t.Fatalf("Uninstall() error = %v", err)
	}
	if ops.uninstalledKey != ops.installedKey || ops.uninstalledVersion != ops.installedVersion {
		t.Fatalf("unexpected uninstall arguments: %#v", ops)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil { t.Fatalf("Tool admin server shutdown: %v", err) }
	case <-time.After(3*time.Second):
		t.Fatal("Tool admin server did not stop")
	}
	if _, err := os.Stat(socket); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Tool admin socket was not removed after shutdown: %v", err)
	}
}

func TestToolAdminSocketRejectsUnknownFieldsAndDoesNotExposeWorkerExecution(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "admin.sock")
	ops := &fakeToolAdminOperations{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- ServeToolAdminUnixWithGroup(ctx, socket, ops, -1) }()
	waitForToolAdminSocket(t, socket)
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", socket)
	}}
	client := &http.Client{Transport:transport,Timeout:time.Second}
	defer transport.CloseIdleConnections()
	request, _ := http.NewRequest(http.MethodPost, "http://executor"+toolAdminInstallEndpoint,
		strings.NewReader(`{"tool_key":"builtin.kali.nmap_tcp_fingerprint","version":"1.0.0","command":"id"}`))
	request.Header.Set("Content-Type","application/json")
	response, err := client.Do(request)
	if err != nil { t.Fatal(err) }
	_ = response.Body.Close()
	if response.StatusCode != http.StatusBadRequest { t.Fatalf("unknown field status = %d, want 400",response.StatusCode) }
	request, _ = http.NewRequest(http.MethodPost, "http://executor"+executeEndpoint, strings.NewReader(`{}`))
	response, err = client.Do(request)
	if err != nil { t.Fatal(err) }
	_ = response.Body.Close()
	if response.StatusCode != http.StatusNotFound { t.Fatalf("Worker execution endpoint unexpectedly exposed on admin socket: %d",response.StatusCode) }
	cancel()
	select { case <-done: case <-time.After(3*time.Second): t.Fatal("Tool admin server did not stop") }
}

func TestToolAdminSocketReturnsExecutorErrorsWithoutInventingSuccess(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "admin.sock")
	ops := &fakeToolAdminOperations{installErr:errors.New("image healthcheck failed")}
	ctx,cancel:=context.WithCancel(context.Background())
	defer cancel()
	done:=make(chan error,1)
	go func(){done<-ServeToolAdminUnixWithGroup(ctx,socket,ops,-1)}()
	waitForToolAdminSocket(t,socket)
	client,err:=NewUnixToolAdminClient(socket);if err!=nil{t.Fatal(err)}
	if _,err:=client.Install(context.Background(),"builtin.kali.nmap_tcp_fingerprint","1.0.0");err==nil||!strings.Contains(err.Error(),"healthcheck failed"){
		t.Fatalf("Install() error = %v, want executor healthcheck failure",err)
	}
	cancel()
	select{case <-done:case <-time.After(3*time.Second):t.Fatal("Tool admin server did not stop")}
}

func TestToolAdminResponseIsJSON(t *testing.T) {
	encoded,err:=json.Marshal(toolAdminResponse{Result:&ToolDeploymentResult{ToolKey:"tool",Version:"1.0.0"}})
	if err!=nil{t.Fatal(err)}
	var decoded map[string]any
	if err:=json.Unmarshal(encoded,&decoded);err!=nil{t.Fatal(err)}
	if decoded["result"]==nil{t.Fatalf("response envelope missing result: %s",encoded)}
}
