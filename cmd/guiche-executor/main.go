package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/shihao101/guiche/internal/dockerexec"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "guiche-executor:", err)
		os.Exit(1)
	}
}

func run() error {
	config, err := dockerexec.ConfigFromEnvironment()
	if err != nil {
		if errors.Is(err, dockerexec.ErrDisabled) {
			return errors.New("GQ_KALI_IMAGE must be set to an immutable digest-pinned Kali image reference")
		}
		return fmt.Errorf("validate Kali executor configuration: %w", err)
	}
	manager, err := dockerexec.NewManager(config)
	if err != nil {
		return fmt.Errorf("initialize isolated Docker/Kali manager: %w", err)
	}
	socketPath := strings.TrimSpace(os.Getenv("GQ_EXECUTOR_LISTEN_SOCKET"))
	if socketPath == "" {
		socketPath = "/run/guiche-executor/execute.sock"
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	logger.Info("Guiche isolated Kali executor started", slog.String("socket", socketPath))
	if err := dockerexec.ServeUnix(ctx, socketPath, manager); err != nil {
		return fmt.Errorf("serve isolated Kali executor: %w", err)
	}
	logger.Info("Guiche isolated Kali executor stopped")
	return nil
}
