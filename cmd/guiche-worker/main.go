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
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/internal/activity"
	"github.com/shihao101/guiche/internal/dockerexec"
	"github.com/shihao101/guiche/internal/evidence"
	"github.com/shihao101/guiche/internal/identity"
	"github.com/shihao101/guiche/internal/knowledge"
	"github.com/shihao101/guiche/internal/modelgateway"
	"github.com/shihao101/guiche/internal/memory"
	"github.com/shihao101/guiche/internal/platform/config"
	"github.com/shihao101/guiche/internal/project"
	"github.com/shihao101/guiche/internal/policy"
	"github.com/shihao101/guiche/internal/runtime"
	"github.com/shihao101/guiche/internal/reporting"
	"github.com/shihao101/guiche/internal/skillruntime"
	"github.com/shihao101/guiche/internal/toolgateway"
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

	repository, err := runtime.NewPostgresRepository(pool, cfg.AgentBudgetDefaults, cfg.RuntimeBudgetDefaults)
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
		WorkerID: workerID + "-orchestrator", LeaseSeconds: 30, PollInterval: time.Second, Logger: logger,
	})
	if err != nil {
		return err
	}

	evidenceRepository, err := evidence.NewPostgresRepository(pool)
	if err != nil {
		return err
	}
	evidenceService, err := evidence.NewService(evidenceRepository)
	if err != nil {
		return err
	}
	var kaliExecutor toolgateway.KaliExecutor
	executorSocket := strings.TrimSpace(os.Getenv("GQ_EXECUTOR_SOCKET"))
	if executorSocket != "" {
		executorClient, clientErr := dockerexec.NewUnixSocketClient(executorSocket)
		if clientErr != nil {
			return fmt.Errorf("initialize isolated Kali executor client: %w", clientErr)
		}
		defer executorClient.CloseIdleConnections()
		kaliExecutor = executorClient
	}
	builtinTools, err := toolgateway.NewBuiltinRegistry(evidenceService, pool, kaliExecutor)
	if err != nil {
		return err
	}
	policyEngine := policy.NewEngine("policy-v1", nil)
	toolService, err := toolgateway.NewService(pool, evidenceService, policyEngine, builtinTools)
	if err != nil {
		return err
	}
	toolService.SetExecutionBudgetDefaults(cfg.ToolBudgetDefaults)
	projectStorage, err := project.NewStorageManager(cfg.ProjectStorageRoots)
	if err != nil {
		return fmt.Errorf("initialize Project storage for Agent context: %w", err)
	}
	projectRepository, err := project.NewPostgresRepository(pool)
	if err != nil {
		return err
	}
	projectService, err := project.NewService(projectRepository, projectStorage)
	if err != nil {
		return err
	}
	reportRepository, err := reporting.NewPostgresRepository(pool)
	if err != nil {
		return err
	}
	reportService, err := reporting.NewService(reportRepository, projectStorage)
	if err != nil {
		return err
	}
	knowledgeRepository, err := knowledge.NewPostgresRepository(pool)
	if err != nil {
		return err
	}
	knowledgeService, err := knowledge.NewService(knowledgeRepository, projectService)
	if err != nil {
		return err
	}
	memoryRepository, err := memory.NewPostgresRepository(pool)
	if err != nil {
		return err
	}
	memoryService, err := memory.NewService(memoryRepository, projectService)
	if err != nil {
		return err
	}
	agentWorker, err := runtime.NewAgentTaskWorker(repository, modelClient, toolService, evidenceService, runtime.AgentTaskWorkerConfig{
		WorkerID: workerID + "-agents", LeaseSeconds: 45, PollInterval: time.Second, Logger: logger,
	})
	if err != nil {
		return err
	}
	agentWorker.SetKnowledgeService(knowledgeService)
	agentWorker.SetMemoryService(memoryService)
	skillRegistry, err := skillruntime.NewPostgresRegistry(startupCtx, pool)
	if err != nil {
		return fmt.Errorf("load validated built-in Agent Skills: %w", err)
	}
	agentWorker.SetSkillRegistry(skillRegistry)
	reportWorker, err := reporting.NewWorker(reportService, workerID+"-reports", time.Second, logger)
	if err != nil {
		return err
	}
	reportWorker.SetNarrativeGateway(modelService)
	outboxWorker, err := activity.NewOutboxWorker(pool, workerID+"-activity-outbox", time.Second, logger)
	if err != nil {
		return err
	}

	hostname, err := os.Hostname()
	if err != nil { return fmt.Errorf("resolve worker hostname: %w", err) }
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	workerCtx, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()
	results := make(chan error, 4)
	supervise := func(workerID, workerType string, run func(context.Context) error) {
		go func() {
			results <- runtime.RunSupervisedWorker(workerCtx, repository, runtime.WorkerSupervisorConfig{
				WorkerID: workerID, WorkerType: workerType, Hostname: hostname, ProcessID: os.Getpid(),
				LeaseSeconds: 30, RestartMinDelay: time.Second, RestartMaxDelay: 30*time.Second, Logger: logger,
			}, run)
		}()
	}
	supervise(workerID+"-orchestrator", "ORCHESTRATOR", worker.Run)
	supervise(workerID+"-agents", "AGENT", agentWorker.Run)
	supervise(workerID+"-reports", "REPORT", reportWorker.Run)
	supervise(workerID+"-activity-outbox", "ACTIVITY_OUTBOX", outboxWorker.Run)
	logger.Info("Guiche Orchestrator, Agent, Report and Activity Outbox Workers started",
		slog.String("worker_id", workerID), slog.String("hostname", hostname), slog.Int("process_id", os.Getpid()))
	firstErr := <-results
	cancelWorkers()
	for i := 1; i < 4; i++ {
		workerErr := <-results
		if firstErr == nil || errors.Is(firstErr, context.Canceled) {
			firstErr = workerErr
		}
	}
	if firstErr != nil && !errors.Is(firstErr, context.Canceled) { return firstErr }
	logger.Info("Guiche Workers stopped", slog.String("worker_id", workerID))
	return nil
}
