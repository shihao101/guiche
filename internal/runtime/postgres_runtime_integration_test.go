//go:build integration

package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/internal/identity"
	"github.com/shihao101/guiche/internal/project"
	"github.com/shihao101/guiche/migrations"
)

func TestPostgres18RuntimeHumanStartLeasePlanAndBudgetLifecycle(t *testing.T) {
	databaseURL := os.Getenv("GQ_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("GQ_TEST_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()

	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect to PostgreSQL test service: %v", err)
	}
	defer adminPool.Close()

	schema := fmt.Sprintf("gq_runtime_test_%d", time.Now().UnixNano())
	quotedSchema := pgx.Identifier{schema}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+quotedSchema); err != nil {
		t.Fatalf("create isolated runtime test schema: %v", err)
	}
	defer func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = adminPool.Exec(cleanupCtx, "DROP SCHEMA "+quotedSchema+" CASCADE")
	}()

	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	poolConfig.ConnConfig.RuntimeParams["search_path"] = schema
	poolConfig.MaxConns = 10
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		t.Fatalf("create isolated PostgreSQL pool: %v", err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if err := migrate.Run(ctx, pool, migrations.Files); err != nil {
		t.Fatalf("apply PostgreSQL 18 migrations: %v", err)
	}

	authRepository, err := auth.NewPostgresRepository(pool)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := auth.BootstrapFirstAdministrator(ctx, authRepository, "runtime-admin", "runtime-password-123")
	if err != nil {
		t.Fatalf("bootstrap platform administrator: %v", err)
	}

	storage, err := project.NewStorageManager([]string{filepath.Join(t.TempDir(), "projects")})
	if err != nil {
		t.Fatal(err)
	}
	projectRepository, err := project.NewPostgresRepository(pool)
	if err != nil {
		t.Fatal(err)
	}
	projectService, err := project.NewService(projectRepository, storage)
	if err != nil {
		t.Fatal(err)
	}
	createdProject, err := projectService.CreateProject(ctx, admin.User.ID, project.CreateProjectInput{
		WorkspaceID: admin.WorkspaceID,
		Name:        "Runtime human authorization test",
		Description: "Test human-origin Run, scope validation and fenced leases",
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}

	createdAuthorization, err := projectService.CreateAuthorization(ctx, admin.User.ID, project.CreateAuthorizationInput{
		ProjectID:           createdProject.ID,
		Name:                "Runtime test authorization",
		AuthorityName:       "Runtime Integration Test Owner",
		AuthorizationSource: "USER_ATTESTATION",
		AuthorizationNote:   "Integration test fixture; target is an isolated example domain.",
		ValidFrom:           time.Now().UTC().Add(-time.Hour),
		Confirmed:           true,
		Scopes: []project.AuthorizationScopeInput{
			{TargetType: "DOMAIN", TargetValue: "example.com", Action: "INCLUDE"},
			{TargetType: "SUBDOMAIN", TargetValue: "blocked.example.com", Action: "EXCLUDE"},
		},
	})
	if err != nil {
		t.Fatalf("create authorization draft: %v", err)
	}
	if createdAuthorization.Status != "DRAFT" {
		t.Fatalf("new authorization status = %s, want DRAFT", createdAuthorization.Status)
	}

	activeAuthorization, err := projectService.ActivateAuthorization(ctx, admin.User.ID, createdProject.ID, createdAuthorization.ID)
	if err != nil {
		t.Fatalf("explicitly activate authorization: %v", err)
	}
	if activeAuthorization.Status != "ACTIVE" || activeAuthorization.ConfirmedAt == nil {
		t.Fatalf("authorization activation did not record user confirmation: %+v", activeAuthorization)
	}

	engagement, err := projectService.CreateEngagement(ctx, admin.User.ID, project.CreateEngagementInput{
		ProjectID:       createdProject.ID,
		Name:            "Authorized Web baseline",
		Description:     "Only a planned assessment; no active tool execution is enabled in this integration fixture.",
		AuthorizationID: activeAuthorization.ID,
		Domains:         []string{"WEB"},
	})
	if err != nil {
		t.Fatalf("create DRAFT engagement: %v", err)
	}
	if engagement.Status != "DRAFT" {
		t.Fatalf("new engagement status = %s, want DRAFT", engagement.Status)
	}
	readyEngagement, err := projectService.SetEngagementReady(ctx, admin.User.ID, createdProject.ID, engagement.ID, activeAuthorization.ID)
	if err != nil {
		t.Fatalf("bind authorization and mark Engagement READY: %v", err)
	}
	if readyEngagement.Status != "READY" {
		t.Fatalf("engagement status = %s, want READY", readyEngagement.Status)
	}

	repository, err := NewPostgresRepository(pool)
	if err != nil {
		t.Fatal(err)
	}
	run, err := repository.StartUserRun(ctx, admin.User.ID, StartRunInput{
		ProjectID:      createdProject.ID,
		EngagementID:   readyEngagement.ID,
		Objective:      "Review the authorized example.com Web target using only passive capabilities.",
		IdempotencyKey: "runtime-integration-human-start-001",
	})
	if err != nil {
		t.Fatalf("start human-authorized Runtime Run: %v", err)
	}
	if run.Status != RunQueued || run.SourceType != "USER_COMMAND" {
		t.Fatalf("unexpected Runtime Run source or status: %+v", run)
	}
	var commandOwner string
	if err := pool.QueryRow(ctx, `
		SELECT c.initiated_by_user_id::text
		FROM commands c
		JOIN runtime_runs rr ON rr.source_command_id = c.id
		WHERE rr.id = $1
	`, run.ID).Scan(&commandOwner); err != nil {
		t.Fatalf("verify human command provenance: %v", err)
	}
	if commandOwner != admin.User.ID {
		t.Fatalf("runtime command owner = %s, want %s", commandOwner, admin.User.ID)
	}

	// A manually-created Run without a HUMAN_MESSAGE control turn is rejected by PostgreSQL.
	rogueRunID, err := identity.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	rogueTurnID, err := identity.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO runtime_runs (
			id, project_id, engagement_id, owner_user_id, source_type,
			source_control_turn_id, status, objective
		) VALUES ($1, $2, $3, $4, 'MANUAL_CONSOLE', $5, 'QUEUED', 'attempted background start')
	`, rogueRunID, createdProject.ID, readyEngagement.ID, admin.User.ID, rogueTurnID)
	if err == nil {
		t.Fatal("Runtime Run without a HUMAN_MESSAGE control turn unexpectedly persisted")
	}

	workerA, err := repository.ClaimNextRun(ctx, "worker-a", 30)
	if err != nil || workerA == nil {
		t.Fatalf("worker A claim: lease=%+v error=%v", workerA, err)
	}
	if workerA.Run.ID != run.ID || workerA.Generation != 1 {
		t.Fatalf("unexpected first lease: %+v", workerA)
	}
	workerB, err := repository.ClaimNextRun(ctx, "worker-b", 30)
	if err != nil || workerB != nil {
		t.Fatalf("second worker should not claim a live lease: lease=%+v error=%v", workerB, err)
	}
	if _, err := repository.HeartbeatRun(ctx, *workerA, 30); err != nil {
		t.Fatalf("heartbeat valid worker lease: %v", err)
	}
	if err := repository.TransitionRun(ctx, *workerA, RunPlanning, "", ""); err != nil {
		t.Fatalf("transition run to PLANNING: %v", err)
	}

	planning, err := repository.GetPlanningContext(ctx, *workerA)
	if err != nil {
		t.Fatalf("load authorized planning context: %v", err)
	}
	if planning.TurnID == "" || len(planning.IncludedScopes) != 1 || len(planning.ExcludedScopes) != 1 {
		t.Fatalf("planning context lost user turn or authorization scopes: %+v", planning)
	}

	proposal := PlanProposal{
		PlanTitle:        "Authorized Web passive review",
		Objective:        "Review exact included targets and preserve exclusions.",
		ReasoningSummary: "The authorized target is a domain scope; the excluded subdomain is not part of this plan.",
		Tasks: []TaskProposal{
			{
				TemporaryID:          "web-passive-1",
				Title:                "Review public Web surface metadata",
				Description:          "Analyze only supplied or passively available Web metadata for the exact included domain.",
				Domain:               "WEB",
				TargetRefs:           []string{"DOMAIN:example.com"},
				Priority:             "HIGH",
				SuggestedAgentRole:   "WEB_SECURITY_SPECIALIST",
				RequiredCapabilities: []string{"web.passive_surface_review"},
				Dependencies:         []string{},
				CompletionCriteria:   []string{"Record analyzed assets and their source references.", "List untested areas and limitations."},
			},
		},
		CoverageGoals:        []string{"WEB"},
		CompletionConditions: []string{"All planned passive review tasks have an explicit result."},
	}
	if err := repository.ValidatePlanProposal(ctx, planning, proposal); err != nil {
		t.Fatalf("validate in-scope plan proposal: %v", err)
	}
	outOfScope := proposal
	outOfScope.Tasks = append([]TaskProposal(nil), proposal.Tasks...)
	outOfScope.Tasks[0].TargetRefs = []string{"SUBDOMAIN:blocked.example.com"}
	if err := repository.ValidatePlanProposal(ctx, planning, outOfScope); !errors.Is(err, ErrPlanInvalid) {
		t.Fatalf("excluded target plan error = %v, want ErrPlanInvalid", err)
	}
	if err := repository.ValidatePlanProposal(ctx, planning, PlanProposal{
		PlanTitle: "Empty target plan", Objective: "invalid",
		Tasks: []TaskProposal{{TemporaryID: "no-target", Title: "No target", Domain: "WEB", Priority: "HIGH", SuggestedAgentRole: "WEB_SECURITY_SPECIALIST", RequiredCapabilities: []string{"web.passive_surface_review"}, CompletionCriteria: []string{"done"}}},
	}); !errors.Is(err, ErrPlanInvalid) {
		t.Fatalf("target-less task plan error = %v, want ErrPlanInvalid", err)
	}

	revision, tasks, err := repository.SavePlan(ctx, *workerA, proposal)
	if err != nil {
		t.Fatalf("persist valid plan revision and tasks: %v", err)
	}
	if revision.ID == "" || revision.RevisionNumber != 1 || len(tasks) != 1 {
		t.Fatalf("unexpected saved plan: revision=%+v tasks=%+v", revision, tasks)
	}
	if runAfterPlan, err := repository.GetRun(ctx, admin.User.ID, createdProject.ID, run.ID); err != nil || runAfterPlan.Status != RunRunning {
		t.Fatalf("run after plan: %+v error=%v", runAfterPlan, err)
	}

	var persistedTargetRefs []byte
	if err := pool.QueryRow(ctx, "SELECT target_refs FROM tasks WHERE id = $1 AND project_id = $2", tasks[0].ID, createdProject.ID).Scan(&persistedTargetRefs); err != nil {
		t.Fatalf("load persisted task targets: %v", err)
	}
	var targetRefs []string
	if err := json.Unmarshal(persistedTargetRefs, &targetRefs); err != nil || len(targetRefs) != 1 || targetRefs[0] != "DOMAIN:example.com" {
		t.Fatalf("persisted task target refs = %v error=%v", targetRefs, err)
	}
	var taskBudgetCount int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM task_budgets WHERE task_id = $1 AND project_id = $2 AND max_tool_calls > 0 AND max_model_calls > 0", tasks[0].ID, createdProject.ID).Scan(&taskBudgetCount); err != nil {
		t.Fatal(err)
	}
	if taskBudgetCount != 1 {
		t.Fatal("planned task has no explicit resource budget")
	}

	reservation, err := repository.ReserveBudget(ctx, run.ID, createdProject.ID, "MODEL_CALLS", 2, "runtime-budget-idempotency-001")
	if err != nil {
		t.Fatalf("reserve model call budget: %v", err)
	}
	repeated, err := repository.ReserveBudget(ctx, run.ID, createdProject.ID, "MODEL_CALLS", 2, "runtime-budget-idempotency-001")
	if err != nil || repeated.ID != reservation.ID {
		t.Fatalf("idempotent budget reservation: first=%+v repeated=%+v error=%v", reservation, repeated, err)
	}
	if err := repository.CommitBudget(ctx, reservation.ID, 1); err != nil {
		t.Fatalf("settle actual model call usage: %v", err)
	}
	if _, err := repository.ReserveBudget(ctx, run.ID, createdProject.ID, "MODEL_CALLS", 1000, "runtime-budget-overflow"); !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("budget overflow error = %v, want ErrBudgetExhausted", err)
	}

	// A lost worker is fenced out after the expiry and a new generation claim.
	if _, err := pool.Exec(ctx, "UPDATE runtime_run_leases SET leased_until = NOW() - INTERVAL '1 second' WHERE runtime_run_id = $1", run.ID); err != nil {
		t.Fatal(err)
	}
	newLease, err := repository.ClaimNextRun(ctx, "worker-b", 30)
	if err != nil || newLease == nil {
		t.Fatalf("worker B should reclaim expired lease: lease=%+v error=%v", newLease, err)
	}
	if newLease.Generation <= workerA.Generation {
		t.Fatalf("lease fencing generation did not increase: old=%d new=%d", workerA.Generation, newLease.Generation)
	}
	if _, err := repository.HeartbeatRun(ctx, *workerA, 30); !errors.Is(err, ErrRunLeaseLost) {
		t.Fatalf("stale worker heartbeat error = %v, want ErrRunLeaseLost", err)
	}
	if err := repository.TransitionRun(ctx, *workerA, RunFailed, "STALE_WORKER", "must not persist"); !errors.Is(err, ErrRunLeaseLost) {
		t.Fatalf("stale worker transition error = %v, want ErrRunLeaseLost", err)
	}
}
