package dockerexec

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// ExecutionRunner is implemented by Manager and permits an isolated local
// service to expose only the fixed, validated execution profile.
type ExecutionRunner interface {
	Execute(context.Context, ExecutionInput) (ExecutionResult, error)
}

type UnixExecutorServer struct {
	socketPath string
	listener   net.Listener
	server     *http.Server
}

func NewUnixExecutorServer(socketPath string, runner ExecutionRunner) (*UnixExecutorServer, error) {
	if runner == nil || !filepath.IsAbs(socketPath) || len(socketPath) > 100 {
		return nil, ErrInvalidConfig
	}
	directory := filepath.Dir(socketPath)
	if err := os.MkdirAll(directory, 0750); err != nil {
		return nil, fmt.Errorf("create executor socket directory: %w", err)
	}
	info, err := os.Lstat(directory)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || info.Mode().Perm()&0022 != 0 {
		return nil, fmt.Errorf("%w: executor socket directory must be a non-writable-by-others real directory", ErrInvalidConfig)
	}
	if existing, statErr := os.Lstat(socketPath); statErr == nil {
		if existing.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("%w: refusing to replace a non-socket executor path", ErrInvalidConfig)
		}
		connection, dialErr := net.DialTimeout("unix", socketPath, 150*time.Millisecond)
		if dialErr == nil {
			_ = connection.Close()
			return nil, errors.New("an executor is already listening on the configured Unix socket")
		}
		if !errors.Is(dialErr, syscall.ECONNREFUSED) && !errors.Is(dialErr, os.ErrNotExist) {
			return nil, fmt.Errorf("check existing executor socket: %w", dialErr)
		}
		if err := os.Remove(socketPath); err != nil {
			return nil, fmt.Errorf("remove stale executor socket: %w", err)
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return nil, fmt.Errorf("inspect executor socket path: %w", statErr)
	}
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("listen on executor Unix socket: %w", err)
	}
	if err := os.Chmod(socketPath, 0660); err != nil {
		_ = listener.Close()
		_ = os.Remove(socketPath)
		return nil, fmt.Errorf("set executor socket permissions: %w", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/live", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/v1/execute", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		mediaType, _, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mediaErr != nil || mediaType != "application/json" {
			http.Error(w, "content type must be application/json", http.StatusUnsupportedMediaType)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 8*1024)
		var input ExecutionInput
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil {
			http.Error(w, "invalid execution request", http.StatusBadRequest)
			return
		}
		var trailing any
		if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
			http.Error(w, "execution request must contain one JSON object", http.StatusBadRequest)
			return
		}
		if err := validateExecution(input); err != nil {
			http.Error(w, "invalid execution context", http.StatusBadRequest)
			return
		}
		result, err := runner.Execute(r.Context(), input)
		if err != nil {
			http.Error(w, "Kali execution failed: "+safeExecutorError(err), http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		if err := json.NewEncoder(w).Encode(result); err != nil {
			return
		}
	})
	return &UnixExecutorServer{
		socketPath: socketPath,
		listener:   listener,
		server: &http.Server{
			Handler:           mux,
			ReadHeaderTimeout: 3 * time.Second,
			ReadTimeout:       5 * time.Second,
			WriteTimeout:      110 * time.Second,
			IdleTimeout:       15 * time.Second,
			MaxHeaderBytes:    8 * 1024,
		},
	}, nil
}

func (s *UnixExecutorServer) Serve(ctx context.Context) error {
	if s == nil || s.server == nil || s.listener == nil {
		return ErrInvalidConfig
	}
	defer func() {
		_ = s.listener.Close()
		_ = os.Remove(s.socketPath)
	}()
	errorsChannel := make(chan error, 1)
	go func() {
		errorsChannel <- s.server.Serve(s.listener)
	}()
	select {
	case err := <-errorsChannel:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := s.server.Shutdown(shutdownCtx); err != nil {
			_ = s.server.Close()
			return fmt.Errorf("shutdown executor HTTP server: %w", err)
		}
		err := <-errorsChannel
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

func (s *UnixExecutorServer) Close() error {
	if s == nil {
		return nil
	}
	var err error
	if s.server != nil {
		err = s.server.Close()
	}
	if s.listener != nil {
		_ = s.listener.Close()
	}
	if s.socketPath != "" {
		_ = os.Remove(s.socketPath)
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// UnixExecutor is the Worker-side client. The Worker talks only to the
// permission-restricted Unix socket; it never opens the Docker Engine socket.
type UnixExecutor struct {
	socketPath string
	client     *http.Client
}

func NewUnixExecutor(socketPath string) (*UnixExecutor, error) {
	if !filepath.IsAbs(socketPath) || len(socketPath) > 100 {
		return nil, ErrInvalidConfig
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, "unix", socketPath)
		},
		MaxIdleConns:        2,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     15 * time.Second,
	}
	return &UnixExecutor{
		socketPath: socketPath,
		client:     &http.Client{Transport: transport},
	}, nil
}

func (c *UnixExecutor) Execute(ctx context.Context, input ExecutionInput) (ExecutionResult, error) {
	if c == nil || c.client == nil {
		return ExecutionResult{}, ErrDisabled
	}
	if err := validateExecution(input); err != nil {
		return ExecutionResult{}, err
	}
	body, err := json.Marshal(input)
	if err != nil {
		return ExecutionResult{}, fmt.Errorf("encode executor request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://guiche-executor/v1/execute", bytes.NewReader(body))
	if err != nil {
		return ExecutionResult{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	response, err := c.client.Do(request)
	if err != nil {
		return ExecutionResult{}, fmt.Errorf("connect to isolated Kali executor: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(response.Body, 2048))
		return ExecutionResult{}, fmt.Errorf("isolated Kali executor returned HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(message)))
	}
	var result ExecutionResult
	if err := json.NewDecoder(io.LimitReader(response.Body, 1024*1024)).Decode(&result); err != nil {
		return ExecutionResult{}, fmt.Errorf("decode isolated Kali executor response: %w", err)
	}
	if result.ToolKey != input.ToolKey || result.Target == "" {
		return ExecutionResult{}, errors.New("isolated Kali executor returned a mismatched result")
	}
	return result, nil
}

func (c *UnixExecutor) CloseIdleConnections() {
	if c != nil && c.client != nil {
		c.client.CloseIdleConnections()
	}
}

// ExecutorSocketPathFromEnvironment returns the dedicated Manager's local IPC path.
func ExecutorSocketPathFromEnvironment() (string, error) {
	value := strings.TrimSpace(os.Getenv("GQ_EXECUTOR_SOCKET"))
	if value == "" {
		value = "/run/guiche/guiche-executor.sock"
	}
	if !filepath.IsAbs(value) || len(value) > 100 {
		return "", ErrInvalidConfig
	}
	return value, nil
}

func safeExecutorError(err error) string {
	message := strings.TrimSpace(err.Error())
	if message == "" {
		return "internal execution error"
	}
	if len(message) > 500 {
		message = message[:500]
	}
	return message
}
