package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/internal/dockerexec"
	"github.com/shihao101/guiche/migrations"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "guiche-executor:", err)
		os.Exit(1)
	}
}

func run() error {
	imageConfig, err := dockerexec.ConfigFromEnvironment()
	if err != nil {
		if errors.Is(err, dockerexec.ErrDisabled) {
			return errors.New("GQ_KALI_IMAGE must be set to an immutable digest-pinned Kali image reference")
		}
		return fmt.Errorf("validate Kali executor configuration: %w", err)
	}

	databaseURL := strings.TrimSpace(os.Getenv("GQ_EXECUTOR_DATABASE_URL"))
	if databaseURL == "" {
		return errors.New("GQ_EXECUTOR_DATABASE_URL is required; configure a SELECT-only database role for execution authorization")
	}
	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return errors.New("GQ_EXECUTOR_DATABASE_URL is invalid")
	}
	poolConfig.MaxConns = 4
	poolConfig.MinConns = 1
	poolConfig.MaxConnLifetime = 15 * time.Minute
	poolConfig.MaxConnIdleTime = 3 * time.Minute

	startupCtx, startupCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer startupCancel()
	pool, err := pgxpool.NewWithConfig(startupCtx, poolConfig)
	if err != nil {
		return fmt.Errorf("initialize read-only execution authorization pool: %w", err)
	}
	defer pool.Close()
	if err := pool.Ping(startupCtx); err != nil {
		return fmt.Errorf("connect to execution authorization database: %w", err)
	}
	current, err := migrate.IsCurrent(startupCtx, pool, migrations.Files)
	if err != nil {
		return fmt.Errorf("check execution authorization schema: %w", err)
	}
	if !current {
		return errors.New("database schema is not current; executor refuses to start")
	}
	authorizer, err := dockerexec.NewPostgresExecutionAuthorizer(pool)
	if err != nil {
		return err
	}

	manager, err := dockerexec.NewManager(imageConfig)
	if err != nil {
		return fmt.Errorf("initialize isolated Docker/Kali manager: %w", err)
	}
	guardedExecutor, err := dockerexec.NewAuthorizedExecutor(authorizer, manager)
	if err != nil {
		return fmt.Errorf("initialize last-boundary execution authorization: %w", err)
	}

	socketPath := strings.TrimSpace(os.Getenv("GQ_EXECUTOR_LISTEN_SOCKET"))
	if socketPath == "" {
		socketPath = "/run/guiche-executor/execute.sock"
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	socketGID := -1
	if rawGID := strings.TrimSpace(os.Getenv("GQ_EXECUTOR_SOCKET_GID")); rawGID != "" {
		parsedGID, parseErr := strconv.Atoi(rawGID)
		if parseErr != nil || parsedGID < 0 {
			return errors.New("GQ_EXECUTOR_SOCKET_GID must be a non-negative numeric group ID")
		}
		socketGID = parsedGID
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	logger.Info("Guiche isolated Kali executor started", slog.String("socket", socketPath), slog.Int("socket_gid", socketGID))
	if err := dockerexec.ServeUnixWithGroup(ctx, socketPath, guardedExecutor, socketGID); err != nil {
		return fmt.Errorf("serve isolated Kali executor: %w", err)
	}
	logger.Info("Guiche isolated Kali executor stopped")
	return nil
}
