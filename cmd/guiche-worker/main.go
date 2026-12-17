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

	"github.com/shihao101/guiche/internal/activity"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/internal/dockerexec"
	"github.com/shihao101/guiche/internal/evidence"
	"github.com/shihao101/guiche/internal/identity"
	"github.com/shihao101/guiche/internal/knowledge"
	"github.com/shihao101/guiche/internal/memory"
	"github.com/shihao101/guiche/internal/modelgateway"
	"github.com/shihao101/guiche/internal/platform/config"
	"github.com/shihao101/guiche/internal/policy"
	"github.com/shihao101/guiche/internal/project"
	"github.com/shihao101/guiche/internal/reporting"
	"github.com/shihao101/guiche/internal/runtime"
	"github.com/shihao101/guiche/internal/skillruntime"
	"github.com/shihao101/guiche/internal/toolgateway"
	"github.com/shihao101/guiche/internal/testidentity"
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
	dbMaxConns, err := envInt("GQ_WORKER_DB_MAX_CONNS", 16)
	if err != nil || dbMaxConns < 1 || int64(int32(dbMaxConns)) != int64(dbMaxConns) { return errors.New("GQ_WORKER_DB_MAX_CONNS must be a positive integer supported by the PostgreSQL pool") }
	dbMinConns, err := envInt("GQ_WORKER_DB_MIN_CONNS", 1)
	if err != nil || dbMinConns < 0 || dbMinConns > dbMaxConns || int64(int32(dbMinConns)) != int64(dbMinConns) { return errors.New("GQ_WORKER_DB_MIN_CONNS must be non-negative and no greater than GQ_WORKER_DB_MAX_CONNS") }
	dbMaxLifetime, err := envDuration("GQ_WORKER_DB_MAX_CONN_LIFETIME", 30*time.Minute)
	if err != nil { return err }
	dbMaxIdle, err := envDuration("GQ_WORKER_DB_MAX_CONN_IDLE_TIME", 5*time.Minute)
	if err != nil { return err }
	poolConfig.MaxConns = int32(dbMaxConns)
	poolConfig.MinConns = int32(dbMinConns)
	poolConfig.MaxConnLifetime = dbMaxLifetime
	poolConfig.MaxConnIdleTime = dbMaxIdle

	orchestratorLease, err := envInt("GQ_ORCHESTRATOR_LEASE_SECONDS", 30)
	if err != nil || orchestratorLease < 1 { return errors.New("GQ_ORCHESTRATOR_LEASE_SECONDS must be positive") }
	agentLease, err := envInt("GQ_AGENT_LEASE_SECONDS", 45)
	if err != nil || agentLease < 1 { return errors.New("GQ_AGENT_LEASE_SECONDS must be positive") }
	supervisorLease, err := envInt("GQ_WORKER_SUPERVISOR_LEASE_SECONDS", 30)
	if err != nil || supervisorLease < 1 { return errors.New("GQ_WORKER_SUPERVISOR_LEASE_SECONDS must be positive") }
	orchestratorPoll, err := envDuration("GQ_ORCHESTRATOR_POLL_INTERVAL", time.Second)
	if err != nil || orchestratorPoll <= 0 { return errors.New("GQ_ORCHESTRATOR_POLL_INTERVAL must be positive") }
	agentPoll, err := envDuration("GQ_AGENT_POLL_INTERVAL", time.Second)
	if err != nil || agentPoll <= 0 { return errors.New("GQ_AGENT_POLL_INTERVAL must be positive") }
	reportPoll, err := envDuration("GQ_REPORT_POLL_INTERVAL", time.Second)
	if err != nil || reportPoll <= 0 { return errors.New("GQ_REPORT_POLL_INTERVAL must be positive") }
	outboxPoll, err := envDuration("GQ_ACTIVITY_OUTBOX_POLL_INTERVAL", time.Second)
	if err != nil || outboxPoll <= 0 { return errors.New("GQ_ACTIVITY_OUTBOX_POLL_INTERVAL must be positive") }
	heartbeatInterval, err := envDuration("GQ_WORKER_HEARTBEAT_INTERVAL", runtime.WorkerLeaseHeartbeatInterval(supervisorLease))
	if err != nil || heartbeatInterval <= 0 { return errors.New("GQ_WORKER_HEARTBEAT_INTERVAL must be positive") }
	restartMin, err := envDuration("GQ_WORKER_RESTART_MIN_DELAY", time.Second)
	if err != nil || restartMin <= 0 { return errors.New("GQ_WORKER_RESTART_MIN_DELAY must be positive") }
	restartMax, err := envDuration("GQ_WORKER_RESTART_MAX_DELAY", 30*time.Second)
	if err != nil || restartMax < restartMin { return errors.New("GQ_WORKER_RESTART_MAX_DELAY must be >= GQ_WORKER_RESTART_MIN_DELAY") }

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
		WorkerID: workerID + "-orchestrator", LeaseSeconds: orchestratorLease, PollInterval: orchestratorPoll, Logger: logger,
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
	testIdentityRepository, err := testidentity.NewPostgresRepository(pool)
	if err != nil {
		return fmt.Errorf("initialize Worker Test Identity repository: %w", err)
	}
	testIdentityService, err := testidentity.NewService(testIdentityRepository, cfg.ModelEncryptionKey)
	if err != nil {
		return fmt.Errorf("initialize Worker Test Identity credential vault: %w", err)
	}
	builtinTools, err := toolgateway.NewBuiltinRegistryWithOptions(evidenceService, pool, toolgateway.BuiltinRegistryOptions{
		KaliExecutor: kaliExecutor,
		HTTPIdentityResolver: testIdentityService,
	})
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
	evidenceLimit, err := envInt("GQ_AGENT_MAX_EVIDENCE_PER_ENGAGEMENT", 0)
	if err != nil || evidenceLimit < 0 { return errors.New("GQ_AGENT_MAX_EVIDENCE_PER_ENGAGEMENT must be non-negative; zero means unlimited") }
	knowledgeLimit, err := envInt("GQ_AGENT_MAX_KNOWLEDGE_REFERENCES", 0)
	if err != nil || knowledgeLimit < 0 { return errors.New("GQ_AGENT_MAX_KNOWLEDGE_REFERENCES must be non-negative; zero means unlimited") }
	memoryLimit, err := envInt("GQ_AGENT_MAX_MEMORY_REFERENCES", 0)
	if err != nil || memoryLimit < 0 { return errors.New("GQ_AGENT_MAX_MEMORY_REFERENCES must be non-negative; zero means unlimited") }
	inboxMessageLimit, err := envInt("GQ_AGENT_MAX_INBOX_MESSAGES_PER_RECEIVE", 0)
	if err != nil || inboxMessageLimit < 0 { return errors.New("GQ_AGENT_MAX_INBOX_MESSAGES_PER_RECEIVE must be non-negative; zero means unlimited") }
	agentWorker, err := runtime.NewAgentTaskWorker(repository, modelClient, toolService, evidenceService, runtime.AgentTaskWorkerConfig{
		WorkerID: workerID + "-agents", LeaseSeconds: agentLease, EvidenceLimit: evidenceLimit,
		KnowledgeLimit: knowledgeLimit, MemoryLimit: memoryLimit, InboxMessageLimit: inboxMessageLimit,
		PollInterval: agentPoll, Logger: logger,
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
	reportWorker, err := reporting.NewWorker(reportService, workerID+"-reports", reportPoll, logger)
	if err != nil {
		return err
	}
	reportWorker.SetNarrativeGateway(modelService)
	outboxWorker, err := activity.NewOutboxWorker(pool, workerID+"-activity-outbox", outboxPoll, logger)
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
				LeaseSeconds: supervisorLease, HeartbeatInterval: heartbeatInterval, RestartMinDelay: restartMin, RestartMaxDelay: restartMax, Logger: logger,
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

func envInt(key string, fallback int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" { return fallback, nil }
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 { return 0, fmt.Errorf("%s must be a non-negative integer", key) }
	return value, nil
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" { return fallback, nil }
	value, err := time.ParseDuration(raw)
	if err != nil || value < 0 { return 0, fmt.Errorf("%s must be a non-negative duration", key) }
	return value, nil
}
