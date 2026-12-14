//go:build integration

package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/internal/evidence"
	"github.com/shihao101/guiche/internal/identity"
	"github.com/shihao101/guiche/internal/project"
	"github.com/shihao101/guiche/internal/modelgateway"
	"github.com/shihao101/guiche/internal/policy"
	"github.com/shihao101/guiche/internal/toolgateway"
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
			{TargetType: "API_ENDPOINT", TargetValue: "https://api.example.com/openapi.json", Action: "INCLUDE"},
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
		Name:            "Authorized API baseline",
		Description:     "Static analysis of a user-supplied synthetic OpenAPI fixture only.",
		AuthorizationID: activeAuthorization.ID,
		Domains:         []string{"API"},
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
		Objective:      "Review the authorized API schema fixture on api.example.com using only read-only capabilities.",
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
	if _, err := pool.Exec(ctx, "UPDATE runtime_run_leases SET leased_until = NOW() - INTERVAL '1 second' WHERE runtime_run_id = $1", run.ID); err != nil {
		t.Fatal(err)
	}
	workerB, err = repository.ClaimNextRun(ctx, "worker-b", 30)
	if err != nil || workerB == nil {
		t.Fatalf("worker B should reclaim expired Run lease: lease=%+v error=%v", workerB, err)
	}
	if workerB.Generation <= workerA.Generation {
		t.Fatalf("Run lease fencing generation did not increase: old=%d new=%d", workerA.Generation, workerB.Generation)
	}
	if _, err := repository.HeartbeatRun(ctx, *workerA, 30); !errors.Is(err, ErrRunLeaseLost) {
		t.Fatalf("stale Run heartbeat error = %v, want ErrRunLeaseLost", err)
	}
	if err := repository.TransitionRun(ctx, *workerA, RunFailed, "STALE_WORKER", "must not persist"); !errors.Is(err, ErrRunLeaseLost) {
		t.Fatalf("stale Run transition error = %v, want ErrRunLeaseLost", err)
	}
		planning, err := repository.GetPlanningContext(ctx, *workerB)
	if err != nil {
		t.Fatalf("load authorized planning context: %v", err)
	}
	if planning.TurnID == "" || len(planning.IncludedScopes) != 1 || len(planning.ExcludedScopes) != 1 {
		t.Fatalf("planning context lost user turn or authorization scopes: %+v", planning)
	}

	proposal := PlanProposal{
		PlanTitle:        "Authorized API schema review",
		Objective:        "Review the exact authorized API schema fixture and preserve exclusions.",
		ReasoningSummary: "The authorized API endpoint is exact; the excluded subdomain is not part of this plan.",
		Tasks: []TaskProposal{
			{
				TemporaryID:          "api-schema-review",
				Title:                "Review the supplied OpenAPI schema",
				Description:          "Analyze only the user-supplied OpenAPI document for the exact included API endpoint.",
				Domain:               "API",
				TargetRefs:           []string{"API_ENDPOINT:https://api.example.com/openapi.json"},
				Priority:             "HIGH",
				SuggestedAgentRole:   "API_SECURITY_SPECIALIST",
				RequiredCapabilities: []string{"api.schema_review"},
				Dependencies:         []string{},
				CompletionCriteria:   []string{"Record analyzed assets and their source references.", "List untested areas and limitations."},
			},
		},
		CoverageGoals:        []string{"API"},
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
		Tasks: []TaskProposal{{TemporaryID: "no-target", Title: "No target", Domain: "API", Priority: "HIGH", SuggestedAgentRole: "API_SECURITY_SPECIALIST", RequiredCapabilities: []string{"api.schema_review"}, CompletionCriteria: []string{"done"}}},
	}); !errors.Is(err, ErrPlanInvalid) {
		t.Fatalf("target-less task plan error = %v, want ErrPlanInvalid", err)
	}

	ollamaServer := newDeterministicOllamaServer(t)
	defer ollamaServer.Close()
	modelRepository, err := modelgateway.NewPostgresRepository(pool)
	if err != nil {
		t.Fatal(err)
	}
	modelService, err := modelgateway.NewService(modelRepository, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	provider, err := modelService.CreateProvider(ctx, modelgateway.ProviderInput{
		Name: "PG18 Integration Ollama",
		Protocol: modelgateway.ProtocolOllama,
		BaseURL: ollamaServer.URL,
	})
	if err != nil {
		t.Fatalf("create test Ollama Provider: %v", err)
	}
	providerTest, err := modelService.TestProvider(ctx, provider.ID)
	if err != nil || len(providerTest.Models) != 1 {
		t.Fatalf("test Ollama Provider: result=%+v error=%v", providerTest, err)
	}
	if _, err := modelService.CreateModel(ctx, modelgateway.ModelInput{
		ProviderID: provider.ID,
		Name: providerTest.Models[0].ID,
		DisplayName: "Guiche Integration Model",
		Capabilities: map[string]bool{"TEXT_INPUT": true, "TEXT_OUTPUT": true},
		ContextWindow: 32000,
		MaxOutputTokens: 4096,
		RoutingPriority: 100,
		Enabled: true,
		CapabilitySource: "PROVIDER_METADATA",
	}); err != nil {
		t.Fatalf("register test Ollama model: %v", err)
	}
	modelClient, err := NewGatewayModelClient(modelService)
	if err != nil {
		t.Fatal(err)
	}
	planner, err := NewPlannerService(repository, modelClient)
	if err != nil {
		t.Fatal(err)
	}
	revision, tasks, err := planner.Plan(ctx, *workerB)
	if err != nil {
		t.Fatalf("run LLM Planner through Model Gateway: %v", err)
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
	if err := json.Unmarshal(persistedTargetRefs, &targetRefs); err != nil || len(targetRefs) != 1 || targetRefs[0] != "API_ENDPOINT:https://api.example.com/openapi.json" {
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

	evidenceRepository, err := evidence.NewPostgresRepository(pool)
	if err != nil {
		t.Fatal(err)
	}
	evidenceService, err := evidence.NewService(evidenceRepository)
	if err != nil {
		t.Fatal(err)
	}
	evidenceRecord, err := evidenceService.Save(ctx, evidence.SaveInput{
		ProjectID: createdProject.ID,
		EngagementID: readyEngagement.ID,
		TaskID: tasks[0].ID,
		SourceType: "STATIC_ANALYSIS",
		SourceRef: "integration://authorized-fixture",
		Title: "Synthetic Web test evidence",
		Summary: "A deterministic, user-supplied test fixture for PostgreSQL integration.",
		ContentType: "text/plain",
		Content: []byte("Synthetic fixture: the test page exposes a deliberately weak security header. This statement is test data only."),
	})
	if err != nil {
		t.Fatalf("persist immutable task Evidence fixture: %v", err)
	}

	firstAgentLease, err := repository.ClaimNextTask(ctx, "agent-worker-a", 30)
	if err != nil || firstAgentLease == nil {
		t.Fatalf("claim first Agent Task lease: lease=%+v error=%v", firstAgentLease, err)
	}
	if firstAgentLease.TaskID != tasks[0].ID || firstAgentLease.Generation != 1 || firstAgentLease.AgentRunID == "" {
		t.Fatalf("unexpected first Agent Task lease: %+v", firstAgentLease)
	}
	if _, err := repository.ClaimNextTask(ctx, "agent-worker-b", 30); err != nil {
		t.Fatalf("second Agent worker should not claim a live Task lease: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE task_leases SET leased_until = NOW() - INTERVAL '1 second' WHERE task_id = $1", tasks[0].ID); err != nil {
		t.Fatal(err)
	}
	secondAgentLease, err := repository.ClaimNextTask(ctx, "agent-worker-b", 30)
	if err != nil || secondAgentLease == nil {
		t.Fatalf("second Agent worker should reclaim expired Task lease: lease=%+v error=%v", secondAgentLease, err)
	}
	if secondAgentLease.Generation <= firstAgentLease.Generation || secondAgentLease.AgentRunID == firstAgentLease.AgentRunID {
		t.Fatalf("Agent lease generation or identity was not rotated: old=%+v new=%+v", firstAgentLease, secondAgentLease)
	}
	if _, err := repository.HeartbeatTask(ctx, *firstAgentLease, 30); !errors.Is(err, ErrTaskLeaseLost) {
		t.Fatalf("stale Agent Task heartbeat error = %v, want ErrTaskLeaseLost", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE agent_runs SET status = 'TIMED_OUT' WHERE id = $1", firstAgentLease.AgentRunID); err != nil {
		t.Fatal(err)
	}
	agentContext, err := repository.GetAgentTaskContext(ctx, *secondAgentLease)
	if err != nil {
		t.Fatalf("load authorized Agent task context: %v", err)
	}
	if agentContext.TurnID == "" || agentContext.AgentProfileName != "API_SECURITY_SPECIALIST" ||
		len(agentContext.AuthorizationScopes) != 1 || len(agentContext.ExcludedScopes) != 1 {
		t.Fatalf("Agent Task context lost profile, Turn or authorization scopes: %+v", agentContext)
	}
	agentOutput := TaskExecutionOutput{
		Status: "COMPLETED",
		Summary: "The synthetic Web evidence fixture produced one low-confidence candidate for review.",
		Facts: []AgentFact{{
			Statement: "The supplied fixture describes an intentionally weak security header for deterministic integration coverage.",
			EvidenceIDs: []string{evidenceRecord.ID},
			Confidence: "HIGH",
		}},
		Candidates: []FindingCandidate{{
			Title: "Synthetic API security candidate",
			Domain: "WEB",
			Category: "SECURITY_HEADER",
			Severity: "LOW",
			Confidence: "MEDIUM",
			Description: "Synthetic candidate generated solely to verify finding persistence.",
			Impact: "No real target impact; this is isolated integration fixture data.",
			Remediation: "Set the required header in the test fixture.",
			EvidenceIDs: []string{evidenceRecord.ID},
		}},
		EvidenceIDs: []string{evidenceRecord.ID},
		Coverage: []CoverageUpdate{
			{Domain: "WEB", TestCaseKey: tasks[0].ID + ":1", Status: "CANDIDATE_FOUND", Reason: "The synthetic API schema fixture produced a candidate.", EvidenceID: evidenceRecord.ID},
			{Domain: "WEB", TestCaseKey: tasks[0].ID + ":2", Status: "BLOCKED", Reason: "The fixture does not contain data for this criterion."},
		},
		Limitations: []string{"Synthetic fixture only; no external target was contacted."},
	}
	if err := repository.CompleteTask(ctx, *secondAgentLease, agentOutput); err != nil {
		t.Fatalf("persist Agent findings, coverage and completion: %v", err)
	}

	var findingStatus string
	if err := pool.QueryRow(ctx, "SELECT status FROM findings WHERE engagement_id = $1 AND title = $2", readyEngagement.ID, "Synthetic security header candidate").Scan(&findingStatus); err != nil {
		t.Fatalf("load persisted candidate Finding: %v", err)
	}
	if findingStatus != "CANDIDATE" {
		t.Fatalf("Agent Finding status = %s, want CANDIDATE", findingStatus)
	}
	var findingEvidenceCount int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM finding_evidence WHERE project_id = $1 AND evidence_id = $2", createdProject.ID, evidenceRecord.ID).Scan(&findingEvidenceCount); err != nil {
		t.Fatal(err)
	}
	if findingEvidenceCount != 1 {
		t.Fatalf("finding Evidence relationships = %d, want 1", findingEvidenceCount)
	}
	var coverageEventCount int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM coverage_events WHERE project_id = $1 AND related_task_id = $2", createdProject.ID, tasks[0].ID).Scan(&coverageEventCount); err != nil {
		t.Fatal(err)
	}
	if coverageEventCount != 2 {
		t.Fatalf("Task coverage history events = %d, want 2", coverageEventCount)
	}
	var contextStepCount int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM agent_execution_steps WHERE agent_run_id = $1 AND step_type IN ('CONTEXT_BUILT', 'OUTPUT_PERSISTED')", secondAgentLease.AgentRunID).Scan(&contextStepCount); err != nil {
		t.Fatal(err)
	}
	if contextStepCount != 2 {
		t.Fatalf("Agent context/output execution steps = %d, want 2", contextStepCount)
	}
	var agentCountUsed, concurrencyReserved int64
	if err := pool.QueryRow(ctx, `
		SELECT
			(SELECT used_amount FROM runtime_budget_counters WHERE runtime_run_id = $1 AND resource_type = 'AGENT_COUNT'),
			(SELECT reserved_amount FROM runtime_budget_counters WHERE runtime_run_id = $1 AND resource_type = 'CONCURRENCY')
	`, run.ID).Scan(&agentCountUsed, &concurrencyReserved); err != nil {
		t.Fatal(err)
	}
	if agentCountUsed != 2 || concurrencyReserved != 0 {
		t.Fatalf("Agent count/concurrency budget = %d/%d, want 2/0", agentCountUsed, concurrencyReserved)
	}
	runAfterAgents, err := repository.GetRun(ctx, admin.User.ID, createdProject.ID, run.ID)
	if err != nil || runAfterAgents.Status != RunSucceeded {
		t.Fatalf("Runtime Run after successful Agent Task = %+v, error=%v; want SUCCEEDED", runAfterAgents, err)
	}
}


