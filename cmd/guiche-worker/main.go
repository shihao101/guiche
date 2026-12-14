package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/internal/identity"
	"github.com/shihao101/guiche/internal/modelgateway"
	"github.com/shihao101/guiche/internal/platform/config"
	"github.com/shihao101/guiche/internal/runtime"
	"github.com/shihao101/guiche/migrations"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "guiche-worker:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}
	if cfg.DatabaseURL == "" {
		return errors.New("GQ_DATABASE_URL is required")
	}
	if len(cfg.ModelEncryptionKey) != 32 {
		return errors.New("GQ_MODEL_ENCRYPTION_KEY_HEX must be configured with exactly 32 bytes")
	}
	poolConfig, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return errors.New("GQ_DATABASE_URL is invalid")
	}
	poolConfig.MaxConns = 16
	poolConfig.MinConns = 1
	poolConfig.MaxConnLifetime = 30 * time.Minute
	poolConfig.MaxConnIdleTime = 5 * time.Minute

	startupCtx, startupCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer startupCancel()
	pool, err := pgxpool.NewWithConfig(startupCtx, poolConfig)
	if err != nil {
		return fmt.Errorf("initialize PostgreSQL connection pool: %w", err)
	}
	defer pool.Close()
	if err := pool.Ping(startupCtx); err != nil {
		return fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	current, err := migrate.IsCurrent(startupCtx, pool, migrations.Files)
	if err != nil {
		return fmt.Errorf("check PostgreSQL migration state: %w", err)
	}
	if !current {
		return errors.New("database migrations are not current; run guiche-migrate before starting workers")
	}

	repository, err := runtime.NewPostgresRepository(pool)
	if err != nil {
		return err
	}
	modelRepository, err := modelgateway.NewPostgresRepository(pool)
	if err != nil {
		return err
	}
	modelService, err := modelgateway.NewService(modelRepository, cfg.ModelEncryptionKey)
	if err != nil {
		return err
	}
	modelClient, err := runtime.NewGatewayModelClient(modelService)
	if err != nil {
		return err
	}
	planner, err := runtime.NewPlannerService(repository, modelClient)
	if err != nil {
		return err
	}
	workerID, err := identity.NewUUID()
	if err != nil {
		return fmt.Errorf("generate worker identity: %w", err)
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	worker, err := runtime.NewOrchestratorWorker(repository, planner, runtime.WorkerConfig{
		WorkerID: workerID, LeaseSeconds: 30, PollInterval: time.Second, Logger: logger,
	})
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger.Info("Guiche Orchestrator Worker started", slog.String("worker_id", workerID))
	if err := worker.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	logger.Info("Guiche Orchestrator Worker stopped", slog.String("worker_id", workerID))
	return nil
}
