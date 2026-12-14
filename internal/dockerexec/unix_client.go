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

// UnixSocketClient is the only executor adapter used by the Agent Worker.
// It has no Docker Engine API or Docker Socket access.
type UnixSocketClient struct {
	client *http.Client
}

func NewUnixSocketClient(socketPath string) (*UnixSocketClient, error) {
	if strings.TrimSpace(socketPath) == "" || !filepath.IsAbs(socketPath) {
		return nil, ErrInvalidConfig
	}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, "unix", socketPath)
		},
		DisableKeepAlives: true,
	}
	return &UnixSocketClient{
		client: &http.Client{
			Transport: transport,
			Timeout:   100 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return errors.New("executor redirects are disabled")
			},
		},
	}, nil
}

func (c *UnixSocketClient) Execute(ctx context.Context, input ExecutionInput) (ExecutionResult, error) {
	if c == nil || c.client == nil {
		return ExecutionResult{}, ErrDisabled
	}
	if err := validateExecution(input); err != nil {
		return ExecutionResult{}, err
	}
	body, err := json.Marshal(executeRequest{Input: input})
	if err != nil {
		return ExecutionResult{}, fmt.Errorf("encode Kali executor request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://guiche-executor"+executeEndpoint, bytes.NewReader(body))
	if err != nil {
		return ExecutionResult{}, fmt.Errorf("create Kali executor request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := c.client.Do(request)
	if err != nil {
		return ExecutionResult{}, fmt.Errorf("connect to isolated Kali executor: %w", err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return ExecutionResult{}, fmt.Errorf("read Kali executor response: %w", err)
	}
	if len(raw) > maxResponseBytes {
		return ExecutionResult{}, ErrOutputLimit
	}
	var envelope executeResponse
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return ExecutionResult{}, fmt.Errorf("decode Kali executor response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		if envelope.Error == "" {
			return ExecutionResult{}, fmt.Errorf("Kali executor returned HTTP %d", response.StatusCode)
		}
		return ExecutionResult{}, errors.New(envelope.Error)
	}
	if envelope.Result == nil {
		return ExecutionResult{}, errors.New("Kali executor returned an empty result")
	}
	return *envelope.Result, nil
}

// SocketReady performs a bounded local readiness probe without sending a tool
// request or accessing the Docker Engine.
func SocketReady(ctx context.Context, socketPath string) error {
	if socketPath == "" || !filepath.IsAbs(socketPath) {
		return ErrInvalidConfig
	}
	conn, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "unix", socketPath)
	if err != nil {
		return fmt.Errorf("connect to executor socket: %w", err)
	}
	defer conn.Close()
	_, err = fmt.Fprintln(conn, "GET /health/ready HTTP/1.0\r\nHost: localhost\r\n\r\n")
	if err != nil {
		return fmt.Errorf("probe executor socket: %w", err)
	}
	_ = os.ErrNotExist // keep errors explicit for callers that test missing sockets
	return nil
}
