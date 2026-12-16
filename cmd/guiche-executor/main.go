package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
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
	poolMaxConns, err := envInt32("GQ_EXECUTOR_DB_MAX_CONNS", 4)
	if err != nil || poolMaxConns < 1 { return errors.New("GQ_EXECUTOR_DB_MAX_CONNS must be positive") }
	poolMinConns, err := envInt32("GQ_EXECUTOR_DB_MIN_CONNS", 1)
	if err != nil || poolMinConns < 0 || poolMinConns > poolMaxConns { return errors.New("GQ_EXECUTOR_DB_MIN_CONNS must be non-negative and no greater than GQ_EXECUTOR_DB_MAX_CONNS") }
	poolMaxLifetime, err := envDuration("GQ_EXECUTOR_DB_MAX_CONN_LIFETIME", 15*time.Minute)
	if err != nil { return err }
	poolMaxIdle, err := envDuration("GQ_EXECUTOR_DB_MAX_CONN_IDLE_TIME", 3*time.Minute)
	if err != nil { return err }
	poolConfig.MaxConns = poolMaxConns
	poolConfig.MinConns = poolMinConns
	poolConfig.MaxConnLifetime = poolMaxLifetime
	poolConfig.MaxConnIdleTime = poolMaxIdle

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

	manifests, err := dockerexec.BuiltinToolManifests(imageConfig.ImageReference)
	if err != nil {
		return fmt.Errorf("load source-controlled Tool manifests: %w", err)
	}
	lifecycleEngine, err := dockerexec.NewHTTPDockerEngine(imageConfig.SocketPath)
	if err != nil {
		return fmt.Errorf("initialize Tool lifecycle Docker adapter: %w", err)
	}
	toolManager, err := dockerexec.NewToolManager(lifecycleEngine, filepath.Join(imageConfig.WorkRoot, "tool-manager"), manifests)
	if err != nil {
		return fmt.Errorf("initialize Tool lifecycle manager: %w", err)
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
	adminSocketPath := strings.TrimSpace(os.Getenv("GQ_EXECUTOR_ADMIN_LISTEN_SOCKET"))
	if adminSocketPath == "" {
		adminSocketPath = "/run/guiche-executor-admin/admin.sock"
	}
	adminSocketGID := -1
	if rawGID := strings.TrimSpace(os.Getenv("GQ_EXECUTOR_ADMIN_SOCKET_GID")); rawGID != "" {
		parsedGID, parseErr := strconv.Atoi(rawGID)
		if parseErr != nil || parsedGID < 0 {
			return errors.New("GQ_EXECUTOR_ADMIN_SOCKET_GID must be a non-negative numeric group ID")
		}
		adminSocketGID = parsedGID
	}

	adminErr := make(chan error, 1)
	go func() {
		adminErr <- dockerexec.ServeToolAdminUnixWithGroup(ctx, adminSocketPath, toolManager, adminSocketGID)
	}()
	logger.Info("Guiche isolated Kali executor started",
		slog.String("socket", socketPath), slog.Int("socket_gid", socketGID),
		slog.String("admin_socket", adminSocketPath), slog.Int("admin_socket_gid", adminSocketGID))
	if err := dockerexec.ServeUnixWithGroup(ctx, socketPath, guardedExecutor, socketGID); err != nil {
		return fmt.Errorf("serve isolated Kali executor: %w", err)
	}
	select {
	case err := <-adminErr:
		if err != nil {
			return fmt.Errorf("serve isolated Tool administration socket: %w", err)
		}
	case <-time.After(10 * time.Second):
		return errors.New("Tool administration socket did not stop after executor shutdown")
	}
	logger.Info("Guiche isolated Kali executor stopped")
	return nil
}

func envInt32(key string, fallback int32) (int32, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" { return fallback, nil }
	value, err := strconv.ParseInt(raw, 10, 32)
	if err != nil { return 0, fmt.Errorf("%s must be a 32-bit integer", key) }
	return int32(value), nil
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" { return fallback, nil }
	value, err := time.ParseDuration(raw)
	if err != nil || value < 0 { return 0, fmt.Errorf("%s must be a non-negative duration", key) }
	return value, nil
}
