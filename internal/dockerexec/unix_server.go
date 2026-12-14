package dockerexec

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const (
	executeEndpoint = "/v1/execute"
	maxRequestBytes = 16 << 10
	maxResponseBytes = 5 << 20
)

type executeRequest struct {
	Input ExecutionInput `json:"input"`
}

type executeResponse struct {
	Result *ExecutionResult `json:"result,omitempty"`
	Error  string           `json:"error,omitempty"`
}

// ServeUnix exposes only the fixed Kali ExecutionInput protocol over a local
// Unix-domain socket. The Docker Engine socket remains inside this process.
func ServeUnix(ctx context.Context, socketPath string, executor interface {
	Execute(context.Context, ExecutionInput) (ExecutionResult, error)
}) error {
	if socketPath == "" || !filepath.IsAbs(socketPath) || executor == nil {
		return ErrInvalidConfig
	}
	socketDirectory := filepath.Dir(socketPath)
	if err := os.MkdirAll(socketDirectory, 0700); err != nil {
		return fmt.Errorf("create executor socket directory: %w", err)
	}
	directoryInfo, err := os.Lstat(socketDirectory)
	if err != nil || !directoryInfo.IsDir() || directoryInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: executor socket parent must be a real directory", ErrInvalidConfig)
	}
	if err := os.Chmod(socketDirectory, 0700); err != nil {
		return fmt.Errorf("restrict executor socket directory: %w", err)
	}
	if info, err := os.Lstat(socketPath); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return fmt.Errorf("%w: executor socket path exists and is not a socket", ErrInvalidConfig)
		}
		if err := os.Remove(socketPath); err != nil {
			return fmt.Errorf("remove stale executor socket: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect executor socket path: %w", err)
	}

	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return fmt.Errorf("listen on executor Unix socket: %w", err)
	}
	defer func() {
		_ = listener.Close()
		_ = os.Remove(socketPath)
	}()
	if err := os.Chmod(socketPath, 0600); err != nil {
		return fmt.Errorf("restrict executor socket permissions: %w", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc(executeEndpoint, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		var request executeRequest
		if err := decoder.Decode(&request); err != nil {
			http.Error(w, "invalid execution request", http.StatusBadRequest)
			return
		}
		var extra any
		if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
			http.Error(w, "execution request must contain one JSON object", http.StatusBadRequest)
			return
		}
		result, err := executor.Execute(r.Context(), request.Input)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_ = json.NewEncoder(w).Encode(executeResponse{Error: err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(executeResponse{Result: &result}); err != nil {
			return
		}
	})
	mux.HandleFunc("/health/ready", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	server := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 2 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      16 * time.Minute,
		IdleTimeout:       10 * time.Second,
		MaxHeaderBytes:    8 << 10,
	}
	shutdownDone := make(chan struct{})
	stopShutdown := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		select {
		case <-ctx.Done():
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			_ = server.Shutdown(shutdownCtx)
		case <-stopShutdown:
		}
	}()
	err = server.Serve(listener)
	close(stopShutdown)
	<-shutdownDone
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
