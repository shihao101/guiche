package dockerexec

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	toolAdminInstallEndpoint   = "/v1/tools/install"
	toolAdminUninstallEndpoint = "/v1/tools/uninstall"
	toolAdminHealthcheckEndpoint = "/v1/tools/healthcheck"
	maxToolAdminRequestBytes   = 4096
	maxToolAdminResponseBytes  = 1 << 20
)

type ToolAdminOperations interface {
	Install(context.Context, string, string) (ToolDeploymentResult, error)
	Healthcheck(context.Context, string, string) (ToolDeploymentResult, error)
	Uninstall(context.Context, string, string) error
}

type toolAdminRequest struct {
	ToolKey string `json:"tool_key"`
	Version string `json:"version"`
}

type toolAdminResponse struct {
	Result *ToolDeploymentResult `json:"result,omitempty"`
	Error string `json:"error,omitempty"`
}

// ServeToolAdminUnix exposes only manifest-keyed lifecycle operations on a
// dedicated socket. The ordinary Worker execution socket has no admin routes.
func ServeToolAdminUnixWithGroup(ctx context.Context, socketPath string, manager ToolAdminOperations, socketGID int) error {
	if socketPath == "" || !filepath.IsAbs(socketPath) || manager == nil || socketGID < -1 {
		return ErrInvalidConfig
	}
	dir := filepath.Dir(socketPath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create Tool admin socket directory: %w", err)
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: Tool admin socket parent must be a real directory", ErrInvalidConfig)
	}
	dirMode, socketMode := os.FileMode(0700), os.FileMode(0600)
	if socketGID >= 0 {
		if err := os.Chown(dir, os.Getuid(), socketGID); err != nil {
			return fmt.Errorf("set Tool admin socket directory group: %w", err)
		}
		dirMode, socketMode = 0710, 0660
	}
	if err := os.Chmod(dir, dirMode); err != nil {
		return fmt.Errorf("restrict Tool admin socket directory: %w", err)
	}
	if existing, statErr := os.Lstat(socketPath); statErr == nil {
		if existing.Mode()&os.ModeSocket == 0 {
			return fmt.Errorf("%w: Tool admin socket path is not a socket", ErrInvalidConfig)
		}
		if err := os.Remove(socketPath); err != nil {
			return fmt.Errorf("remove stale Tool admin socket: %w", err)
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("inspect Tool admin socket: %w", statErr)
	}
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return fmt.Errorf("listen on Tool admin socket: %w", err)
	}
	defer func() { _ = listener.Close(); _ = os.Remove(socketPath) }()
	if socketGID >= 0 {
		if err := os.Chown(socketPath, os.Getuid(), socketGID); err != nil {
			return fmt.Errorf("set Tool admin socket group: %w", err)
		}
	}
	if err := os.Chmod(socketPath, socketMode); err != nil {
		return fmt.Errorf("restrict Tool admin socket: %w", err)
	}

	mux := http.NewServeMux()
	handle := func(w http.ResponseWriter, r *http.Request, operation string) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxToolAdminRequestBytes)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		var input toolAdminRequest
		if err := decoder.Decode(&input); err != nil || strings.TrimSpace(input.ToolKey) != input.ToolKey ||
			strings.TrimSpace(input.Version) != input.Version || input.ToolKey == "" || input.Version == "" {
			http.Error(w, "invalid Tool administration request", http.StatusBadRequest)
			return
		}
		var extra any
		if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
			http.Error(w, "Tool administration request must contain one JSON object", http.StatusBadRequest)
			return
		}
		if operation == "install" || operation == "healthcheck" {
			var result ToolDeploymentResult
			var operationErr error
			if operation == "install" { result, operationErr = manager.Install(r.Context(), input.ToolKey, input.Version) } else { result, operationErr = manager.Healthcheck(r.Context(), input.ToolKey, input.Version) }
			if operationErr != nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnprocessableEntity)
				_ = json.NewEncoder(w).Encode(toolAdminResponse{Error: operationErr.Error()})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(toolAdminResponse{Result: &result})
			return
		}
		if err := manager.Uninstall(r.Context(), input.ToolKey, input.Version); err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(toolAdminResponse{Error: err.Error()})
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
	mux.HandleFunc(toolAdminInstallEndpoint, func(w http.ResponseWriter, r *http.Request) { handle(w, r, "install") })
	mux.HandleFunc(toolAdminHealthcheckEndpoint, func(w http.ResponseWriter, r *http.Request) { handle(w, r, "healthcheck") })
	mux.HandleFunc(toolAdminUninstallEndpoint, func(w http.ResponseWriter, r *http.Request) { handle(w, r, "uninstall") })
	mux.HandleFunc("/health/ready", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet { http.Error(w, "method not allowed", http.StatusMethodNotAllowed); return }
		w.WriteHeader(http.StatusNoContent)
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 2*time.Second, ReadTimeout: 5*time.Second,
		WriteTimeout: 3*time.Minute, IdleTimeout: 10*time.Second, MaxHeaderBytes: 8<<10}
	serveCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-serveCtx.Done()
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer shutdownCancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	err = server.Serve(listener)
	cancel()
	select {
	case <-shutdownDone:
	case <-time.After(10*time.Second):
		_ = server.Close()
		return errors.New("Tool admin HTTP server shutdown timed out")
	}
	if errors.Is(err, http.ErrServerClosed) { return nil }
	return err
}

// UnixToolAdminClient is intended for the API service group only. Workers
// should use UnixSocketClient and never receive this client or socket path.
type UnixToolAdminClient struct { client *http.Client }

func NewUnixToolAdminClient(socketPath string) (*UnixToolAdminClient, error) {
	if strings.TrimSpace(socketPath) == "" || !filepath.IsAbs(socketPath) { return nil, ErrInvalidConfig }
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var dialer net.Dialer
		return dialer.DialContext(ctx, "unix", socketPath)
	}, DisableKeepAlives: true}
	return &UnixToolAdminClient{client: &http.Client{Transport: transport, Timeout: 3*time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("Tool admin redirects are disabled") }}}, nil
}

func (c *UnixToolAdminClient) Install(ctx context.Context, toolKey, version string) (ToolDeploymentResult, error) {
	if c == nil || c.client == nil { return ToolDeploymentResult{}, ErrDisabled }
	result, err := c.request(ctx, toolAdminInstallEndpoint, toolKey, version)
	if err != nil { return ToolDeploymentResult{}, err }
	if result == nil { return ToolDeploymentResult{}, errors.New("Tool admin returned an empty deployment result") }
	return *result, nil
}

func (c *UnixToolAdminClient) Healthcheck(ctx context.Context, toolKey, version string) (ToolDeploymentResult, error) {
	if c == nil || c.client == nil { return ToolDeploymentResult{}, ErrDisabled }
	result, err := c.request(ctx, toolAdminHealthcheckEndpoint, toolKey, version)
	if err != nil { return ToolDeploymentResult{}, err }
	if result == nil { return ToolDeploymentResult{}, errors.New("Tool admin returned an empty healthcheck result") }
	return *result, nil
}
func (c *UnixToolAdminClient) Uninstall(ctx context.Context, toolKey, version string) error {
	if c == nil || c.client == nil { return ErrDisabled }
	_, err := c.request(ctx, toolAdminUninstallEndpoint, toolKey, version)
	return err
}

func (c *UnixToolAdminClient) request(ctx context.Context, endpoint, toolKey, version string) (*ToolDeploymentResult, error) {
	if toolKey == "" || version == "" || strings.TrimSpace(toolKey) != toolKey || strings.TrimSpace(version) != version {
		return nil, ErrInvalidExecution
	}
	body, err := json.Marshal(toolAdminRequest{ToolKey: toolKey, Version: version})
	if err != nil { return nil, err }
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://guiche-executor"+endpoint, bytes.NewReader(body))
	if err != nil { return nil, err }
	request.Header.Set("Content-Type", "application/json")
	response, err := c.client.Do(request)
	if err != nil { return nil, fmt.Errorf("connect to isolated Tool admin socket: %w", err) }
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxToolAdminResponseBytes+1))
	if err != nil { return nil, fmt.Errorf("read Tool admin response: %w", err) }
	if len(raw) > maxToolAdminResponseBytes { return nil, ErrOutputLimit }
	if response.StatusCode == http.StatusNoContent { return nil, nil }
	var envelope toolAdminResponse
	if err := json.Unmarshal(raw, &envelope); err != nil { return nil, fmt.Errorf("decode Tool admin response: %w", err) }
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		if envelope.Error == "" { return nil, fmt.Errorf("Tool admin returned HTTP %d", response.StatusCode) }
		return nil, errors.New(envelope.Error)
	}
	return envelope.Result, nil
}
