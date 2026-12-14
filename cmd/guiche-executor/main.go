package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/shihao101/guiche/internal/dockerexec"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("executor stopped with error", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	config, err := dockerexec.ConfigFromEnvironment()
	if err != nil {
		return fmt.Errorf("load Kali executor configuration: %w", err)
	}
	manager, err := dockerexec.NewManager(config)
	if err != nil {
		return fmt.Errorf("initialize Go Docker Manager: %w", err)
	}
	socketPath, err := dockerexec.ExecutorSocketPathFromEnvironment()
	if err != nil {
		return fmt.Errorf("resolve executor socket path: %w", err)
	}
	server, err := dockerexec.NewUnixExecutorServer(socketPath, manager)
	if err != nil {
		return fmt.Errorf("create restricted executor endpoint: %w", err)
	}
	defer func() { _ = server.Close() }()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger.Info("Guiche isolated executor started",
		slog.String("socket", socketPath),
		slog.String("network", config.NetworkName),
	)
	err = server.Serve(ctx)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}
