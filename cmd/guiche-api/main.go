package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shihao101/guiche/internal/activity"
	"github.com/shihao101/guiche/internal/agentconsole"
	"github.com/shihao101/guiche/internal/assessment"
	"github.com/shihao101/guiche/internal/asset"
	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/internal/dockerexec"
	"github.com/shihao101/guiche/internal/evidence"
	"github.com/shihao101/guiche/internal/memory"
	"github.com/shihao101/guiche/internal/modelgateway"
	"github.com/shihao101/guiche/internal/platform/config"
	"github.com/shihao101/guiche/internal/platform/httpapi"
	"github.com/shihao101/guiche/internal/policy"
	"github.com/shihao101/guiche/internal/project"
	"github.com/shihao101/guiche/internal/reporting"
	"github.com/shihao101/guiche/internal/runtime"
	"github.com/shihao101/guiche/internal/skillruntime"
	"github.com/shihao101/guiche/internal/tooldeployment"
	"github.com/shihao101/guiche/internal/toolgateway"
	"github.com/shihao101/guiche/internal/testidentity"
	"github.com/shihao101/guiche/migrations"
)

var (
	version = "dev"
	buildID = "local"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("service stopped with error", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	buildVersion := version
	if buildVersion == "" || buildVersion == "dev" {
		buildVersion = cfg.Version
	}
	buildIdentifier := buildID
	if buildIdentifier == "" || buildIdentifier == "local" {
		buildIdentifier = cfg.BuildID
	}

	if cfg.DatabaseURL == "" {
		return errors.New("GQ_DATABASE_URL is required")
	}
	if len(cfg.AuthHMACKey) < 32 {
		return errors.New("GQ_AUTH_HMAC_KEY must contain at least 32 bytes")
	}
	if len(cfg.ModelEncryptionKey) != 32 {
		return errors.New("GQ_MODEL_ENCRYPTION_KEY_HEX must decode to exactly 32 bytes")
	}

	poolConfig, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return errors.New("GQ_DATABASE_URL is invalid")
	}
	poolMaxConns, err := envInt32("GQ_API_DB_MAX_CONNS", 24)
	if err != nil || poolMaxConns < 1 { return errors.New("GQ_API_DB_MAX_CONNS must be positive") }
	poolMinConns, err := envInt32("GQ_API_DB_MIN_CONNS", 2)
	if err != nil || poolMinConns < 0 || poolMinConns > poolMaxConns { return errors.New("GQ_API_DB_MIN_CONNS must be non-negative and no greater than GQ_API_DB_MAX_CONNS") }
	poolMaxLifetime, err := envDuration("GQ_API_DB_MAX_CONN_LIFETIME", 30*time.Minute)
	if err != nil { return err }
	poolMaxIdle, err := envDuration("GQ_API_DB_MAX_CONN_IDLE_TIME", 5*time.Minute)
	if err != nil { return err }
	poolConfig.MaxConns = poolMaxConns
	poolConfig.MinConns = poolMinConns
	poolConfig.MaxConnLifetime = poolMaxLifetime
	poolConfig.MaxConnIdleTime = poolMaxIdle
	startupCtx, startupCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer startupCancel()
	pool, err := pgxpool.NewWithConfig(startupCtx, poolConfig)
	if err != nil {
		return errors.New("could not initialize PostgreSQL connection pool")
	}
	defer pool.Close()
	if err := pool.Ping(startupCtx); err != nil {
		return errors.New("could not connect to PostgreSQL")
	}

	authRepository, err := auth.NewPostgresRepository(pool)
	if err != nil {
		return err
	}
	testCaptchaAnswer := ""
	if cfg.Environment == "test" { testCaptchaAnswer = os.Getenv("GQ_TEST_CAPTCHA_ANSWER") }
	authService, err := auth.NewService(authRepository, auth.ServiceConfig{
		HMACKey:            cfg.AuthHMACKey,
		CaptchaTTL:         2 * time.Minute,
		CaptchaMaxAttempts: 5,
		SessionTTL:         12 * time.Hour,
		SessionIdleTimeout: 30 * time.Minute,
		TestCaptchaAnswer: testCaptchaAnswer,
	})
	if err != nil {
		return err
	}

	storageManager, err := project.NewStorageManager(cfg.ProjectStorageRoots)
	if err != nil {
		return fmt.Errorf("initialize project storage roots: %w", err)
	}
	projectRepository, err := project.NewPostgresRepository(pool)
	if err != nil {
		return err
	}
	projectService, err := project.NewService(projectRepository, storageManager)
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
	memoryRepository, err := memory.NewPostgresRepository(pool)
	if err != nil {
		return err
	}
	memoryService, err := memory.NewService(memoryRepository, projectService)
	if err != nil {
		return err
	}
	testIdentityRepository, err := testidentity.NewPostgresRepository(pool)
	if err != nil { return fmt.Errorf("initialize test identity repository: %w", err) }
	testIdentityService, err := testidentity.NewService(testIdentityRepository, cfg.ModelEncryptionKey)
	if err != nil { return fmt.Errorf("initialize test identity credential vault: %w", err) }
	builtinTools, err := toolgateway.NewBuiltinRegistryWithOptions(evidenceService, pool, toolgateway.BuiltinRegistryOptions{
		HTTPIdentityResolver: testIdentityService,
	})
	if err != nil { return fmt.Errorf("initialize API capability catalog: %w", err) }
	toolPolicy := policy.NewEngine("policy-v1", nil)
	toolService, err := toolgateway.NewService(pool, evidenceService, toolPolicy, builtinTools)
	if err != nil { return err }
	toolService.SetExecutionBudgetDefaults(cfg.ToolBudgetDefaults)
	skillAdmin, err := skillruntime.NewAdmin(pool)
	if err != nil { return err }
	toolAdminSocket := strings.TrimSpace(os.Getenv("GQ_EXECUTOR_ADMIN_SOCKET"))
	if toolAdminSocket == "" {
		toolAdminSocket = "/run/guiche-executor-admin/admin.sock"
	}
	toolAdminClient, err := dockerexec.NewUnixToolAdminClient(toolAdminSocket)
	if err != nil {
		return fmt.Errorf("configure isolated Tool admin client: %w", err)
	}
	toolDeploymentService, err := tooldeployment.New(pool, toolAdminClient)
	if err != nil {
		return fmt.Errorf("initialize Tool deployment service: %w", err)
	}

	modelRepository, err := modelgateway.NewPostgresRepository(pool)
	if err != nil {
		return err
	}
	modelService, err := modelgateway.NewService(modelRepository, cfg.ModelEncryptionKey)
	if err != nil {
		return err
	}
	runtimeRepository, err := runtime.NewPostgresRepository(pool, cfg.AgentBudgetDefaults, cfg.RuntimeBudgetDefaults)
	if err != nil {
		return err
	}
	agentConsoleRepository, err := agentconsole.NewPostgresRepository(pool)
	if err != nil {
		return err
	}
	agentConsoleService, err := agentconsole.NewService(agentConsoleRepository, projectService, runtimeRepository)
	if err != nil {
		return err
	}
	activityRepository, err := activity.NewPostgresRepository(pool)
	if err != nil {
		return err
	}
	activityService, err := activity.NewService(activityRepository, projectService)
	if err != nil {
		return err
	}
	assessmentRepository, err := assessment.NewPostgresRepository(pool)
	if err != nil {
		return err
	}
	assessmentService, err := assessment.NewService(assessmentRepository)
	if err != nil {
		return err
	}
	assetRepository, err := asset.NewPostgresRepository(pool)
	if err != nil {
		return err
	}
	assetService, err := asset.NewService(assetRepository)
	if err != nil {
		return err
	}
	reportRepository, err := reporting.NewPostgresRepository(pool)
	if err != nil {
		return err
	}
	reportService, err := reporting.NewService(reportRepository, storageManager)
	if err != nil {
		return err
	}

	api := httpapi.NewWithDependencies(cfg, httpapi.BuildInfo{
		Version: buildVersion,
		BuildID: buildIdentifier,
	}, logger, httpapi.Dependencies{Authentication: authService, Projects: projectService, ModelGateway: modelService, Runtime: runtimeRepository, Evidence: evidenceService, AgentConsole: agentConsoleService, Activity: activityService, Assessment: assessmentService, Assets: assetService, Reporting: reportService, ToolGateway: toolService, SkillAdmin: skillAdmin, Memory: memoryService, ToolDeployments: toolDeploymentService, TestIdentities: testIdentityService},
		httpapi.ReadinessCheck{
			Name: "postgres",
			Check: func(ctx context.Context) error {
				return pool.Ping(ctx)
			},
		},
		httpapi.ReadinessCheck{
			Name: "database_schema",
			Check: func(ctx context.Context) error {
				current, err := migrate.IsCurrent(ctx, pool, migrations.Files)
				if err != nil {
					return err
				}
				if !current {
					return errors.New("database schema does not match this build")
				}
				return nil
			},
		},
	)

	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return err
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("Guiche API listening",
			slog.String("address", cfg.HTTPAddr),
			slog.String("environment", cfg.Environment),
			slog.String("version", buildVersion),
			slog.String("build_id", buildIdentifier),
		)
		serverErr <- api.Serve(listener)
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case err := <-serverErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		return api.Shutdown(shutdownCtx)
	}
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
