//go:build integration

package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/assessment"
	"github.com/shihao101/guiche/internal/activity"
	"github.com/shihao101/guiche/internal/asset"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/internal/evidence"
	"github.com/shihao101/guiche/internal/identity"
	"github.com/shihao101/guiche/internal/memory"
	"github.com/shihao101/guiche/internal/project"
	"github.com/shihao101/guiche/internal/modelgateway"
	"github.com/shihao101/guiche/internal/skillruntime"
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

	// Conversation event replay uses one monotonic cursor across every Turn.
	// The database trigger must allocate distinct conversation sequence values
	// even when each Turn's local sequence_no starts at one.
	conversationID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	if _, err := pool.Exec(ctx, `
		INSERT INTO control_conversations (id, owner_user_id, workspace_id, project_id, engagement_id, title)
		VALUES ($1, $2, $3, $4, $5, 'Event replay sequence integration')
	`, conversationID, admin.User.ID, admin.WorkspaceID, createdProject.ID, readyEngagement.ID); err != nil {
		t.Fatalf("create event replay conversation: %v", err)
	}
	for index := 0; index < 2; index++ {
		messageID, idErr := identity.NewUUID()
		if idErr != nil { t.Fatal(idErr) }
		turnID, idErr := identity.NewUUID()
		if idErr != nil { t.Fatal(idErr) }
		if _, err := pool.Exec(ctx, `
			INSERT INTO control_messages (id, conversation_id, role, sender_user_id, content)
			VALUES ($1, $2, 'USER_MESSAGE', $3, $4)
		`, messageID, conversationID, admin.User.ID, fmt.Sprintf("event sequence turn %d", index+1)); err != nil {
			t.Fatalf("create event replay source message: %v", err)
		}
		if _, err := pool.Exec(ctx, `
			INSERT INTO control_turns (
				id, conversation_id, source_message_id, initiating_user_id,
				source_type, project_id, engagement_id, status
			) VALUES ($1, $2, $3, $4, 'HUMAN_MESSAGE', $5, $6, 'RECEIVED')
		`, turnID, conversationID, messageID, admin.User.ID, createdProject.ID, readyEngagement.ID); err != nil {
			t.Fatalf("create event replay Control Turn: %v", err)
		}
		eventID, idErr := identity.NewUUID()
		if idErr != nil { t.Fatal(idErr) }
		if _, err := pool.Exec(ctx, `
			INSERT INTO control_turn_events (
				id, conversation_id, command_turn_id, event_type,
				sequence_no, payload, occurred_at
			) VALUES ($1, $2, $3, 'TEST_EVENT', 1, '{}'::jsonb, NOW())
		`, eventID, conversationID, turnID); err != nil {
			t.Fatalf("insert event replay fixture: %v", err)
		}
	}
	var firstSequence, secondSequence int64
	if err := pool.QueryRow(ctx, `
		SELECT MIN(conversation_sequence_no), MAX(conversation_sequence_no)
		FROM control_turn_events WHERE conversation_id = $1
	`, conversationID).Scan(&firstSequence, &secondSequence); err != nil {
		t.Fatalf("read cross-Turn event replay sequence: %v", err)
	}
	if firstSequence != 1 || secondSequence != 2 {
		t.Fatalf("conversation event sequence range = %d..%d, want 1..2", firstSequence, secondSequence)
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
	visibleRuns, err := repository.ListRuns(ctx, admin.User.ID, createdProject.ID)
	if err != nil || len(visibleRuns) != 1 || visibleRuns[0].ID != run.ID {
		t.Fatalf("authorized project Runtime Run list = %+v, error=%v; want the newly created Run", visibleRuns, err)
	}
	hiddenRuns, err := repository.ListRuns(ctx, "00000000-0000-0000-0000-000000000000", createdProject.ID)
	if err != nil || len(hiddenRuns) != 0 {
		t.Fatalf("unrelated user Runtime Run list = %+v, error=%v; want no visible Runs", hiddenRuns, err)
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
	// User-owned GLOBAL Memory must be visible only to its owner, and optional Task/Turn scopes
	// must be safely represented as NULL UUID values for a Run-level retrieval.
	memoryID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	if _, err := pool.Exec(ctx, `
		INSERT INTO memory_records (
			id, scope_type, owner_user_id, memory_type, title, content,
			source_type, source_reference, confidence, trust_level, status
		) VALUES ($1, 'GLOBAL', $2, 'TEST_CONTEXT', 'Runtime owner-scoped Memory',
		          'runtime scoped memory marker', 'USER_INPUT', 'integration://global-memory',
		          0.9, 'T2', 'ACTIVE')
	`, memoryID, admin.User.ID); err != nil { t.Fatalf("seed user-owned GLOBAL Memory: %v", err) }
	memoryRepository, err := memory.NewPostgresRepository(pool)
	if err != nil { t.Fatal(err) }
	memoryService, err := memory.NewService(memoryRepository, projectRepository)
	if err != nil { t.Fatal(err) }
	retrievedMemory, err := memoryService.Retrieve(ctx, memory.SearchInput{
		UserID: admin.User.ID, ProjectID: createdProject.ID, RuntimeRunID: run.ID,
		Query: "runtime scoped memory marker", Limit: 10,
	})
	if err != nil { t.Fatalf("retrieve owner GLOBAL Memory with omitted Task/Turn scopes: %v", err) }
	if len(retrievedMemory) != 1 || retrievedMemory[0].ID != memoryID {
		t.Fatalf("owner GLOBAL Memory retrieval = %+v, want only %s", retrievedMemory, memoryID)
	}
	otherUserMemory, err := memoryRepository.Retrieve(ctx, memory.SearchInput{
		UserID: "00000000-0000-4000-8000-000000000000",
		ProjectID: createdProject.ID, RuntimeRunID: run.ID,
		Query: "runtime scoped memory marker", Limit: 10,
	})
	if err != nil { t.Fatalf("retrieve GLOBAL Memory as unrelated user: %v", err) }
	if len(otherUserMemory) != 0 { t.Fatalf("GLOBAL Memory leaked to unrelated user: %+v", otherUserMemory) }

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
	// The Planner may select an active, read-only API probe directly. Plan
	// validation must not force the domain's passive schema-review baseline.
	aiDirectedActiveOnly := proposal
	aiDirectedActiveOnly.Tasks = append([]TaskProposal(nil), proposal.Tasks...)
	aiDirectedActiveOnly.Tasks[0].RequiredCapabilities = []string{"api.safe_endpoint_probe"}
	if err := repository.ValidatePlanProposal(ctx, planning, aiDirectedActiveOnly); err != nil {
		t.Fatalf("validate AI-directed active-only capability selection: %v", err)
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

	untestedCoverageID, err := identity.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	untestedCoverageKey := coverageTestCaseKey("API", []string{"API_ENDPOINT:https://api.example.com/openapi.json"}, "Verify an explicitly untested authorization boundary.")
	if _, err := pool.Exec(ctx, `
		INSERT INTO coverage_items (
			id, project_id, engagement_id, domain, category,
			test_dimension, test_case_key, description, priority, status
		) VALUES ($1, $2, $3, 'API', 'INTEGRATION_REPLAN_GATE',
		          'AUTHORIZATION_BOUNDARY', $4, 'Verify an explicitly untested authorization boundary.', 95, 'NOT_TESTED')
	`, untestedCoverageID, createdProject.ID, readyEngagement.ID, untestedCoverageKey); err != nil {
		t.Fatalf("insert independent NOT_TESTED Coverage item: %v", err)
	}
	blockedCoverageID, err := identity.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	blockedCoverageKey := coverageTestCaseKey("API", []string{"API_ENDPOINT:https://api.example.com/openapi.json"}, "Manual prerequisite is required before testing.")
	if _, err := pool.Exec(ctx, `
		INSERT INTO coverage_items (
			id, project_id, engagement_id, domain, category,
			test_dimension, test_case_key, description, priority, status, blocker_reason
		) VALUES ($1, $2, $3, 'API', 'INTEGRATION_REPLAN_GATE',
		          'MANUAL_PREREQUISITE', $4, 'Manual prerequisite is required before testing.', 90, 'BLOCKED',
		          'Requires a changed authorization or user-supplied prerequisite.')
	`, blockedCoverageID, createdProject.ID, readyEngagement.ID, blockedCoverageKey); err != nil {
		t.Fatalf("insert blocked Coverage item: %v", err)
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
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM task_budgets WHERE task_id = $1 AND project_id = $2 AND max_tool_calls = 0 AND max_model_calls = 0", tasks[0].ID, createdProject.ID).Scan(&taskBudgetCount); err != nil {
		t.Fatal(err)
	}
	if taskBudgetCount != 1 {
		t.Fatal("planned Task inherited an implicit resource ceiling without Operator configuration")
	}

	// Budget exhaustion is expected only when an operator explicitly configures
	// a ceiling. Unconfigured resources are intentionally unlimited.
	if _, err := pool.Exec(ctx, `
		INSERT INTO runtime_budget_counters (runtime_run_id, project_id, resource_type, max_amount)
		VALUES ($1, $2, 'MODEL_CALLS', 1000000)
		ON CONFLICT (runtime_run_id, resource_type)
		DO UPDATE SET max_amount = EXCLUDED.max_amount, used_amount = 0, reserved_amount = 0
	`, run.ID, createdProject.ID); err != nil {
		t.Fatalf("configure explicit operator model-call budget: %v", err)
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
	if _, err := repository.ReserveBudget(ctx, run.ID, createdProject.ID, "MODEL_CALLS", 10000000, "runtime-budget-overflow"); !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("budget overflow error = %v, want ErrBudgetExhausted", err)
	}

	// The preceding assertion verifies explicit ceilings. All subsequent
	// integration workflow phases run without an implicit Runtime model-call cap.
	if _, err := pool.Exec(ctx, `
		UPDATE runtime_budget_counters SET max_amount=0,updated_at=NOW()
		WHERE runtime_run_id=$1 AND project_id=$2 AND resource_type='MODEL_CALLS'
	`, run.ID, createdProject.ID); err != nil {
		t.Fatalf("restore unlimited Runtime model-call budget after boundary assertion: %v", err)
	}

	evidenceRepository, err := evidence.NewPostgresRepository(pool)
	if err != nil {
		t.Fatal(err)
	}
	evidenceService, err := evidence.NewService(evidenceRepository)
	if err != nil {
		t.Fatal(err)
	}
	seedEvidence, err := evidenceService.Save(ctx, evidence.SaveInput{
		ProjectID: createdProject.ID,
		EngagementID: readyEngagement.ID,
		SourceType: "USER_UPLOAD",
		SourceRef: "integration://openapi.json",
		Title: "synthetic-openapi.json",
		Summary: "Deterministic OpenAPI fixture supplied by the integration test.",
		ContentType: "application/json",
		Content: apiSchemaFixture(),
	})
	if err != nil {
		t.Fatalf("persist immutable user-supplied API schema Evidence: %v", err)
	}

	allEngagementEvidence, err := evidenceService.ListForEngagement(ctx, createdProject.ID, readyEngagement.ID, 0)
	if err != nil {
		t.Fatalf("load all Engagement Evidence with zero/unlimited limit: %v", err)
	}
	if len(allEngagementEvidence) == 0 || allEngagementEvidence[0].ID != seedEvidence.ID {
		t.Fatalf("zero Evidence limit returned %d records, want all Evidence including seed %s", len(allEngagementEvidence), seedEvidence.ID)
	}

	firstAgentLease, err := repository.ClaimNextTask(ctx, "agent-worker-a", 30)
	if err != nil || firstAgentLease == nil {
		t.Fatalf("claim first Agent Task lease: lease=%+v error=%v", firstAgentLease, err)
	}
	if firstAgentLease.TaskID != tasks[0].ID || firstAgentLease.Generation != 1 || firstAgentLease.AgentRunID == "" {
		t.Fatalf("unexpected first Agent Task lease: %+v", firstAgentLease)
	}
	var agentCountCeiling, concurrencyCeiling int64
	if err := pool.QueryRow(ctx, `
		SELECT max_amount FROM runtime_budget_counters
		WHERE runtime_run_id=$1 AND project_id=$2 AND resource_type='AGENT_COUNT'
	`, run.ID, createdProject.ID).Scan(&agentCountCeiling); err != nil {
		t.Fatalf("read default Agent count ceiling: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		SELECT max_amount FROM runtime_budget_counters
		WHERE runtime_run_id=$1 AND project_id=$2 AND resource_type='CONCURRENCY'
	`, run.ID, createdProject.ID).Scan(&concurrencyCeiling); err != nil {
		t.Fatalf("read default Agent concurrency ceiling: %v", err)
	}
	if agentCountCeiling != 0 || concurrencyCeiling != 0 {
		t.Fatalf("unconfigured Agent budgets have hidden ceilings: AgentCount=%d Concurrency=%d; want zero/unlimited",
			agentCountCeiling, concurrencyCeiling)
	}

	checkpointState, err := json.Marshal(map[string]any{"decision_round":0,"tool_results":[]any{},"tool_run_ids":[]string{},"evidence_ids":[]string{seedEvidence.ID},"pending_delegation_ids":[]string{}})
	if err != nil { t.Fatalf("marshal prior Agent checkpoint state: %v", err) }
	priorCheckpoint, err := repository.SaveAgentCheckpoint(ctx, AgentCheckpointInput{
		ProjectID: createdProject.ID, RuntimeRunID: run.ID, TaskID: firstAgentLease.TaskID,
		AgentRunID: firstAgentLease.AgentRunID, WorkerID: firstAgentLease.WorkerID, LeaseToken: firstAgentLease.Token, LeaseGeneration: firstAgentLease.Generation, CheckpointType: "PERIODIC",
		StateSnapshot: checkpointState,
		CurrentTurn: 0, CurrentStep: 1, PendingInvocationRefs: []string{}, PendingMessageIDs: []string{},
		BudgetSnapshot: json.RawMessage(`{"max_model_calls":6}`),
		ContextReference: json.RawMessage(`{"source":"expired-agent-lease"}`),
	})
	if err != nil { t.Fatalf("persist checkpoint before lease expiry: %v", err) }

	executionSnapshot, err := repository.GetRunExecutionSnapshot(ctx, createdProject.ID, run.ID)
	if err != nil {
		t.Fatalf("load persisted Runtime execution snapshot: %v", err)
	}
	if executionSnapshot.RunID != run.ID || len(executionSnapshot.PlanRevisions) != 1 ||
		executionSnapshot.PlanRevisions[0].ID != revision.ID ||
		len(executionSnapshot.Tasks) != 1 || executionSnapshot.Tasks[0].ID != tasks[0].ID ||
		len(executionSnapshot.Agents) != 1 || executionSnapshot.Agents[0].ID != firstAgentLease.AgentRunID {
		t.Fatalf("Runtime execution snapshot lost plan, Task or Agent identity: %+v", executionSnapshot)
	}
	if executionSnapshot.Agents[0].LatestCheckpoint == nil ||
		executionSnapshot.Agents[0].LatestCheckpoint.ID != priorCheckpoint.ID {
		t.Fatalf("Runtime execution snapshot did not include the immutable Agent checkpoint: %+v", executionSnapshot.Agents[0])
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
	if secondAgentLease.ResumeFromAgentRunID != firstAgentLease.AgentRunID {
		t.Fatalf("reclaimed Agent Run did not retain checkpoint lineage: %+v", secondAgentLease)
	}

	resumedSnapshot, err := repository.GetRunExecutionSnapshot(ctx, createdProject.ID, run.ID)
	if err != nil {
		t.Fatalf("load Runtime execution snapshot after Agent resume: %v", err)
	}
	if len(resumedSnapshot.Agents) != 2 {
		t.Fatalf("Runtime execution snapshot Agent count = %d, want prior and resumed Agent Runs", len(resumedSnapshot.Agents))
	}
	var sawCheckpoint, sawEmptyCheckpoint bool
	for _, agent := range resumedSnapshot.Agents {
		if agent.ID == firstAgentLease.AgentRunID && agent.LatestCheckpoint != nil {
			sawCheckpoint = agent.LatestCheckpoint.ID == priorCheckpoint.ID
		}
		if agent.ID == secondAgentLease.AgentRunID && agent.LatestCheckpoint == nil {
			sawEmptyCheckpoint = true
		}
	}
	if !sawCheckpoint || !sawEmptyCheckpoint {
		t.Fatalf("Runtime execution snapshot did not preserve checkpoint and nil-checkpoint Agent states: %+v", resumedSnapshot.Agents)
	}
	resumeLineage, err := repository.ListAgentRunResumeLineage(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID)
	if err != nil || len(resumeLineage) != 2 ||
		resumeLineage[0] != secondAgentLease.AgentRunID ||
		resumeLineage[1] != firstAgentLease.AgentRunID {
		t.Fatalf("Agent resume lineage = %v, error=%v; want current run followed by its expired predecessor", resumeLineage, err)
	}
	if _, staleErr := repository.SaveAgentCheckpoint(ctx, AgentCheckpointInput{
		ProjectID: createdProject.ID, RuntimeRunID: run.ID, TaskID: firstAgentLease.TaskID,
		AgentRunID: firstAgentLease.AgentRunID, WorkerID: firstAgentLease.WorkerID,
		LeaseToken: firstAgentLease.Token, LeaseGeneration: firstAgentLease.Generation,
		CheckpointType: "POST_TOOL", StateSnapshot: json.RawMessage(`{"stale":true}`),
		PendingInvocationRefs: []string{}, PendingMessageIDs: []string{},
	}); !errors.Is(staleErr, ErrTaskLeaseLost) {
		t.Fatalf("stale Agent lease checkpoint write error = %v, want ErrTaskLeaseLost", staleErr)
	}
	if _, err := repository.HeartbeatTask(ctx, *firstAgentLease, 30); !errors.Is(err, ErrTaskLeaseLost) {
		t.Fatalf("stale Agent Task heartbeat error = %v, want ErrTaskLeaseLost", err)
	}
	var priorAgentStatus string
	if err := pool.QueryRow(ctx, "SELECT status FROM agent_runs WHERE id = $1", firstAgentLease.AgentRunID).Scan(&priorAgentStatus); err != nil {
		t.Fatal(err)
	}
	if priorAgentStatus != "TIMED_OUT" {
		t.Fatalf("expired Agent Run status = %s, want TIMED_OUT", priorAgentStatus)
	}

	agentContext, err := repository.GetAgentTaskContext(ctx, *secondAgentLease)
	if err != nil {
		t.Fatalf("load authorized Agent task context: %v", err)
	}
	if agentContext.ResumeCheckpoint == nil || agentContext.ResumeCheckpoint.ID != priorCheckpoint.ID {
		t.Fatalf("reclaimed Agent did not restore the prior immutable checkpoint: %+v", agentContext.ResumeCheckpoint)
	}
	if agentContext.TurnID == "" ||
		agentContext.AgentProfileSnapshot.BaseDefinition != "API_SECURITY_SPECIALIST" ||
		agentContext.AgentProfileSnapshot.ProposedRole != "API Schema Assurance Specialist" ||
		agentContext.AgentProfileSnapshot.DefinitionVersion == "" ||
		!containsString(agentContext.AgentAllowedCapabilities, "api.schema_review") ||
		len(agentContext.AllowedSkills) == 0 ||
		agentContext.AgentBudget.MaxModelCalls != 0 ||
		agentContext.AgentBudget.MaxIterations != 0 ||
		len(agentContext.AuthorizationScopes) != 1 || len(agentContext.ExcludedScopes) != 1 {
		t.Fatalf("Agent Task context lost dynamic Profile snapshot, unlimited Operator-unconfigured budget, Skills, Turn or authorization scopes: %+v", agentContext)
	}


	// Exercise the persisted collaboration contracts after GetAgentTaskContext has activated the fenced Agent Run.
	childProfileID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	childRole := "Integration Delegated Evidence Analyst"
	creationKey := fmt.Sprintf("%064x", 42)
	if _, err := pool.Exec(ctx, `
		INSERT INTO agent_profiles (
			id,name,domain,description,version,input_schema,output_schema,allowed_skills,
			requested_capabilities,budget_defaults,enabled,project_id,created_by_run_id,
			base_profile_id,creation_key,is_dynamic,dynamic_instructions
		)
		SELECT $1,$2,domain,description,version,input_schema,output_schema,allowed_skills,
		       requested_capabilities,budget_defaults,TRUE,$3,$4,COALESCE(base_profile_id,id),
		       $5,TRUE,'Integration-only delegated specialist profile.'
		FROM agent_profiles WHERE id=$6
	`, childProfileID, childRole, createdProject.ID, run.ID, creationKey, agentContext.AgentProfileID); err != nil {
		t.Fatalf("create project-scoped delegated Agent Definition: %v", err)
	}
	eligibleRoles, err := repository.ListAvailableDelegationProfiles(ctx, createdProject.ID, run.ID, agentContext.Task.Domain, agentContext.AgentAllowedCapabilities)
	if err != nil { t.Fatalf("list eligible delegated Agent Definitions: %v", err) }
	if !containsAgentDelegationRole(eligibleRoles, childRole) {
		t.Fatalf("new project-scoped specialist was not exposed to its parent: %+v", eligibleRoles)
	}
	if _, err := pool.Exec(ctx, `
		UPDATE task_budgets
		SET max_duration_seconds=900,max_iterations=4,max_tool_calls=12,
		    max_model_calls=8,max_retries=2,max_concurrency=1,max_output_bytes=1048576
		WHERE task_id=$1 AND project_id=$2
	`, secondAgentLease.TaskID, createdProject.ID); err != nil {
		t.Fatalf("prepare deterministic parent delegation budget: %v", err)
	}
	delegation, err := repository.ProposeAgentDelegation(ctx, AgentDelegationProposal{
		ProjectID: createdProject.ID, RuntimeRunID: run.ID,
		ParentAgentRunID: secondAgentLease.AgentRunID, ParentTaskID: secondAgentLease.TaskID,
		ChildRole: childRole,
		Objective: "Review API authorization evidence independently and return evidence references.",
		RequiredCapabilities: []string{agentContext.AgentAllowedCapabilities[0]},
		TargetRefs: append([]string(nil), agentContext.Task.TargetRefs...),
		ContextReferences: []map[string]any{},
		ExpectedOutput: map[string]any{"schema":"agent_result_v1"},
		ProposedBudget: map[string]int64{
			"max_duration_seconds": 60, "max_iterations": 1, "max_tool_calls": 1,
			"max_model_calls": 1, "max_retries": 0, "max_concurrency": 1, "max_output_bytes": 4096,
			"max_cpu_millis": 10000, "max_memory_bytes": 16777216, "max_disk_bytes": 8388608,
		},
		CompletionCriteria: []string{"Return an evidence-linked specialist summary."},
	})
	if err != nil { t.Fatalf("propose bounded specialist delegation: %v", err) }
	replayedDelegation, replayErr := repository.ProposeAgentDelegation(ctx, AgentDelegationProposal{
		ProjectID: createdProject.ID, RuntimeRunID: run.ID,
		ParentAgentRunID: secondAgentLease.AgentRunID, ParentTaskID: secondAgentLease.TaskID,
		ChildRole: childRole,
		Objective: "Review API authorization evidence independently and return evidence references.",
		RequiredCapabilities: []string{agentContext.AgentAllowedCapabilities[0]},
		TargetRefs: append([]string(nil), agentContext.Task.TargetRefs...),
		ContextReferences: []map[string]any{},
		ExpectedOutput: map[string]any{"schema":"agent_result_v1"},
		ProposedBudget: map[string]int64{
			"max_duration_seconds": 60, "max_iterations": 1, "max_tool_calls": 1,
			"max_model_calls": 1, "max_retries": 0, "max_concurrency": 1, "max_output_bytes": 4096,
			"max_cpu_millis": 10000, "max_memory_bytes": 16777216, "max_disk_bytes": 8388608,
		},
		CompletionCriteria: []string{"Return an evidence-linked specialist summary."},
	})
	if replayErr != nil || replayedDelegation.ID != delegation.ID {
		t.Fatalf("idempotent Agent delegation retry changed its reservation: first=%+v replay=%+v error=%v",
			delegation, replayedDelegation, replayErr)
	}
	overbooked, overbookErr := repository.ProposeAgentDelegation(ctx, AgentDelegationProposal{
		ProjectID: createdProject.ID, RuntimeRunID: run.ID,
		ParentAgentRunID: secondAgentLease.AgentRunID, ParentTaskID: secondAgentLease.TaskID,
		ChildRole: childRole,
		Objective: "Independently inspect the same authorization boundary as a concurrent second specialist.",
		RequiredCapabilities: []string{agentContext.AgentAllowedCapabilities[0]},
		TargetRefs: append([]string(nil), agentContext.Task.TargetRefs...),
		ContextReferences: []map[string]any{},
		ExpectedOutput: map[string]any{"schema":"agent_result_v1"},
		ProposedBudget: map[string]int64{
			"max_duration_seconds": 1, "max_iterations": 1, "max_tool_calls": 1,
			"max_model_calls": 1, "max_retries": 0, "max_concurrency": 1, "max_output_bytes": 1,
			"max_cpu_millis": 1, "max_memory_bytes": 1, "max_disk_bytes": 1,
		},
		CompletionCriteria: []string{"Return an independent evidence-linked summary."},
	})
	if !errors.Is(overbookErr, ErrAgentDelegationBudget) {
		t.Fatalf("second concurrent child delegation error = %v, want ErrAgentDelegationBudget; unexpected proposal=%+v", overbookErr, overbooked)
	}
	acceptedDelegation, err := repository.AcceptAgentDelegation(ctx, createdProject.ID, run.ID, delegation.ID)
	if err != nil { t.Fatalf("materialize delegated child Task: %v", err) }
	if acceptedDelegation.Status != "ACCEPTED" || acceptedDelegation.ChildTaskID == "" {
		t.Fatalf("delegation was not materialized as a child Task: %+v", acceptedDelegation)
	}
	if completionErr := repository.CompleteTask(ctx, *secondAgentLease, TaskExecutionOutput{}); !errors.Is(completionErr, ErrAgentDelegationPending) {
		t.Fatalf("parent Task completion with an accepted child delegation = %v, want ErrAgentDelegationPending", completionErr)
	}
	var parentTaskStatus string
	if err := pool.QueryRow(ctx, "SELECT status FROM tasks WHERE id=$1 AND project_id=$2", secondAgentLease.TaskID, createdProject.ID).Scan(&parentTaskStatus); err != nil {
		t.Fatal(err)
	}
	if parentTaskStatus != "RUNNING" {
		t.Fatalf("parent Task status after rejected premature completion = %s, want RUNNING", parentTaskStatus)
	}
	var childParentTaskID, childSuggestedRole string
	var childTargetRefs []byte
	if err := pool.QueryRow(ctx, `
		SELECT parent_task_id::text,suggested_agent_role,target_refs
		FROM tasks WHERE id=$1 AND project_id=$2 AND runtime_run_id=$3
	`, acceptedDelegation.ChildTaskID, createdProject.ID, run.ID).Scan(&childParentTaskID,&childSuggestedRole,&childTargetRefs); err != nil {
		t.Fatalf("load delegated child Task: %v", err)
	}
	if childParentTaskID != secondAgentLease.TaskID || childSuggestedRole != childRole {
		t.Fatalf("delegated child Task lost its parent or specialist role: parent=%s role=%s", childParentTaskID, childSuggestedRole)
	}
	var childBudgetCount int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM task_budgets WHERE task_id=$1 AND project_id=$2 AND max_model_calls=1 AND max_tool_calls=1", acceptedDelegation.ChildTaskID, createdProject.ID).Scan(&childBudgetCount); err != nil {
		t.Fatal(err)
	}
	if childBudgetCount != 1 {
		t.Fatal("delegated child Task did not persist the AI-selected resource allocation within the remaining Operator-configured budget")
	}
	childLease, err := repository.ClaimNextTask(ctx, "agent-worker-child", 30)
	if err != nil || childLease == nil || childLease.TaskID != acceptedDelegation.ChildTaskID {
		t.Fatalf("claim delegated child Task: lease=%+v error=%v", childLease, err)
	}
	if childLease.ParentAgentRunID != secondAgentLease.AgentRunID {
		t.Fatalf("delegated child Agent Run parent = %s, want %s", childLease.ParentAgentRunID, secondAgentLease.AgentRunID)
	}
	if err := repository.markAgentRunRunning(ctx, *childLease); err != nil {
		t.Fatalf("activate delegated child Agent for nested delegation: %v", err)
	}
	grandchildProfileID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	grandchildRole := "Integration Nested Evidence Reviewer"
	if _, err := pool.Exec(ctx, `
		INSERT INTO agent_profiles (
			id,name,domain,description,version,input_schema,output_schema,allowed_skills,
			requested_capabilities,budget_defaults,enabled,project_id,created_by_run_id,
			base_profile_id,creation_key,is_dynamic,dynamic_instructions
		)
		SELECT $1,$2,domain,description,version,input_schema,output_schema,allowed_skills,
		       requested_capabilities,budget_defaults,TRUE,$3,$4,COALESCE(base_profile_id,id),
		       $5,TRUE,'Integration-only nested reviewer profile.'
		FROM agent_profiles WHERE id=$6
	`, grandchildProfileID, grandchildRole, createdProject.ID, run.ID,
		fmt.Sprintf("%064x", 43), childProfileID); err != nil {
		t.Fatalf("create nested delegated Agent Definition: %v", err)
	}
	grandchildDelegation, err := repository.ProposeAgentDelegation(ctx, AgentDelegationProposal{
		ProjectID: createdProject.ID, RuntimeRunID: run.ID,
		ParentAgentRunID: childLease.AgentRunID, ParentTaskID: childLease.TaskID,
		ChildRole: grandchildRole,
		Objective: "Independently review the specialist result for evidence traceability.",
		RequiredCapabilities: []string{agentContext.AgentAllowedCapabilities[0]},
		TargetRefs: append([]string(nil), agentContext.Task.TargetRefs...),
		ContextReferences: []map[string]any{},
		ExpectedOutput: map[string]any{"schema":"agent_result_v1"},
		ProposedBudget: map[string]int64{
			"max_duration_seconds": 30, "max_iterations": 1, "max_tool_calls": 1,
			"max_model_calls": 1, "max_retries": 0, "max_concurrency": 1, "max_output_bytes": 1024,
			"max_cpu_millis": 10000, "max_memory_bytes": 16777216, "max_disk_bytes": 8388608,
		},
		CompletionCriteria: []string{"Return an independent evidence traceability review."},
	})
	if err != nil {
		t.Fatalf("propose nested Agent delegation: %v", err)
	}
	acceptedGrandchild, err := repository.AcceptAgentDelegation(ctx, createdProject.ID, run.ID, grandchildDelegation.ID)
	if err != nil || acceptedGrandchild.Status != "ACCEPTED" || acceptedGrandchild.Depth != 2 ||
		acceptedGrandchild.ParentDelegationID != delegation.ID {
		t.Fatalf("nested Agent delegation lost its depth-2 parent lineage: %+v error=%v", acceptedGrandchild, err)
	}
	var persistedGrandchildDepth int
	if err := pool.QueryRow(ctx, `
		SELECT depth FROM agent_delegations
		WHERE id=$1 AND parent_delegation_id=$2 AND project_id=$3 AND runtime_run_id=$4
	`, grandchildDelegation.ID, delegation.ID, createdProject.ID, run.ID).Scan(&persistedGrandchildDepth); err != nil || persistedGrandchildDepth != 2 {
		t.Fatalf("persisted nested Agent delegation depth = %d error=%v; want 2", persistedGrandchildDepth, err)
	}

	// Race two independent child proposals for the final remaining concurrency
	// slot on the same parent Task. The parent Task row lock must serialize them.
	if _, err := pool.Exec(ctx, `
		UPDATE task_budgets SET max_duration_seconds=300,max_iterations=100,max_tool_calls=100,
		    max_model_calls=100,max_retries=100,max_concurrency=2,max_output_bytes=1048576,
		    max_cpu_millis=600000,max_memory_bytes=1073741824,max_disk_bytes=1073741824
		WHERE task_id=$1 AND project_id=$2
	`, childLease.TaskID, createdProject.ID); err != nil {
		t.Fatalf("prepare nested Agent concurrency race budget: %v", err)
	}
	type delegationRaceResult struct { item AgentDelegation; err error }
	raceStart := make(chan struct{})
	raceResults := make(chan delegationRaceResult,2)
	var delegationRaceWG sync.WaitGroup
	for index, objective := range []string{
		"Independently verify the nested API evidence chain for concurrency contender A.",
		"Independently verify the nested API evidence chain for concurrency contender B.",
	} {
		index, objective := index, objective
		delegationRaceWG.Add(1)
		go func() {
			defer delegationRaceWG.Done()
			<-raceStart
			item, proposalErr := repository.ProposeAgentDelegation(ctx, AgentDelegationProposal{
				ProjectID: createdProject.ID, RuntimeRunID: run.ID,
				ParentAgentRunID: childLease.AgentRunID, ParentTaskID: childLease.TaskID,
				ChildRole: grandchildRole, Objective: objective,
				RequiredCapabilities: []string{agentContext.AgentAllowedCapabilities[0]},
				TargetRefs: append([]string(nil), agentContext.Task.TargetRefs...),
				ContextReferences: []map[string]any{},
				ExpectedOutput: map[string]any{"schema":"agent_result_v1"},
				ProposedBudget: map[string]int64{
					"max_duration_seconds":30,"max_iterations":1,"max_tool_calls":1,
					"max_model_calls":1,"max_retries":0,"max_concurrency":1,"max_output_bytes":1024,
				"max_cpu_millis":5000,"max_memory_bytes":8388608,"max_disk_bytes":4194304,
				},
				CompletionCriteria: []string{"Return a concurrency-bounded independent review."},
			})
			raceResults <- delegationRaceResult{item:item,err:proposalErr}
		}()
		_ = index
	}
	close(raceStart)
	delegationRaceWG.Wait()
	close(raceResults)
	raceAccepted, raceBudgetRejected := 0,0
	raceAcceptedIDs := make([]string,0,1)
	for result := range raceResults {
		switch {
		case result.err == nil:
			raceAccepted++
			raceAcceptedIDs = append(raceAcceptedIDs,result.item.ID)
		case errors.Is(result.err,ErrAgentDelegationBudget):
			raceBudgetRejected++
		default:
			t.Fatalf("concurrent nested delegation proposal failed unexpectedly: %v",result.err)
		}
	}
	if raceAccepted!=1 || raceBudgetRejected!=1 {
		t.Fatalf("concurrent nested delegation race accepted=%d budget_rejected=%d; want one winner and one rejection",raceAccepted,raceBudgetRejected)
	}

	// Materialize both accepted children and verify that sibling Agents can
	// discover and exchange a durable peer message without claiming a parent
	// delegation relationship between themselves.
	if len(raceAcceptedIDs)!=1 { t.Fatalf("concurrency race winner IDs=%v",raceAcceptedIDs) }
	peerDelegation, err := repository.AcceptAgentDelegation(ctx,createdProject.ID,run.ID,raceAcceptedIDs[0])
	if err!=nil || peerDelegation.Status!="ACCEPTED" {
		t.Fatalf("accept second sibling Agent delegation: %+v error=%v",peerDelegation,err)
	}
	// The production Runtime default allows three concurrent Agent Executions.
	// This integration scenario deliberately exercises four active generations,
	// so expand only this fixture's global concurrency ceiling.
	if _,err:=pool.Exec(ctx,`
		UPDATE runtime_budget_counters SET max_amount=1000,updated_at=NOW()
		WHERE runtime_run_id=$1 AND project_id=$2 AND resource_type='CONCURRENCY'
	`,run.ID,createdProject.ID);err!=nil {
		t.Fatalf("raise isolated Runtime concurrency fixture for peer test: %v",err)
	}
	peerA,err:=repository.ClaimNextTask(ctx,"peer-agent-worker-a",30)
	if err!=nil || peerA==nil { t.Fatalf("claim first sibling Agent Task: lease=%+v error=%v",peerA,err) }
	peerB,err:=repository.ClaimNextTask(ctx,"peer-agent-worker-b",30)
	if err!=nil || peerB==nil { t.Fatalf("claim second sibling Agent Task: lease=%+v error=%v",peerB,err) }
	peerAgentA,peerAgentB:=peerA.AgentRunID,peerB.AgentRunID
	if peerAgentA==peerAgentB || !((peerA.TaskID==acceptedGrandchild.ChildTaskID && peerB.TaskID==peerDelegation.ChildTaskID) ||
		(peerB.TaskID==acceptedGrandchild.ChildTaskID && peerA.TaskID==peerDelegation.ChildTaskID)) {
		t.Fatalf("claimed sibling Agent Tasks do not match accepted delegations: A=%+v B=%+v",peerA,peerB)
	}
	relatedPeers,err:=repository.ListRelatedAgentRuns(ctx,createdProject.ID,run.ID,peerAgentA)
	if err!=nil { t.Fatalf("discover sibling Agent peers: %v",err) }
	foundPeer:=false
	for _,related:=range relatedPeers { if related.AgentRunID==peerAgentB { foundPeer=true } }
	if !foundPeer { t.Fatalf("Agent collaboration discovery omitted sibling peer %s: %+v",peerAgentB,relatedPeers) }
	peerCorrelationID,err:=identity.NewUUID()
	if err!=nil { t.Fatal(err) }
	peerMessage,err:=repository.SendAgentMessage(ctx,AgentMessageInput{
		ProjectID:createdProject.ID,RuntimeRunID:run.ID,
		SenderAgentRunID:peerAgentA,ReceiverAgentRunID:peerAgentB,
		MessageType:AgentMessageReviewRequest,CorrelationID:peerCorrelationID,
		ContentSchema:"agent_message_v1",
		Content:json.RawMessage(`{"summary":"Please independently review the evidence references from your sibling task.","evidence_refs":["integration-evidence-1"]}`),
		TrustClassification:json.RawMessage(`{"claims":"UNVERIFIED","evidence_references":"REFERENCE_ONLY"}`),
		IdempotencyKey:"runtime-peer-agent-review-request-001",
	})
	if err!=nil { t.Fatalf("persist peer-to-peer Agent message: %v",err) }
	peerInbox,err:=repository.ReceiveAgentMessages(ctx,createdProject.ID,run.ID,peerAgentB,peerB.WorkerID,10)
	if err!=nil || len(peerInbox)!=1 || peerInbox[0].ID!=peerMessage.ID {
		t.Fatalf("receive peer Agent message: inbox=%+v error=%v",peerInbox,err)
	}
	if err:=repository.AcknowledgeAgentMessage(ctx,createdProject.ID,run.ID,peerAgentB,
		peerMessage.ID,peerB.WorkerID,peerInbox[0].LeaseGeneration);err!=nil {
		t.Fatalf("acknowledge peer Agent message: %v",err)
	}
	messageSnapshot, err := repository.GetRunExecutionSnapshot(ctx, createdProject.ID, run.ID)
	if err != nil { t.Fatalf("load Agent collaboration message snapshot: %v", err) }
	var persistedMessage *RuntimeAgentMessageSnapshot
	for index := range messageSnapshot.Messages {
		if messageSnapshot.Messages[index].ID == peerMessage.ID { persistedMessage = &messageSnapshot.Messages[index]; break }
	}
	if persistedMessage == nil || persistedMessage.Status != "ACKNOWLEDGED" ||
		persistedMessage.SenderAgentRunID != peerAgentA || persistedMessage.ReceiverAgentRunID != peerAgentB ||
		persistedMessage.CorrelationID != peerCorrelationID || persistedMessage.AcknowledgedAt == nil ||
		persistedMessage.Content["summary"] != "Please independently review the evidence references from your sibling task." ||
		persistedMessage.TrustClassification["claims"] != "UNVERIFIED" {
		t.Fatalf("Runtime execution snapshot lost Agent message delivery/provenance: %+v", messageSnapshot.Messages)
	}

	pendingPeerCorrelation, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	pendingPeerMessage, err := repository.SendAgentMessage(ctx, AgentMessageInput{
		ProjectID: createdProject.ID, RuntimeRunID: run.ID,
		SenderAgentRunID: peerAgentA, ReceiverAgentRunID: peerAgentB,
		MessageType: AgentMessageProgressUpdate, CorrelationID: pendingPeerCorrelation,
		ContentSchema: "agent_message_v1",
		Content: json.RawMessage(`{"summary":"This message must be handled before the receiving Agent can complete.","evidence_refs":[]}`),
		TrustClassification: json.RawMessage(`{"claims":"UNVERIFIED","evidence_references":"REFERENCE_ONLY"}`),
		IdempotencyKey: "runtime-peer-agent-pending-completion-001",
	})
	if err != nil { t.Fatalf("send pending peer message: %v", err) }
	staleDelivery, err := repository.ReceiveAgentMessages(ctx, createdProject.ID, run.ID, peerAgentB, peerB.WorkerID, 10)
	if err != nil || len(staleDelivery) != 1 || staleDelivery[0].ID != pendingPeerMessage.ID {
		t.Fatalf("claim peer message before generation-fencing check: inbox=%+v error=%v", staleDelivery, err)
	}
	// Simulate a newer delivery generation owned by the same worker ID. Task
	// completion must not bulk-ACK it using only worker_id.
	if _, err := pool.Exec(ctx, `UPDATE agent_messages SET lease_generation=lease_generation+1 WHERE id=$1 AND project_id=$2 AND status='PROCESSING'`, pendingPeerMessage.ID, createdProject.ID); err != nil {
		t.Fatalf("advance peer message lease generation: %v", err)
	}
	if completionErr := repository.CompleteTask(ctx, *peerB, TaskExecutionOutput{}); !errors.Is(completionErr, ErrAgentInboxPending) {
		t.Fatalf("Agent Task completion bypassed inbox lease-generation fencing: %v, want ErrAgentInboxPending", completionErr)
	}
	if _, err := pool.Exec(ctx, `UPDATE agent_messages SET lease_until=NOW() WHERE id=$1 AND project_id=$2 AND status='PROCESSING'`, pendingPeerMessage.ID, createdProject.ID); err != nil {
		t.Fatalf("expire peer message lease for redelivery: %v", err)
	}
	pendingPeerInbox, err := repository.ReceiveAgentMessages(ctx, createdProject.ID, run.ID, peerAgentB, peerB.WorkerID, 10)
	if err != nil || len(pendingPeerInbox) != 1 || pendingPeerInbox[0].ID != pendingPeerMessage.ID || pendingPeerInbox[0].LeaseGeneration != staleDelivery[0].LeaseGeneration+2 {
		t.Fatalf("receive current peer message generation after completion guard: inbox=%+v error=%v", pendingPeerInbox, err)
	}
	if err := repository.AcknowledgeAgentMessage(ctx, createdProject.ID, run.ID, peerAgentB, pendingPeerMessage.ID, peerB.WorkerID, pendingPeerInbox[0].LeaseGeneration); err != nil {
		t.Fatalf("acknowledge peer message after completion guard: %v", err)
	}
	var persistedParentAgentRunID, persistedChildAgentRunID string
	if err := pool.QueryRow(ctx, "SELECT parent_agent_run_id::text FROM agent_runs WHERE id=$1", childLease.AgentRunID).Scan(&persistedParentAgentRunID); err != nil { t.Fatal(err) }
	if err := pool.QueryRow(ctx, "SELECT child_agent_run_id::text FROM agent_delegations WHERE id=$1", delegation.ID).Scan(&persistedChildAgentRunID); err != nil { t.Fatal(err) }
	if persistedParentAgentRunID != secondAgentLease.AgentRunID || persistedChildAgentRunID != childLease.AgentRunID {
		t.Fatalf("delegation lineage was not persisted: parent=%s child=%s", persistedParentAgentRunID, persistedChildAgentRunID)
	}
	relatedAgents, err := repository.ListRelatedAgentRuns(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID)
	if err != nil || !containsRelatedAgentRun(relatedAgents, childLease.AgentRunID) {
		t.Fatalf("parent Agent could not discover its delegated child: related=%+v error=%v", relatedAgents, err)
	}
	delegationTree, err := repository.ListAgentDelegationsForParent(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID)
	if err != nil {
		t.Fatalf("list recursive parent/child Agent delegation tree: %v", err)
	}
	treeIDs := make(map[string]struct{}, len(delegationTree))
	for _, item := range delegationTree { treeIDs[item.ID] = struct{}{} }
	for _, expectedID := range []string{delegation.ID, peerDelegation.ID, acceptedGrandchild.ID} {
		if _, ok := treeIDs[expectedID]; !ok {
			t.Fatalf("recursive delegation tree omitted descendant %s: %+v", expectedID, delegationTree)
		}
	}

	correlationID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	messageInput := AgentMessageInput{
		ProjectID: createdProject.ID, RuntimeRunID: run.ID,
		SenderAgentRunID: childLease.AgentRunID, ReceiverAgentRunID: secondAgentLease.AgentRunID,
		DelegationID: delegation.ID,
		MessageType: AgentMessageProgressUpdate, CorrelationID: correlationID,
		ContentSchema: "agent_message_v1",
		Content: json.RawMessage(`{"summary":"The prior lease observed a schema parsing limitation.","evidence_refs":["integration-evidence-1"]}`),
		TrustClassification: json.RawMessage(`{"claims":"UNVERIFIED","evidence_references":"REFERENCE_ONLY"}`),
		IdempotencyKey: "runtime-agent-message-idempotency-001",
	}
	sentMessage, err := repository.SendAgentMessage(ctx, messageInput)
	if err != nil { t.Fatalf("persist Agent-to-Agent message: %v", err) }
	replayedMessage, err := repository.SendAgentMessage(ctx, messageInput)
	if err != nil || replayedMessage.ID != sentMessage.ID {
		t.Fatalf("Agent message idempotency failed: first=%+v replay=%+v error=%v", sentMessage, replayedMessage, err)
	}
	mismatchedCorrelation := messageInput
	mismatchedCorrelation.CorrelationID, err = identity.NewUUID()
	if err != nil { t.Fatal(err) }
	if _, mismatchErr := repository.SendAgentMessage(ctx, mismatchedCorrelation); !errors.Is(mismatchErr, ErrAgentCollaborationInvalid) {
		t.Fatalf("idempotency key reused with a different correlation ID error=%v, want ErrAgentCollaborationInvalid", mismatchErr)
	}
	inbox, err := repository.ReceiveAgentMessages(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID, secondAgentLease.WorkerID, 10)
	if err != nil || len(inbox) != 1 || inbox[0].ID != sentMessage.ID || inbox[0].LeaseGeneration != 1 {
		t.Fatalf("receive fenced Agent mailbox message: inbox=%+v error=%v", inbox, err)
	}
	if err := repository.AcknowledgeAgentMessage(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID, sentMessage.ID, secondAgentLease.WorkerID, inbox[0].LeaseGeneration); err != nil {
		t.Fatalf("acknowledge durably processed Agent message: %v", err)
	}
	messageSnapshot, err = repository.GetRunExecutionSnapshot(ctx, createdProject.ID, run.ID)
	if err != nil {
		t.Fatalf("load Runtime execution snapshot with Agent messages: %v", err)
	}
	if len(messageSnapshot.Messages) != 3 {
		t.Fatalf("Runtime execution snapshot message count=%d, want parent-child, peer-review and inbox-completion messages: %+v",len(messageSnapshot.Messages),messageSnapshot.Messages)
	}
	foundParentChildMessage:=false
	for _, snapshotMessage:=range messageSnapshot.Messages {
		if snapshotMessage.ID!=sentMessage.ID { continue }
		foundParentChildMessage=true
		if snapshotMessage.SenderAgentRunID!=childLease.AgentRunID ||
			snapshotMessage.ReceiverAgentRunID!=secondAgentLease.AgentRunID ||
			snapshotMessage.Status!="ACKNOWLEDGED" ||
			snapshotMessage.Content["summary"]!="The prior lease observed a schema parsing limitation." ||
			snapshotMessage.TrustClassification["claims"]!="UNVERIFIED" {
			t.Fatalf("Runtime execution snapshot corrupted parent-child Agent message provenance: %+v",snapshotMessage)
		}
	}
	if !foundParentChildMessage {
		t.Fatalf("Runtime execution snapshot omitted parent-child Agent message %s: %+v",sentMessage.ID,messageSnapshot.Messages)
	}
	resumeMessageID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	resumeMessageCorrelation, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	_, err = pool.Exec(ctx, `
		INSERT INTO agent_messages (
			id,project_id,runtime_run_id,sender_agent_run_id,receiver_agent_run_id,delegation_id,
			message_type,correlation_id,content_schema,content,trust_classification,idempotency_key,
			status,attempts,max_attempts,lease_generation,expires_at
		) VALUES (
			$1,$2,$3,$4,$5,$6,'PROGRESS_UPDATE',$7,'agent_message_v1',$8::jsonb,$9::jsonb,$10,
			'PENDING',0,5,0,NOW()+INTERVAL '1 hour'
		)
	`, resumeMessageID, createdProject.ID, run.ID, childLease.AgentRunID, firstAgentLease.AgentRunID,
		delegation.ID, resumeMessageCorrelation,
		json.RawMessage(`{"summary":"A message persisted against the previous Agent Run must be visible after resume.","evidence_refs":[]}`),
		json.RawMessage(`{"claims":"UNVERIFIED"}`), "runtime-resume-lineage-message-001")
	if err != nil { t.Fatalf("insert pre-resume Agent inbox message: %v", err) }
	resumeInbox, err := repository.ReceiveAgentMessages(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID, secondAgentLease.WorkerID, 10)
	if err != nil || len(resumeInbox) != 1 || resumeInbox[0].ID != resumeMessageID ||
		resumeInbox[0].ReceiverAgentRunID != firstAgentLease.AgentRunID {
		t.Fatalf("resumed Agent did not receive prior-run inbox message: inbox=%+v error=%v", resumeInbox, err)
	}
	if err := repository.AcknowledgeAgentMessage(ctx, createdProject.ID, run.ID, resumeInbox[0].ReceiverAgentRunID,
		resumeInbox[0].ID, secondAgentLease.WorkerID, resumeInbox[0].LeaseGeneration); err != nil {
		t.Fatalf("acknowledge prior-run inbox message from resumed Agent: %v", err)
	}
	redeliveryCorrelationID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	redeliveryInput := messageInput
	redeliveryInput.CorrelationID = redeliveryCorrelationID
	redeliveryInput.IdempotencyKey = "runtime-agent-message-redelivery-001"
	redeliveryInput.Content = json.RawMessage(`{"summary":"redelivery lease test","evidence_refs":[]}`)
	redeliveryMessage, err := repository.SendAgentMessage(ctx, redeliveryInput)
	if err != nil { t.Fatalf("send redelivery test message: %v", err) }
	firstDelivery, err := repository.ReceiveAgentMessages(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID, secondAgentLease.WorkerID, 10)
	if err != nil || len(firstDelivery) != 1 || firstDelivery[0].LeaseGeneration != 1 { t.Fatalf("first message delivery: %+v error=%v", firstDelivery, err) }
	if err := repository.ExtendAgentMessageLease(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID,
		redeliveryMessage.ID, secondAgentLease.WorkerID, firstDelivery[0].LeaseGeneration); err != nil {
		t.Fatalf("extend active Agent message lease: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE agent_messages SET lease_until=NOW()-INTERVAL '1 second' WHERE id=$1", redeliveryMessage.ID); err != nil { t.Fatal(err) }
	secondDelivery, err := repository.ReceiveAgentMessages(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID, secondAgentLease.WorkerID, 10)
	if err != nil || len(secondDelivery) != 1 || secondDelivery[0].LeaseGeneration != 2 || secondDelivery[0].Attempts != 2 {
		t.Fatalf("expired Agent message was not safely redelivered: %+v error=%v", secondDelivery, err)
	}
	if err := repository.ExtendAgentMessageLease(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID,
		redeliveryMessage.ID, secondAgentLease.WorkerID, firstDelivery[0].LeaseGeneration); !errors.Is(err, ErrAgentMessageUnavailable) {
		t.Fatalf("stale mailbox lease generation extension error=%v, want ErrAgentMessageUnavailable", err)
	}
	if err := repository.AcknowledgeAgentMessage(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID,
		redeliveryMessage.ID, secondAgentLease.WorkerID, firstDelivery[0].LeaseGeneration); !errors.Is(err, ErrAgentMessageUnavailable) {
		t.Fatalf("stale mailbox lease generation acknowledgement error=%v, want ErrAgentMessageUnavailable", err)
	}
	if err := repository.AcknowledgeAgentMessage(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID, redeliveryMessage.ID, secondAgentLease.WorkerID, secondDelivery[0].LeaseGeneration); err != nil { t.Fatalf("acknowledge redelivered Agent message: %v", err) }
	inbox, err = repository.ReceiveAgentMessages(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID, secondAgentLease.WorkerID, 10)
	if err != nil || len(inbox) != 0 {
		t.Fatalf("acknowledged Agent message was redelivered: inbox=%+v error=%v", inbox, err)
	}

	// Explicit NACK uses a fenced lease and exponential delay; no worker can immediately hot-loop.
	nackCorrelationID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	nackInput := messageInput
	nackInput.CorrelationID = nackCorrelationID
	nackInput.IdempotencyKey = "runtime-agent-message-nack-backoff-001"
	nackInput.Content = json.RawMessage(`{"summary":"exercise explicit retry backoff","evidence_refs":[]}`)
	nackMessage, err := repository.SendAgentMessage(ctx, nackInput)
	if err != nil { t.Fatalf("send NACK backoff message: %v", err) }
	nackDelivery, err := repository.ReceiveAgentMessages(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID, "nack-worker-a", 1)
	if err != nil || len(nackDelivery) != 1 || nackDelivery[0].ID != nackMessage.ID { t.Fatalf("claim NACK message: %+v error=%v", nackDelivery, err) }
	if err := repository.NackAgentMessage(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID, nackMessage.ID, "nack-worker-a", nackDelivery[0].LeaseGeneration, "MODEL_TEMPORARY_FAILURE", "temporary model gateway error"); err != nil { t.Fatalf("NACK failed message: %v", err) }
	if immediate, err := repository.ReceiveAgentMessages(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID, "nack-worker-b", 1); err != nil || len(immediate) != 0 { t.Fatalf("message bypassed retry backoff: %+v error=%v", immediate, err) }
	if _, err := pool.Exec(ctx, "UPDATE agent_messages SET lease_until=NOW()-INTERVAL '1 second' WHERE id=$1", nackMessage.ID); err != nil { t.Fatal(err) }
	nackRedelivery, err := repository.ReceiveAgentMessages(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID, "nack-worker-b", 1)
	if err != nil || len(nackRedelivery) != 1 || nackRedelivery[0].ID != nackMessage.ID || nackRedelivery[0].Attempts != 2 || nackRedelivery[0].LeaseGeneration != 2 { t.Fatalf("NACK message did not redeliver with a new fenced lease: %+v error=%v", nackRedelivery, err) }
	if err := repository.AcknowledgeAgentMessage(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID, nackMessage.ID, "nack-worker-b", nackRedelivery[0].LeaseGeneration); err != nil { t.Fatalf("acknowledge NACK redelivery: %v", err) }

	// Multi-worker pressure: 12 competing workers claim 24 messages in batches of two.
	const pressureMessages, pressureWorkers = 24, 12
	for index := 0; index < pressureMessages; index++ {
		correlation, idErr := identity.NewUUID(); if idErr != nil { t.Fatal(idErr) }
		input := messageInput; input.CorrelationID = correlation
		input.IdempotencyKey = fmt.Sprintf("runtime-agent-message-pressure-%03d", index)
		input.Content = json.RawMessage(fmt.Sprintf(`{"summary":"pressure message %d","evidence_refs":[]}`, index))
		if _, sendErr := repository.SendAgentMessage(ctx, input); sendErr != nil { t.Fatalf("persist pressure message %d: %v", index, sendErr) }
	}
	pressureStart := make(chan struct{})
	type pressureResult struct { worker string; messages []AgentMessage; err error }
	pressureResults := make(chan pressureResult, pressureWorkers)
	var pressureWG sync.WaitGroup
	for workerIndex := 0; workerIndex < pressureWorkers; workerIndex++ {
		worker := fmt.Sprintf("pressure-worker-%02d", workerIndex)
		pressureWG.Add(1)
		go func() { defer pressureWG.Done(); <-pressureStart; messages, receiveErr := repository.ReceiveAgentMessages(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID, worker, 2); pressureResults <- pressureResult{worker: worker, messages: messages, err: receiveErr} }()
	}
	close(pressureStart); pressureWG.Wait(); close(pressureResults)
	claimed := make(map[string]string, pressureMessages)
	for result := range pressureResults {
		if result.err != nil { t.Fatalf("multi-worker mailbox pressure claim by %s: %v", result.worker, result.err) }
		for _, message := range result.messages { if previous, exists := claimed[message.ID]; exists { t.Fatalf("message %s claimed by both %s and %s", message.ID, previous, result.worker) }; claimed[message.ID] = result.worker }
	}
	if len(claimed) != pressureMessages { t.Fatalf("multi-worker pressure claimed %d/%d messages; workers must not lose mailbox work", len(claimed), pressureMessages) }
	for messageID, worker := range claimed {
		var generation int64
		if err := pool.QueryRow(ctx, "SELECT lease_generation FROM agent_messages WHERE id=$1", messageID).Scan(&generation); err != nil { t.Fatal(err) }
		if err := repository.AcknowledgeAgentMessage(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID, messageID, worker, generation); err != nil { t.Fatalf("acknowledge pressure message %s: %v", messageID, err) }
	}
	concurrentCorrelationID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	concurrentInput := messageInput
	concurrentInput.CorrelationID = concurrentCorrelationID
	concurrentInput.IdempotencyKey = "runtime-agent-message-concurrent-claim-001"
	concurrentInput.Content = json.RawMessage(`{"summary":"concurrent mailbox claim","evidence_refs":[]}`)
	concurrentMessage, err := repository.SendAgentMessage(ctx, concurrentInput)
	if err != nil { t.Fatalf("send concurrent mailbox test message: %v", err) }
	startClaims := make(chan struct{})
	type claimResult struct { worker string; messages []AgentMessage; err error }
	claimResults := make(chan claimResult,2)
	var claimWG sync.WaitGroup
	for _, worker := range []string{"mailbox-worker-a","mailbox-worker-b"} {
		worker := worker
		claimWG.Add(1)
		go func() {
			defer claimWG.Done()
			<-startClaims
			items, claimErr := repository.ReceiveAgentMessages(ctx, createdProject.ID, run.ID,
				secondAgentLease.AgentRunID, worker, 10)
			claimResults <- claimResult{worker:worker,messages:items,err:claimErr}
		}()
	}
	close(startClaims)
	claimWG.Wait()
	close(claimResults)
	claimWinners:=0
	var concurrentLease AgentMessage
	for result := range claimResults {
		if result.err != nil { t.Fatalf("concurrent mailbox claim by %s: %v",result.worker,result.err) }
		for _, item := range result.messages {
			if item.ID==concurrentMessage.ID { claimWinners++; concurrentLease=item }
		}
	}
	if claimWinners!=1 || concurrentLease.LeaseGeneration!=1 {
		t.Fatalf("SKIP LOCKED mailbox claim winners=%d lease=%+v; want exactly one generation-1 winner",claimWinners,concurrentLease)
	}
	if err := repository.AcknowledgeAgentMessage(ctx,createdProject.ID,run.ID,secondAgentLease.AgentRunID,
		concurrentMessage.ID,concurrentLease.LeaseOwner,concurrentLease.LeaseGeneration); err!=nil {
		t.Fatalf("acknowledge concurrent mailbox winner: %v",err)
	}

	exhaustedCorrelationID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	exhaustedInput:=messageInput
	exhaustedInput.CorrelationID=exhaustedCorrelationID
	exhaustedInput.IdempotencyKey="runtime-agent-message-exhausted-001"
	exhaustedInput.Content=json.RawMessage(`{"summary":"delivery retry exhaustion","evidence_refs":[]}`)
	exhaustedMessage,err:=repository.SendAgentMessage(ctx,exhaustedInput)
	if err!=nil { t.Fatalf("send retry exhaustion message: %v",err) }
	firstExhaustedDelivery,err:=repository.ReceiveAgentMessages(ctx,createdProject.ID,run.ID,secondAgentLease.AgentRunID,"retry-worker",10)
	if err!=nil || len(firstExhaustedDelivery)!=1 || firstExhaustedDelivery[0].ID!=exhaustedMessage.ID {
		t.Fatalf("claim retry exhaustion message: %+v error=%v",firstExhaustedDelivery,err)
	}
	if _,err:=pool.Exec(ctx,`UPDATE agent_messages SET max_attempts=1,attempts=1,lease_until=NOW()-INTERVAL '1 second' WHERE id=$1`,exhaustedMessage.ID);err!=nil { t.Fatal(err) }
	if retried,err:=repository.ReceiveAgentMessages(ctx,createdProject.ID,run.ID,secondAgentLease.AgentRunID,"retry-worker",10);err!=nil || len(retried)!=0 {
		t.Fatalf("exhausted message should not be redelivered: messages=%+v error=%v",retried,err)
	}
	var exhaustedStatus,exhaustedCode string
	if err:=pool.QueryRow(ctx,"SELECT status,last_error_code FROM agent_messages WHERE id=$1",exhaustedMessage.ID).Scan(&exhaustedStatus,&exhaustedCode);err!=nil { t.Fatal(err) }
	if exhaustedStatus!="FAILED" || exhaustedCode!="DELIVERY_ATTEMPTS_EXHAUSTED" {
		t.Fatalf("retry exhaustion terminal state=%s code=%s",exhaustedStatus,exhaustedCode)
	}

	cancelNoticeCorrelationID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	cancelNoticeInput := messageInput
	cancelNoticeInput.CorrelationID = cancelNoticeCorrelationID
	cancelNoticeInput.IdempotencyKey = "runtime-agent-message-cancelled-child-001"
	cancelNoticeInput.MessageType = AgentMessageProgressUpdate
	cancelNoticeInput.Content = json.RawMessage(`{"summary":"pending message must expire when its sender subtree is cancelled","evidence_refs":[]}`)
	cancelNotice, err := repository.SendAgentMessage(ctx, cancelNoticeInput)
	if err != nil { t.Fatalf("create pending message for cancellation test: %v",err) }
	partialEvidence, err := evidenceService.Save(ctx, evidence.SaveInput{
		ProjectID: createdProject.ID, EngagementID: readyEngagement.ID, TaskID: childLease.TaskID,
		SourceType: "TOOL_OUTPUT", SourceRef: "integration://partial-specialist",
		Title: "Partial specialist evidence", Summary: "Evidence persisted before specialist cancellation.",
		ContentType: "application/json", Content: []byte(`{"partial":true,"source":"child-agent"}`),
	})
	if err != nil {
		t.Fatalf("persist partial child Evidence before cancellation: %v", err)
	}
	partialEvidenceID := partialEvidence.ID

	// Attach a Console Turn and a live Dispatch to the delegated Agent Run.
	// Cancelling the delegation tree must publish both durable UI state and a
	// replayable Control Turn event, not only mutate Agent/Task rows.
	delegationConsoleConversationID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	delegationConsoleMessageID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	delegationConsoleTurnID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	delegationConsoleDispatchID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	if _, err := pool.Exec(ctx, `
		INSERT INTO control_conversations (id, owner_user_id, workspace_id, project_id, engagement_id, title)
		VALUES ($1, $2, $3, $4, $5, 'Delegation cancellation event integration')
	`, delegationConsoleConversationID, admin.User.ID, admin.WorkspaceID, createdProject.ID, readyEngagement.ID); err != nil {
		t.Fatalf("create delegation cancellation Console conversation: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO control_messages (id, conversation_id, role, sender_user_id, content)
		VALUES ($1, $2, 'USER_MESSAGE', $3, 'Cancel the specialist delegation tree')
	`, delegationConsoleMessageID, delegationConsoleConversationID, admin.User.ID); err != nil {
		t.Fatalf("create delegation cancellation Console source message: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO control_turns (
			id, conversation_id, source_message_id, initiating_user_id,
			source_type, project_id, engagement_id, status
		) VALUES ($1, $2, $3, $4, 'HUMAN_MESSAGE', $5, $6, 'RUNNING')
	`, delegationConsoleTurnID, delegationConsoleConversationID, delegationConsoleMessageID,
		admin.User.ID, createdProject.ID, readyEngagement.ID); err != nil {
		t.Fatalf("create delegation cancellation Console Turn: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		UPDATE runtime_runs
		SET source_type='MANUAL_CONSOLE', source_command_id=NULL, source_control_turn_id=$1
		WHERE id=$2 AND project_id=$3
	`, delegationConsoleTurnID, run.ID, createdProject.ID); err != nil {
		t.Fatalf("attach Console Turn to delegated Runtime Run: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO control_agent_dispatches (
			id, conversation_id, command_turn_id, project_id,
			agent_execution_id, agent_type, agent_name, assigned_objective, status, started_at
		) VALUES ($1, $2, $3, $4, $5, 'SPECIALIST', 'delegated-specialist', 'cancel subtree fixture', 'RUNNING', NOW())
	`, delegationConsoleDispatchID, delegationConsoleConversationID, delegationConsoleTurnID,
		createdProject.ID, childLease.AgentRunID); err != nil {
		t.Fatalf("create delegated Console Dispatch fixture: %v", err)
	}

	if err := repository.CancelAgentDelegation(ctx, createdProject.ID, run.ID, delegation.ID,
		"Integration test verifies cascading cancellation and concurrency release."); err != nil {
		t.Fatalf("cancel parent delegation and all active descendants: %v", err)
	}
	replayedAfterCancellation, replayErr := repository.SendAgentMessage(ctx, cancelNoticeInput)
	if replayErr != nil || replayedAfterCancellation.ID != cancelNotice.ID {
		t.Fatalf("idempotent Agent message replay after participant cancellation: message=%+v error=%v", replayedAfterCancellation, replayErr)
	}
	if err := repository.CancelAgentDelegation(ctx, createdProject.ID, run.ID, delegation.ID,
		"Repeated cancellation must be idempotent."); err != nil {
		t.Fatalf("repeat Agent delegation cancellation idempotently: %v", err)
	}
	var cancelledParentDelegation, cancelledGrandchildDelegation string
	if err := pool.QueryRow(ctx, "SELECT status FROM agent_delegations WHERE id=$1", delegation.ID).Scan(&cancelledParentDelegation); err != nil { t.Fatal(err) }
	if err := pool.QueryRow(ctx, "SELECT status FROM agent_delegations WHERE id=$1", grandchildDelegation.ID).Scan(&cancelledGrandchildDelegation); err != nil { t.Fatal(err) }
	if cancelledParentDelegation != "CANCELLED" || cancelledGrandchildDelegation != "CANCELLED" {
		t.Fatalf("cascading delegation statuses parent=%s grandchild=%s; want both CANCELLED", cancelledParentDelegation, cancelledGrandchildDelegation)
	}
	var delegatedDispatchStatus string
	if err := pool.QueryRow(ctx, "SELECT status FROM control_agent_dispatches WHERE id=$1", delegationConsoleDispatchID).Scan(&delegatedDispatchStatus); err != nil {
		t.Fatalf("read cancelled delegated Console Dispatch: %v", err)
	}
	if delegatedDispatchStatus != "CANCELLED" {
		t.Fatalf("delegated Console Dispatch status=%s, want CANCELLED", delegatedDispatchStatus)
	}
	var delegationCancelEventCount int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM control_turn_events
		WHERE command_turn_id=$1 AND event_type='AGENT_DELEGATION_CANCELLED'
	`, delegationConsoleTurnID).Scan(&delegationCancelEventCount); err != nil {
		t.Fatalf("read delegated Console cancellation event: %v", err)
	}
	if delegationCancelEventCount != 1 {
		t.Fatalf("delegated Console cancellation events=%d, want exactly one", delegationCancelEventCount)
	}
	var partialEvidencePreserved bool
	if err := pool.QueryRow(ctx, `
		SELECT COALESCE(result_summary->'evidence_ids','[]'::jsonb) @> jsonb_build_array($2::text)
		FROM agent_delegations WHERE id=$1
	`, delegation.ID, partialEvidenceID).Scan(&partialEvidencePreserved); err != nil {
		t.Fatalf("read cancelled delegation partial Evidence references: %v", err)
	}
	if !partialEvidencePreserved {
		t.Fatal("cancelled child delegation did not preserve its already-persisted partial Evidence ID")
	}
	terminalMessageCorrelation, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	_, terminalMessageErr := repository.SendAgentMessage(ctx, AgentMessageInput{
		ProjectID: createdProject.ID, RuntimeRunID: run.ID,
		SenderAgentRunID: secondAgentLease.AgentRunID, ReceiverAgentRunID: peerAgentB,
		MessageType: AgentMessageProgressUpdate, CorrelationID: terminalMessageCorrelation,
		ContentSchema: "agent_message_v1",
		Content: json.RawMessage(`{"summary":"This receiver is already cancelled.","evidence_refs":[]}`),
		TrustClassification: json.RawMessage(`{"claims":"UNVERIFIED"}`),
		IdempotencyKey: "runtime-agent-message-terminal-receiver-001",
	})
	if !errors.Is(terminalMessageErr, ErrAgentMessageUnavailable) {
		t.Fatalf("sending to a terminal Agent Run error=%v, want ErrAgentMessageUnavailable", terminalMessageErr)
	}
	for _, raceDelegationID := range raceAcceptedIDs {
		var raceStatus string
		if err := pool.QueryRow(ctx,"SELECT status FROM agent_delegations WHERE id=$1",raceDelegationID).Scan(&raceStatus); err != nil { t.Fatal(err) }
		if raceStatus!="CANCELLED" { t.Fatalf("accepted concurrency-race proposal status=%s; want CANCELLED with parent subtree",raceStatus) }
	}
	var cancelledChildTask, cancelledGrandchildTask, cancelledChildAgent string
	if err := pool.QueryRow(ctx, "SELECT status FROM tasks WHERE id=$1", childLease.TaskID).Scan(&cancelledChildTask); err != nil { t.Fatal(err) }
	if err := pool.QueryRow(ctx, "SELECT status FROM tasks WHERE id=$1", acceptedGrandchild.ChildTaskID).Scan(&cancelledGrandchildTask); err != nil { t.Fatal(err) }
	if err := pool.QueryRow(ctx, "SELECT status FROM agent_runs WHERE id=$1", childLease.AgentRunID).Scan(&cancelledChildAgent); err != nil { t.Fatal(err) }
	if cancelledChildTask != "CANCELLED" || cancelledGrandchildTask != "CANCELLED" || cancelledChildAgent != "CANCELLED" {
		t.Fatalf("cascading child lifecycle states task=%s grandchild_task=%s child_agent=%s; want all CANCELLED",
			cancelledChildTask, cancelledGrandchildTask, cancelledChildAgent)
	}
	for _, peerLease := range []TaskLease{*peerA,*peerB} {
		var taskStatus,agentStatus string
		if err:=pool.QueryRow(ctx,"SELECT status FROM tasks WHERE id=$1",peerLease.TaskID).Scan(&taskStatus);err!=nil { t.Fatal(err) }
		if err:=pool.QueryRow(ctx,"SELECT status FROM agent_runs WHERE id=$1",peerLease.AgentRunID).Scan(&agentStatus);err!=nil { t.Fatal(err) }
		if taskStatus!="CANCELLED" || agentStatus!="CANCELLED" {
			t.Fatalf("peer descendant cancellation task=%s agent=%s; want both CANCELLED",taskStatus,agentStatus)
		}
	}
	var cancelledMailboxStatus string
	if err := pool.QueryRow(ctx,"SELECT status FROM agent_messages WHERE id=$1",cancelNotice.ID).Scan(&cancelledMailboxStatus); err != nil { t.Fatal(err) }
	if cancelledMailboxStatus!="EXPIRED" {
		t.Fatalf("message from cancelled child Agent status=%s; want EXPIRED",cancelledMailboxStatus)
	}
	var childLeaseCount, childReservationCount int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM task_leases WHERE task_id=ANY($1::uuid[])", []string{childLease.TaskID, acceptedGrandchild.ChildTaskID, peerA.TaskID, peerB.TaskID}).Scan(&childLeaseCount); err != nil { t.Fatal(err) }
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM runtime_budget_reservations WHERE agent_run_id=$1 AND resource_type='CONCURRENCY' AND status='RESERVED'", childLease.AgentRunID).Scan(&childReservationCount); err != nil { t.Fatal(err) }
	if childLeaseCount != 0 || childReservationCount != 0 {
		t.Fatalf("cancellation left active leases/reservations: leases=%d reservations=%d", childLeaseCount, childReservationCount)
	}

	checkpoint, err := repository.SaveAgentCheckpoint(ctx, AgentCheckpointInput{
		ProjectID: createdProject.ID, RuntimeRunID: run.ID, TaskID: secondAgentLease.TaskID,
		AgentRunID: secondAgentLease.AgentRunID, WorkerID: secondAgentLease.WorkerID, LeaseToken: secondAgentLease.Token, LeaseGeneration: secondAgentLease.Generation, CheckpointType: "PERIODIC",
		StateSnapshot: json.RawMessage(`{"decision_round":1,"tool_results":[],"pending_delegation_ids":[]}`),
		CurrentTurn: 1, CurrentStep: 0, LastEventSequence: 0,
		PendingInvocationRefs: []string{}, PendingMessageIDs: []string{},
		BudgetSnapshot: json.RawMessage(`{"max_model_calls":6}`),
		ContextReference: json.RawMessage(`{"source":"postgres-runtime-integration"}`),
	})
	if err != nil { t.Fatalf("persist immutable Agent checkpoint: %v", err) }
	latestCheckpoint, err := repository.LatestAgentCheckpoint(ctx, createdProject.ID, run.ID, secondAgentLease.AgentRunID)
	if err != nil || latestCheckpoint.ID != checkpoint.ID || len(latestCheckpoint.StateHash) != 64 {
		t.Fatalf("verify latest Agent checkpoint: checkpoint=%+v error=%v", latestCheckpoint, err)
	}
secondCheckpoint, err := repository.SaveAgentCheckpoint(ctx, AgentCheckpointInput{
		ProjectID: createdProject.ID, RuntimeRunID: run.ID, TaskID: secondAgentLease.TaskID,
		AgentRunID: secondAgentLease.AgentRunID, WorkerID: secondAgentLease.WorkerID,
		LeaseToken: secondAgentLease.Token, LeaseGeneration: secondAgentLease.Generation,
		CheckpointType: "POST_TOOL",
		StateSnapshot: json.RawMessage(`{"decision_round":2,"tool_results":[{"tool":"api.schema_review","status":"completed"}],"pending_delegation_ids":[]}`),
		CurrentTurn: 2, CurrentStep: 3, PendingInvocationRefs: []string{}, PendingMessageIDs: []string{},
		BudgetSnapshot: json.RawMessage(`{"max_model_calls":6,"used_model_calls":2}`),
		ContextReference: json.RawMessage(`{"source":"postgres-runtime-integration","checkpoint":"after-tool"}`),
	})
	if err != nil { t.Fatalf("persist second immutable Agent checkpoint: %v", err) }
	historySnapshot, err := repository.GetRunExecutionSnapshot(ctx, createdProject.ID, run.ID)
	if err != nil { t.Fatalf("load full Agent checkpoint history: %v", err) }
	var secondAgentHistory []RuntimeCheckpointSnapshot
	var secondAgentLatestID string
	for _, agent := range historySnapshot.Agents {
		if agent.ID == secondAgentLease.AgentRunID {
			secondAgentHistory = agent.Checkpoints
			if agent.LatestCheckpoint != nil { secondAgentLatestID = agent.LatestCheckpoint.ID }
		}
	}
	if len(secondAgentHistory) != 2 || secondAgentHistory[0].ID != checkpoint.ID ||
		secondAgentHistory[1].ID != secondCheckpoint.ID || secondAgentLatestID != secondCheckpoint.ID {
		t.Fatalf("Agent checkpoint history/latest = %+v latest=%s, want two ordered checkpoints and latest %s", secondAgentHistory, secondAgentLatestID, secondCheckpoint.ID)
	}

	if _, immutableErr := pool.Exec(ctx, "UPDATE agent_checkpoints SET state_snapshot='{}'::jsonb WHERE id=$1", checkpoint.ID); immutableErr == nil {
		t.Fatal("immutable Agent checkpoint accepted an in-place state mutation")
	}

	builtinTools, err := toolgateway.NewBuiltinRegistry(evidenceService, pool)
	if err != nil {
		t.Fatalf("register builtin assessment tools: %v", err)
	}
	policyEngine := policy.NewEngine("policy-v1", nil)
	toolService, err := toolgateway.NewService(pool, evidenceService, policyEngine, builtinTools)
	if err != nil {
		t.Fatalf("initialize Tool Gateway: %v", err)
	}
	agentWorker, err := NewAgentTaskWorker(repository, modelClient, toolService, evidenceService, AgentTaskWorkerConfig{
		WorkerID: "agent-worker-b", LeaseSeconds: 30, PollInterval: time.Second,
	})
	if err != nil {
		t.Fatalf("initialize Agent Task Worker: %v", err)
	}
	skillRegistry, err := skillruntime.NewBuiltinRegistry()
	if err != nil {
		t.Fatalf("load built-in Agent Skills: %v", err)
	}
	agentWorker.SetSkillRegistry(skillRegistry)
	// The peer concurrency assertion is complete. Leave the rest of the
	// end-to-end Agent execution scenario unlimited at Run and Task scope.
	if _, err := pool.Exec(ctx, `
		UPDATE runtime_budget_counters SET max_amount=0,updated_at=NOW()
		WHERE runtime_run_id=$1 AND project_id=$2 AND resource_type = 'CONCURRENCY'
	`, run.ID, createdProject.ID); err != nil {
		t.Fatalf("restore unlimited Runtime concurrency after peer assertion: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		UPDATE task_budgets
		SET max_duration_seconds=0,max_iterations=0,max_tool_calls=0,max_model_calls=0,
		    max_retries=0,max_concurrency=0,max_output_bytes=0,max_cpu_millis=0,
		    max_memory_bytes=0,max_disk_bytes=0
		WHERE task_id=$1 AND project_id=$2
	`, secondAgentLease.TaskID, createdProject.ID); err != nil {
		t.Fatalf("configure unlimited delegated Agent test budget: %v", err)
	}
	if err := agentWorker.executeWithHeartbeat(ctx, *secondAgentLease); err != nil {
		var runBudgetState, taskBudgetState string
		_ = pool.QueryRow(ctx, `
			SELECT COALESCE(string_agg(
				format('%s used=%s reserved=%s max=%s',resource_type,used_amount,reserved_amount,max_amount),
				';' ORDER BY resource_type
			),'none')
			FROM runtime_budget_counters WHERE runtime_run_id=$1 AND project_id=$2
		`, run.ID, createdProject.ID).Scan(&runBudgetState)
		_ = pool.QueryRow(ctx, `
			SELECT COALESCE(to_jsonb(budget)::text,'none')
			FROM task_budgets budget WHERE task_id=$1 AND project_id=$2
		`, secondAgentLease.TaskID, createdProject.ID).Scan(&taskBudgetState)
		t.Fatalf("execute LLM-directed Agent, static API tool and Evidence analysis: %v; Run counters=%s; Task budget=%s",
			err, runBudgetState, taskBudgetState)
	}

	var toolCallsUsed, toolCallsReserved, toolCallsMaximum int64
	if err := pool.QueryRow(ctx, `
		SELECT used_amount, reserved_amount, max_amount
		FROM runtime_budget_counters
		WHERE runtime_run_id=$1 AND project_id=$2 AND resource_type='TOOL_CALLS'
	`, run.ID, createdProject.ID).Scan(&toolCallsUsed, &toolCallsReserved, &toolCallsMaximum); err != nil {
		t.Fatalf("read first-use Tool-call budget counter: %v", err)
	}
	if toolCallsUsed != 1 || toolCallsReserved != 0 || toolCallsMaximum != 0 {
		t.Fatalf("first-use Tool-call counter = used:%d reserved:%d max:%d, want committed one call with zero/unlimited ceiling",
			toolCallsUsed, toolCallsReserved, toolCallsMaximum)
	}

	var taskToolCallsUsed, taskToolCallsMaximum int64
	if err := pool.QueryRow(ctx, `
		SELECT used_tool_calls, max_tool_calls FROM task_budgets
		WHERE task_id=$1 AND project_id=$2
	`, secondAgentLease.TaskID, createdProject.ID).Scan(&taskToolCallsUsed, &taskToolCallsMaximum); err != nil {
		t.Fatalf("read Task Tool-call budget: %v", err)
	}
	if taskToolCallsUsed != 1 || taskToolCallsMaximum != 0 {
		t.Fatalf("Task Tool-call budget = used:%d max:%d, want one committed call with zero/unlimited ceiling",
			taskToolCallsUsed, taskToolCallsMaximum)
	}

	var findingID, findingStatus, judgeModelID, judgePromptVersion string
	var reviewedAt time.Time
	if err := pool.QueryRow(ctx, `
		SELECT id::text, status, judge_model_id::text, judge_prompt_version, reviewed_at
		FROM findings
		WHERE engagement_id = $1 AND title = $2
	`, readyEngagement.ID, "API operation has no declared security requirement").Scan(
		&findingID, &findingStatus, &judgeModelID, &judgePromptVersion, &reviewedAt,
	); err != nil {
		t.Fatalf("load independently reviewed Finding: %v", err)
	}
	if findingStatus != "UNDER_REVIEW" {
		t.Fatalf("Finding status = %s, want UNDER_REVIEW because static schema evidence cannot prove runtime exploitability", findingStatus)
	}
	if judgeModelID == "" || judgePromptVersion != findingJudgePromptVersion || reviewedAt.IsZero() {
		t.Fatalf("Finding Judge provenance is incomplete: model=%q prompt=%q reviewed_at=%v", judgeModelID, judgePromptVersion, reviewedAt)
	}
	assessmentRepository, err := assessment.NewPostgresRepository(pool)
	if err != nil {
		t.Fatalf("initialize assessment result repository: %v", err)
	}
	assessmentService, err := assessment.NewService(assessmentRepository)
	if err != nil {
		t.Fatalf("initialize assessment result service: %v", err)
	}
	listedFindings, err := assessmentService.ListFindings(ctx, createdProject.ID, readyEngagement.ID, assessment.Filter{Limit: 20})
	if err != nil {
		t.Fatalf("list independently judged Findings: %v", err)
	}
	if len(listedFindings) != 1 || listedFindings[0].Status != "UNDER_REVIEW" ||
		listedFindings[0].JudgeModelID == nil || *listedFindings[0].JudgeModelID != judgeModelID ||
		listedFindings[0].JudgePromptVersion != findingJudgePromptVersion || len(listedFindings[0].Evidence) != 1 {
		t.Fatalf("assessment service did not expose complete Finding provenance and Evidence: %+v", listedFindings)
	}
	coverageResult, err := assessmentService.ListCoverage(ctx, createdProject.ID, readyEngagement.ID, assessment.Filter{Limit: 500})
	if err != nil {
		t.Fatalf("list project Coverage matrix: %v", err)
	}
	if coverageResult.Summary.Total == 0 || coverageResult.Summary.ByStatus["CANDIDATE_FOUND"] == 0 {
		t.Fatalf("assessment service did not expose Task Coverage updates: %+v", coverageResult.Summary)
	}
	assetRepository, err := asset.NewPostgresRepository(pool)
	if err != nil { t.Fatalf("initialize asset repository: %v", err) }
	assetService, err := asset.NewService(assetRepository)
	if err != nil { t.Fatalf("initialize asset service: %v", err) }
	createdAsset, err := assetService.Create(ctx, asset.CreateInput{
		ProjectID: createdProject.ID, EngagementID: readyEngagement.ID,
		AssetType: "DOMAIN", Domain: "API", Name: "Synthetic API asset",
		Identifier: "API.Example.Test.", Criticality: "HIGH", RiskPriority: 88,
		Metadata: map[string]any{"fixture": "postgres18-synthetic"},
	})
	if err != nil { t.Fatalf("create synthetic project Asset: %v", err) }
	if createdAsset.AuthorizationStatus != "UNKNOWN" || createdAsset.SourceType != "USER_INPUT" ||
		createdAsset.NormalizedIdentifier != "api.example.test" {
		t.Fatalf("created Asset must be normalized but remain unauthorized: %+v", createdAsset)
	}
	if _, err := assetService.Create(ctx, asset.CreateInput{
		ProjectID: createdProject.ID, AssetType: "DOMAIN", Domain: "API",
		Name: "Duplicate synthetic API asset", Identifier: "api.example.test",
	}); !errors.Is(err, asset.ErrDuplicate) {
		t.Fatalf("duplicate Asset error = %v, want ErrDuplicate", err)
	}
	secondAsset, err := assetService.Create(ctx, asset.CreateInput{
		ProjectID: createdProject.ID, AssetType: "DOMAIN", Domain: "WEB",
		Name: "Synthetic Web asset", Identifier: "web.example.test",
	})
	if err != nil { t.Fatalf("create second synthetic Asset: %v", err) }
	createdRelation, err := assetService.CreateRelation(ctx, asset.CreateRelationInput{
		ProjectID: createdProject.ID, SourceID: createdAsset.ID, TargetID: secondAsset.ID,
		Relation: "CALLS", Confidence: "HIGH", SourceRef: "Evidence: synthetic-api-observation",
	})
	if err != nil { t.Fatalf("create synthetic asset relation: %v", err) }
	if createdRelation.Relation != "CALLS" || createdRelation.Confidence != "HIGH" {
		t.Fatalf("synthetic Asset relation metadata changed: %+v", createdRelation)
	}
	assetList, err := assetService.List(ctx, createdProject.ID, asset.Filter{Limit: 20})
	if err != nil { t.Fatalf("list synthetic project Assets: %v", err) }
	if len(assetList) != 2 { t.Fatalf("project Asset inventory count = %d, want 2", len(assetList)) }
	for _, listed := range assetList {
		if listed.AuthorizationStatus != "UNKNOWN" {
			t.Fatalf("asset inventory must not auto-authorize discovered assets: %+v", listed)
		}
	}
	foreignAssetList, err := assetService.List(ctx, "ffffffff-ffff-4fff-8fff-ffffffffffff", asset.Filter{Limit: 20})
	if err != nil { t.Fatalf("query foreign project Asset inventory: %v", err) }
	if len(foreignAssetList) != 0 { t.Fatalf("asset inventory crossed project boundary: %+v", foreignAssetList) }
	var findingEvidenceCount int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM finding_evidence
		WHERE project_id = $1 AND finding_id = $2
	`, createdProject.ID, findingID).Scan(&findingEvidenceCount); err != nil {
		t.Fatal(err)
	}
	if findingEvidenceCount != 1 {
		t.Fatalf("candidate Finding Evidence relationships = %d, want 1", findingEvidenceCount)
	}
	var toolRunCount int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM tool_runs
		WHERE project_id = $1 AND task_id = $2 AND agent_run_id = $3
		  AND capability_key = 'api.schema_review' AND status = 'COMPLETED'
	`, createdProject.ID, tasks[0].ID, secondAgentLease.AgentRunID).Scan(&toolRunCount); err != nil {
		t.Fatal(err)
	}
	if toolRunCount != 1 {
		t.Fatalf("completed API schema Tool Runs = %d, want 1", toolRunCount)
	}
	var toolActivityEventCount int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM activity_events
		WHERE project_id=$1 AND task_id=$2 AND agent_run_id=$3
		  AND tool_run_id IS NOT NULL AND event_type='TOOL_RUN_COMPLETED'
	`, createdProject.ID, tasks[0].ID, secondAgentLease.AgentRunID).Scan(&toolActivityEventCount); err != nil {
		t.Fatalf("load Tool Run activity event: %v", err)
	}
	if toolActivityEventCount != 1 {
		t.Fatalf("completed Tool Run activity events = %d, want 1", toolActivityEventCount)
	}
	executionSnapshot, err = repository.GetRunExecutionSnapshot(ctx, createdProject.ID, run.ID)
	if err != nil {
		t.Fatalf("load complete Runtime execution graph: %v", err)
	}
	if len(executionSnapshot.ToolRuns) != 1 || executionSnapshot.ToolRuns[0].Status != "COMPLETED" ||
		executionSnapshot.ToolRuns[0].CapabilityKey != "api.schema_review" ||
		executionSnapshot.ToolRuns[0].ToolName == "" || executionSnapshot.ToolRuns[0].OutputHash == "" {
		t.Fatalf("Runtime execution snapshot lost Tool Run execution provenance: %+v", executionSnapshot.ToolRuns)
	}
	if len(executionSnapshot.Evidence) == 0 {
		t.Fatal("Runtime execution snapshot did not include Task-linked Evidence")
	}
	var evidenceActivityEventCount int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM activity_events
		WHERE project_id=$1 AND task_id=$2 AND event_type='EVIDENCE_CREATED'
	`, createdProject.ID, tasks[0].ID).Scan(&evidenceActivityEventCount); err != nil {
		t.Fatalf("load Evidence activity events: %v", err)
	}
	if evidenceActivityEventCount == 0 {
		t.Fatal("Task Evidence persistence did not emit EVIDENCE_CREATED activity events")
	}
	var linkedActivityEventCount int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM activity_events
		WHERE project_id=$1 AND task_id=$2 AND agent_run_id=$3
		  AND event_type='AGENT_TASK_COMPLETED'
	`, createdProject.ID, tasks[0].ID, secondAgentLease.AgentRunID).Scan(&linkedActivityEventCount); err != nil {
		t.Fatalf("load Agent-linked activity event: %v", err)
	}
	if linkedActivityEventCount != 1 {
		t.Fatalf("Agent Task completion activity events linked to Agent Run = %d, want 1", linkedActivityEventCount)
	}
	for _, eventType := range []string{"FINDING_CANDIDATE_CREATED", "COVERAGE_UPDATED"} {
		var count int
		if err := pool.QueryRow(ctx, `
			SELECT COUNT(*) FROM activity_events
			WHERE project_id=$1 AND task_id=$2 AND agent_run_id=$3 AND event_type=$4
		`, createdProject.ID, tasks[0].ID, secondAgentLease.AgentRunID, eventType).Scan(&count); err != nil {
			t.Fatalf("load %s activity events: %v", eventType, err)
		}
		if count == 0 {
			t.Fatalf("Agent Task persistence did not emit %s activity events", eventType)
		}
	}
	if len(executionSnapshot.Findings) == 0 || len(executionSnapshot.Findings[0].EvidenceIDs) == 0 {
		t.Fatalf("Runtime execution snapshot did not link Finding to Evidence: %+v", executionSnapshot.Findings)
	}
	if len(executionSnapshot.Coverage) == 0 {
		t.Fatal("Runtime execution snapshot did not include Task-linked Coverage")
	}
	var agentInvocationCount int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM llm_invocations
		WHERE project_id = $1 AND run_id = $2 AND task_id = $3
		  AND agent_execution_id = $4 AND invocation_status = 'COMPLETED'
	`, createdProject.ID, run.ID, tasks[0].ID, secondAgentLease.AgentRunID).Scan(&agentInvocationCount); err != nil {
		t.Fatal(err)
	}
	if agentInvocationCount != 4 {
		t.Fatalf("Agent LLM invocations = %d, want 4 (two bounded Agent decision rounds, Evidence analysis and independent Finding Judge; Planner is not scoped to an Agent Run)", agentInvocationCount)
	}
	var coverageEventCount int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM coverage_events WHERE project_id = $1 AND related_task_id = $2", createdProject.ID, tasks[0].ID).Scan(&coverageEventCount); err != nil {
		t.Fatal(err)
	}
	if coverageEventCount != 2 {
		t.Fatalf("Task coverage history events = %d, want 2", coverageEventCount)
	}
	var executionStepCount int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM agent_execution_steps
		WHERE agent_run_id = $1
		  AND step_type IN ('CONTEXT_BUILT', 'MODEL_COMPLETED', 'TOOL_COMPLETED', 'OUTPUT_PERSISTED')
	`, secondAgentLease.AgentRunID).Scan(&executionStepCount); err != nil {
		t.Fatal(err)
	}
	if executionStepCount != 7 {
		t.Fatalf("Agent execution step count = %d, want 7 (context build, two decision rounds, Evidence analysis, independent Finding Judge, one tool completion and persisted output)", executionStepCount)
	}
	var agentCountUsed, concurrencyReserved int64
	if err := pool.QueryRow(ctx, `
		SELECT
			(SELECT used_amount FROM runtime_budget_counters WHERE runtime_run_id = $1 AND resource_type = 'AGENT_COUNT'),
			(SELECT reserved_amount FROM runtime_budget_counters WHERE runtime_run_id = $1 AND resource_type = 'CONCURRENCY')
	`, run.ID).Scan(&agentCountUsed, &concurrencyReserved); err != nil {
		t.Fatal(err)
	}
	if agentCountUsed != 5 || concurrencyReserved != 0 {
		t.Fatalf("Agent count/concurrency budget = %d/%d, want 5/0 after parent, child and two peer descendants were claimed then cancelled", agentCountUsed, concurrencyReserved)
	}
	runAfterAgents, err := repository.GetRun(ctx, admin.User.ID, createdProject.ID, run.ID)
	if err != nil || runAfterAgents.Status != RunQueued {
		t.Fatalf("Runtime Run after the last Agent Task = %+v, error=%v; want QUEUED for Coverage-driven re-planning", runAfterAgents, err)
	}
	var replanBudgetUsed int64
	if err := pool.QueryRow(ctx, `
		SELECT used_amount FROM runtime_budget_counters
		WHERE runtime_run_id = $1 AND project_id = $2 AND resource_type = 'REPLAN_COUNT'
	`, run.ID, createdProject.ID).Scan(&replanBudgetUsed); err != nil {
		t.Fatalf("read atomic REPLAN_COUNT usage: %v", err)
	}
	if replanBudgetUsed != 1 {
		t.Fatalf("REPLAN_COUNT used = %d, want exactly 1", replanBudgetUsed)
	}
	var committedReplanReservations int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM runtime_budget_reservations
		WHERE runtime_run_id = $1 AND project_id = $2
		  AND resource_type = 'REPLAN_COUNT' AND status = 'COMMITTED'
		  AND reserved_amount = 1 AND actual_amount = 1
	`, run.ID, createdProject.ID).Scan(&committedReplanReservations); err != nil {
		t.Fatalf("verify committed re-plan budget ledger: %v", err)
	}
	if committedReplanReservations != 1 {
		t.Fatalf("committed re-plan budget reservations = %d, want 1", committedReplanReservations)
	}

	replanLease, err := repository.ClaimNextRun(ctx, "replan-worker", 30)
	if err != nil || replanLease == nil || replanLease.Run.ID != run.ID {
		t.Fatalf("claim Coverage-driven re-plan Run: lease=%+v error=%v", replanLease, err)
	}
	replanning, err := repository.GetPlanningContext(ctx, *replanLease)
	if err != nil {
		t.Fatalf("load Coverage-driven re-planning context: %v", err)
	}
	if !replanning.IsReplan || replanning.ReplanCount != 1 || replanning.TurnID == "" {
		t.Fatalf("re-planning context lost re-plan turn/history/budget: IsReplan=%v ReplanCount=%d TurnID=%q",
			replanning.IsReplan, replanning.ReplanCount, replanning.TurnID)
	}
	var foundUntested, foundBlocked bool
	for _, item := range replanning.CoverageItems {
		if item.ID == untestedCoverageID && item.Status == "NOT_TESTED" {
			foundUntested = true
		}
		if item.ID == blockedCoverageID && item.Status == "BLOCKED" {
			foundBlocked = true
		}
	}
	if !foundUntested || !foundBlocked {
		t.Fatalf("Planner context must retain actionable and blocked Coverage separately: untested=%v blocked=%v items=%+v",
			foundUntested, foundBlocked, replanning.CoverageItems)
	}
	if _, _, err := planner.Plan(ctx, *replanLease); err != nil {
		t.Fatalf("run LLM Planner for the queued Coverage re-plan: %v", err)
	}
	var replanTurnStatus string
	if err := pool.QueryRow(ctx, `
		SELECT status FROM runtime_turns WHERE id = $1 AND runtime_run_id = $2
		  AND turn_type = 'REPLAN'
	`, replanning.TurnID, run.ID).Scan(&replanTurnStatus); err != nil {
		t.Fatalf("load persisted re-plan turn after Planner execution: %v", err)
	}
	if replanTurnStatus != "COMPLETED" {
		t.Fatalf("re-plan turn status = %s, want COMPLETED", replanTurnStatus)
	}
	var revisionCount int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM plan_revisions WHERE runtime_run_id = $1", run.ID).Scan(&revisionCount); err != nil {
		t.Fatalf("count initial and re-planned Plan Revisions: %v", err)
	}
	if revisionCount != 2 {
		t.Fatalf("Plan Revision count = %d, want 2 after one automatic re-plan", revisionCount)
	}
	runAfterReplan, err := repository.GetRun(ctx, admin.User.ID, createdProject.ID, run.ID)
	if err != nil || runAfterReplan.Status != RunRunning {
		t.Fatalf("Runtime Run after Planner persisted re-plan = %+v, error=%v; want RUNNING", runAfterReplan, err)
	}

	// A same-Run re-plan must retain terminal Coverage, while a new Run on the
	// same Engagement must open that stable assessment dimension for a fresh evaluation.
	coverageKey := coverageTestCaseKey(tasks[0].Domain, tasks[0].TargetRefs, tasks[0].CompletionCriteria[0])
	var sameRunCoverageStatus string
	if err := pool.QueryRow(ctx, "SELECT status FROM coverage_items WHERE project_id=$1 AND engagement_id=$2 AND test_case_key=$3", createdProject.ID, readyEngagement.ID, coverageKey).Scan(&sameRunCoverageStatus); err != nil {
		t.Fatalf("load Coverage after same-Run re-plan: %v", err)
	}
	if !coverageStateIsTerminal(sameRunCoverageStatus) {
		t.Fatalf("same-Run re-plan reopened terminal Coverage: status=%s", sameRunCoverageStatus)
	}
	secondRun, err := repository.StartUserRun(ctx, admin.User.ID, StartRunInput{
		ProjectID: createdProject.ID, EngagementID: readyEngagement.ID,
		Objective: "Repeat the same authorized API schema review in a new assessment Run.",
		IdempotencyKey: "runtime-integration-human-start-coverage-002",
	})
	if err != nil { t.Fatalf("start second Coverage assessment Run: %v", err) }
	secondRunLease, err := repository.ClaimNextRun(ctx, "worker-coverage-run-2", 30)
	if err != nil || secondRunLease == nil || secondRunLease.Run.ID != secondRun.ID {
		t.Fatalf("claim second Coverage assessment Run: lease=%+v error=%v", secondRunLease, err)
	}
	_, secondRunTasks, err := planner.Plan(ctx, *secondRunLease)
	if err != nil || len(secondRunTasks) != 1 {
		t.Fatalf("plan second Coverage assessment Run: tasks=%+v error=%v", secondRunTasks, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE tasks SET next_attempt_at=NOW()+INTERVAL '1 hour' WHERE project_id=$1 AND id<>$2 AND status IN ('READY','CREATED','RUNNING')`, createdProject.ID, secondRunTasks[0].ID); err != nil {
		t.Fatalf("isolate retry-policy task from other queued tasks: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE task_budgets SET max_retries=2 WHERE task_id=$1 AND project_id=$2", secondRunTasks[0].ID, createdProject.ID); err != nil {
		t.Fatalf("configure bounded transient model retry budget: %v", err)
	}
	retryLease1, err := repository.ClaimNextTask(ctx, "agent-retry-worker-1", 30)
	if err != nil || retryLease1 == nil || retryLease1.TaskID != secondRunTasks[0].ID {
		t.Fatalf("claim first retry-policy Agent attempt: lease=%+v expected_task=%s error=%v", retryLease1, secondRunTasks[0].ID, err)
	}
	if _, err := pool.Exec(ctx, "UPDATE task_budgets SET max_concurrency=2 WHERE task_id=$1 AND project_id=$2", retryLease1.TaskID, createdProject.ID); err != nil {
		t.Fatalf("allow one bounded retry-test specialist: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE agent_runs SET status='RUNNING' WHERE id=$1 AND project_id=$2", retryLease1.AgentRunID, createdProject.ID); err != nil {
		t.Fatalf("mark retry-test parent Agent Run as executing: %v", err)
	}
	retryChildProfileID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	retryChildRole := "Integration Retry Specialist"
	if _, err := pool.Exec(ctx, `
		INSERT INTO agent_profiles (
			id,name,domain,description,version,input_schema,output_schema,allowed_skills,
			requested_capabilities,budget_defaults,enabled,project_id,created_by_run_id,
			base_profile_id,creation_key,is_dynamic,dynamic_instructions
		)
		SELECT $1,$2,domain,description,version,input_schema,output_schema,allowed_skills,
		       requested_capabilities,budget_defaults,TRUE,$3,$4,COALESCE(base_profile_id,id),
		       $5,TRUE,'Integration-only retry specialist profile.'
		FROM agent_profiles WHERE id=$6
	`, retryChildProfileID, retryChildRole, createdProject.ID, secondRun.ID,
		fmt.Sprintf("%064x", 44), childProfileID); err != nil {
		t.Fatalf("create retry-test specialist Agent Definition: %v", err)
	}
	retryDelegation, err := repository.ProposeAgentDelegation(ctx, AgentDelegationProposal{
		ProjectID: createdProject.ID, RuntimeRunID: secondRun.ID,
		ParentAgentRunID: retryLease1.AgentRunID, ParentTaskID: retryLease1.TaskID,
		ChildRole: retryChildRole, Objective: "Preserve a retry-test specialist handoff until the parent Runtime Run is aborted.",
		RequiredCapabilities: []string{agentContext.AgentAllowedCapabilities[0]},
		TargetRefs: append([]string(nil), agentContext.Task.TargetRefs...),
		ContextReferences: []map[string]any{},
		ExpectedOutput: map[string]any{"schema":"agent_result_v1"},
		ProposedBudget: map[string]int64{
			"max_duration_seconds": 60, "max_iterations": 1, "max_tool_calls": 1,
			"max_model_calls": 1, "max_retries": 0, "max_concurrency": 1, "max_output_bytes": 1024,
			"max_cpu_millis": 10000, "max_memory_bytes": 16777216, "max_disk_bytes": 8388608,
		},
		CompletionCriteria: []string{"Return an evidence-linked specialist result."},
	})
	if err != nil { t.Fatalf("propose retry-test child delegation: %v", err) }
	retryDelegation, err = repository.AcceptAgentDelegation(ctx, createdProject.ID, secondRun.ID, retryDelegation.ID)
	if err != nil { t.Fatalf("accept retry-test child delegation: %v", err) }
	if _, err := pool.Exec(ctx, "UPDATE tasks SET next_attempt_at=NOW()+INTERVAL '1 hour' WHERE id=$1", retryDelegation.ChildTaskID); err != nil {
		t.Fatalf("keep retry-test child unclaimed until parent Runtime failure: %v", err)
	}
	retryPartialEvidence, err := evidenceService.Save(ctx, evidence.SaveInput{
		ProjectID: createdProject.ID, EngagementID: readyEngagement.ID, TaskID: retryDelegation.ChildTaskID,
		SourceType: "TOOL_OUTPUT", SourceRef: "integration://retry-partial-specialist",
		Title: "Retry partial evidence", Summary: "Evidence collected before parent Runtime abort.",
		ContentType: "application/json", Content: []byte(`{"partial":true,"source":"retry-child-agent"}`),
	})
	if err != nil {
		t.Fatalf("persist retry-test child partial Evidence: %v", err)
	}
	retryPartialEvidenceID := retryPartialEvidence.ID
	if err := repository.FailTask(ctx, *retryLease1, "AGENT_MODEL_UNAVAILABLE", "temporary model provider connection failure"); err != nil {
		t.Fatalf("schedule retry after transient model selection failure: %v", err)
	}
	var retryTaskStatus string
	var retryAttemptCount int
	var retryAt time.Time
	if err := pool.QueryRow(ctx, "SELECT status,attempt_count,next_attempt_at FROM tasks WHERE id=$1", secondRunTasks[0].ID).Scan(&retryTaskStatus,&retryAttemptCount,&retryAt); err != nil { t.Fatal(err) }
	if retryTaskStatus != "READY" || retryAttemptCount != 1 || !retryAt.After(time.Now()) {
		t.Fatalf("first transient failure did not schedule a delayed retry: status=%s attempts=%d next=%s",retryTaskStatus,retryAttemptCount,retryAt)
	}
	if runState, err := repository.GetRun(ctx, admin.User.ID, createdProject.ID, secondRun.ID); err != nil || runState.Status != RunRunning {
		t.Fatalf("transient model failure prematurely terminated Runtime Run: run=%+v error=%v",runState,err)
	}
	// Resume the parent first so the delegated child remains attached to an
	// active parent Agent while its own inbox-race retry is exercised.
	if _, err := pool.Exec(ctx, "UPDATE tasks SET next_attempt_at=NOW() WHERE id=$1", secondRunTasks[0].ID); err != nil { t.Fatal(err) }
	retryLease2, err := repository.ClaimNextTask(ctx, "agent-retry-worker-2", 30)
	if err != nil || retryLease2 == nil || retryLease2.ResumeFromAgentRunID != retryLease1.AgentRunID {
		t.Fatalf("claim resumed second Agent attempt: lease=%+v error=%v",retryLease2,err)
	}
	if _, err := repository.GetAgentTaskContext(ctx, *retryLease2); err != nil {
		t.Fatalf("activate resumed parent Agent before child retry: %v", err)
	}
	// The delegation must point at the newly resumed child Agent Run, not its failed predecessor.
	if _, err := pool.Exec(ctx, "UPDATE task_budgets SET max_retries=1 WHERE task_id=$1 AND project_id=$2", retryDelegation.ChildTaskID, createdProject.ID); err != nil {
		t.Fatalf("allow one inbox-race retry for delegated child: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE tasks SET next_attempt_at=NOW() WHERE id=$1", retryDelegation.ChildTaskID); err != nil { t.Fatal(err) }
	retryChildLease1, err := repository.ClaimNextTask(ctx, "agent-retry-child-worker-1", 30)
	if err != nil || retryChildLease1 == nil || retryChildLease1.TaskID != retryDelegation.ChildTaskID {
		t.Fatalf("claim first delegated child attempt: lease=%+v error=%v", retryChildLease1, err)
	}
	if err := repository.FailTask(ctx, *retryChildLease1, "AGENT_INBOX_PENDING", "transient child inbox claim race"); err != nil {
		t.Fatalf("schedule bounded delegated child inbox retry: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE tasks SET next_attempt_at=NOW() WHERE id=$1", retryDelegation.ChildTaskID); err != nil { t.Fatal(err) }
	retryChildLease2, err := repository.ClaimNextTask(ctx, "agent-retry-child-worker-2", 30)
	if err != nil || retryChildLease2 == nil || retryChildLease2.TaskID != retryDelegation.ChildTaskID ||
		retryChildLease2.ResumeFromAgentRunID != retryChildLease1.AgentRunID {
		t.Fatalf("claim resumed delegated child Agent attempt: lease=%+v error=%v", retryChildLease2, err)
	}
	var currentChildAgentRunID string
	if err := pool.QueryRow(ctx, "SELECT child_agent_run_id::text FROM agent_delegations WHERE id=$1", retryDelegation.ID).Scan(&currentChildAgentRunID); err != nil {
		t.Fatalf("read resumed child Agent identity from delegation: %v", err)
	}
	if currentChildAgentRunID != retryChildLease2.AgentRunID {
		t.Fatalf("delegation child Agent identity = %s, want latest resumed Agent Run %s", currentChildAgentRunID, retryChildLease2.AgentRunID)
	}
	if _, err := pool.Exec(ctx, "UPDATE agent_delegations SET child_agent_run_id=$1 WHERE id=$2", retryLease2.AgentRunID, retryDelegation.ID); err == nil {
		t.Fatal("delegation accepted an unrelated Agent Run as its child execution pointer")
	}
	if err := repository.FailTask(ctx, *retryLease2, "AGENT_PLAN_MODEL_FAILED", "temporary Planner model transport failure"); err != nil {
		t.Fatalf("schedule second transient model retry: %v",err)
	}
	if _, err := pool.Exec(ctx, "UPDATE tasks SET next_attempt_at=NOW() WHERE id=$1", secondRunTasks[0].ID); err != nil { t.Fatal(err) }
	retryLease3, err := repository.ClaimNextTask(ctx, "agent-retry-worker-3", 30)
	if err != nil || retryLease3 == nil || retryLease3.ResumeFromAgentRunID != retryLease2.AgentRunID {
		t.Fatalf("claim final budgeted Agent attempt: lease=%+v error=%v",retryLease3,err)
	}
	if err := repository.FailTask(ctx, *retryLease3, "AGENT_ANALYSIS_MODEL_FAILED", "temporary analysis model transport failure after retry budget exhausted"); err != nil {
		t.Fatalf("persist terminal failure after exhausting retry budget: %v",err)
	}
	if err := pool.QueryRow(ctx, "SELECT status,attempt_count FROM tasks WHERE id=$1", secondRunTasks[0].ID).Scan(&retryTaskStatus,&retryAttemptCount); err != nil { t.Fatal(err) }
	if retryTaskStatus != "FAILED" || retryAttemptCount != 3 {
		t.Fatalf("exhausted retry policy task state=%s attempts=%d, want FAILED after three attempts",retryTaskStatus,retryAttemptCount)
	}
	if runState, err := repository.GetRun(ctx, admin.User.ID, createdProject.ID, secondRun.ID); err != nil || runState.Status != RunFailed {
		t.Fatalf("exhausted retry policy did not terminate Runtime Run: run=%+v error=%v",runState,err)
	}
	var retryDelegationStatus string
	if err := pool.QueryRow(ctx, "SELECT status FROM agent_delegations WHERE id=$1", retryDelegation.ID).Scan(&retryDelegationStatus); err != nil {
		t.Fatalf("read delegated child after parent Runtime abort: %v", err)
	}
	if retryDelegationStatus != "CANCELLED" {
		t.Fatalf("delegation status after parent Runtime abort = %s, want CANCELLED", retryDelegationStatus)
	}
	var retryPartialEvidencePreserved bool
	if err := pool.QueryRow(ctx, `
		SELECT COALESCE(result_summary->'evidence_ids','[]'::jsonb) @> jsonb_build_array($2::text)
		FROM agent_delegations WHERE id=$1
	`, retryDelegation.ID, retryPartialEvidenceID).Scan(&retryPartialEvidencePreserved); err != nil {
		t.Fatalf("read partial Evidence from aborted Runtime delegation: %v", err)
	}
	if !retryPartialEvidencePreserved {
		t.Fatal("parent Runtime abort lost partial Evidence from its cancelled specialist")
	}
	var retryEvents int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM activity_events WHERE project_id=$1 AND event_type='AGENT_TASK_RETRY_SCHEDULED'", createdProject.ID).Scan(&retryEvents); err != nil { t.Fatal(err) }
	if retryEvents != 3 { t.Fatalf("scheduled retry event count=%d, want 3",retryEvents) }

	var reopenedStatus, latestCoverageTaskID string
	if err := pool.QueryRow(ctx, "SELECT status, latest_task_id::text FROM coverage_items WHERE project_id=$1 AND engagement_id=$2 AND test_case_key=$3", createdProject.ID, readyEngagement.ID, coverageKey).Scan(&reopenedStatus, &latestCoverageTaskID); err != nil {
		t.Fatalf("load Coverage after a new Run plan: %v", err)
	}
	if reopenedStatus != "PLANNED" || latestCoverageTaskID != secondRunTasks[0].ID {
		t.Fatalf("new Run did not reopen and own stable Coverage: status=%s latest_task=%s want_task=%s", reopenedStatus, latestCoverageTaskID, secondRunTasks[0].ID)
	}
	staleTx, err := pool.Begin(ctx)
	if err != nil { t.Fatalf("begin stale Coverage result transaction: %v", err) }
	_, _, staleErr := persistTaskAgentResults(ctx, staleTx, *secondAgentLease, TaskExecutionOutput{
		EvidenceIDs: []string{seedEvidence.ID},
		Coverage: []CoverageUpdate{{TestCaseKey: coverageKey, Status: "CANDIDATE_FOUND", Reason: "late result from a superseded Task", EvidenceID: seedEvidence.ID}},
	})
	if staleErr != nil {
		_ = staleTx.Rollback(ctx)
		t.Fatalf("persist superseded Task result without overwriting the newer Task Coverage: %v", staleErr)
	}
	if err := staleTx.Commit(ctx); err != nil { t.Fatalf("commit stale Task result transaction: %v", err) }
	if err := pool.QueryRow(ctx, "SELECT status, latest_task_id::text FROM coverage_items WHERE project_id=$1 AND engagement_id=$2 AND test_case_key=$3", createdProject.ID, readyEngagement.ID, coverageKey).Scan(&reopenedStatus, &latestCoverageTaskID); err != nil {
		t.Fatalf("reload Coverage after stale Task result: %v", err)
	}
	if reopenedStatus != "PLANNED" || latestCoverageTaskID != secondRunTasks[0].ID {
		t.Fatalf("superseded Task overwrote new Run Coverage: status=%s latest_task=%s", reopenedStatus, latestCoverageTaskID)
	}
	outboxWorker, err := activity.NewOutboxWorker(pool, "integration-activity-outbox", time.Second, nil)
	if err != nil {
		t.Fatalf("initialize Activity Outbox Worker: %v", err)
	}
	listener, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire PostgreSQL activity notification listener: %v", err)
	}
	defer listener.Release()
	if _, err := listener.Exec(ctx, "LISTEN "+activity.NotificationChannel); err != nil {
		t.Fatalf("subscribe to PostgreSQL activity notifications: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		UPDATE event_outbox
		SET status='PUBLISHING', locked_at=NOW()-INTERVAL '2 minutes', locked_by='crashed-worker'
		WHERE id = (
			SELECT id FROM event_outbox
			WHERE project_id=$1 AND status='PENDING'
			ORDER BY created_at, id LIMIT 1
		)
	`, createdProject.ID); err != nil {
		t.Fatalf("prepare stale Activity Outbox lease recovery: %v", err)
	}
	publishedEvents, err := outboxWorker.RunOnce(ctx)
	if err != nil {
		t.Fatalf("publish committed Activity Outbox events: %v", err)
	}
	if publishedEvents == 0 {
		t.Fatal("Activity Outbox Worker did not publish any committed activity events")
	}
	notification, err := listener.Conn().WaitForNotification(ctx)
	if err != nil {
		t.Fatalf("receive PostgreSQL activity notification: %v", err)
	}
	var notificationPayload struct {
		EventID string `json:"event_id"`
		ProjectID string `json:"project_id"`
		Sequence int64 `json:"sequence"`
		EventType string `json:"event_type"`
	}
	if notification.Channel != activity.NotificationChannel ||
		json.Unmarshal([]byte(notification.Payload), &notificationPayload) != nil ||
		notificationPayload.ProjectID != createdProject.ID ||
		notificationPayload.EventID == "" || notificationPayload.Sequence <= 0 || notificationPayload.EventType == "" {
		t.Fatalf("Activity Outbox emitted invalid PostgreSQL notification: channel=%q payload=%q",
			notification.Channel, notification.Payload)
	}
	var publishedOutboxCount int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM event_outbox
		WHERE project_id=$1 AND status='PUBLISHED'
	`, createdProject.ID).Scan(&publishedOutboxCount); err != nil {
		t.Fatalf("count published Activity Outbox rows: %v", err)
	}
	if publishedOutboxCount == 0 {
		t.Fatal("Activity Outbox rows were not durably marked PUBLISHED")
	}

	cancelCandidate, err := repository.StartUserRun(ctx, admin.User.ID, StartRunInput{
		ProjectID: createdProject.ID, EngagementID: readyEngagement.ID,
		Objective: "Integration test: cancel a queued Runtime Run and preserve audit history.",
		IdempotencyKey: "runtime-integration-cancel-queued-001",
	})
	if err != nil {
		t.Fatalf("start queued Runtime Run for cancellation test: %v", err)
	}
	cancelledRun, err := repository.CancelRun(ctx, admin.User.ID, createdProject.ID, cancelCandidate.ID,
		"Integration test verifies operator cancellation.")
	if err != nil {
		t.Fatalf("cancel queued Runtime Run: %v", err)
	}
	if cancelledRun.Status != RunCancelled || cancelledRun.LastErrorCode != "USER_CANCELLED" {
		t.Fatalf("cancelled Runtime Run=%+v, want CANCELLED with USER_CANCELLED reason", cancelledRun)
	}
	var cancellationAuditCount int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM system_audit_events
		WHERE subject_type='RUNTIME_RUN' AND subject_id=$1
		  AND action='RUNTIME_RUN_CANCELLED' AND actor_id=$2
	`, cancelCandidate.ID, admin.User.ID).Scan(&cancellationAuditCount); err != nil {
		t.Fatalf("read Runtime Run cancellation audit event: %v", err)
	}
	if cancellationAuditCount != 1 {
		t.Fatalf("Runtime Run cancellation audit events=%d, want exactly one", cancellationAuditCount)
	}
	replayedCancellation, err := repository.CancelRun(ctx, admin.User.ID, createdProject.ID, cancelCandidate.ID, "duplicate cancel")
	if err != nil || replayedCancellation.Status != RunCancelled ||
		replayedCancellation.LastErrorCode != "USER_CANCELLED" {
		t.Fatalf("repeat cancellation result=%+v error=%v, want the original CANCELLED outcome", replayedCancellation, err)
	}
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM system_audit_events
		WHERE subject_type='RUNTIME_RUN' AND subject_id=$1
		  AND action='RUNTIME_RUN_CANCELLED' AND actor_id=$2
	`, cancelCandidate.ID, admin.User.ID).Scan(&cancellationAuditCount); err != nil {
		t.Fatalf("recount Runtime Run cancellation audit events after replay: %v", err)
	}
	if cancellationAuditCount != 1 {
		t.Fatalf("replayed cancellation created %d audit events, want exactly one", cancellationAuditCount)
	}

	activeCancelCandidate, err := repository.StartUserRun(ctx, admin.User.ID, StartRunInput{
		ProjectID: createdProject.ID, EngagementID: readyEngagement.ID,
		Objective: "Integration test: cancel a Run with a live Task and Agent lease.",
		IdempotencyKey: "runtime-integration-cancel-active-001",
	})
	if err != nil {
		t.Fatalf("start active Runtime Run cancellation test: %v", err)
	}
	activeCancelRunLease, err := repository.ClaimNextRun(ctx, "cancel-run-planner", 30)
	if err != nil || activeCancelRunLease == nil || activeCancelRunLease.Run.ID != activeCancelCandidate.ID {
		t.Fatalf("claim Run for active cancellation test: lease=%+v error=%v", activeCancelRunLease, err)
	}
	if _, _, err := planner.Plan(ctx, *activeCancelRunLease); err != nil {
		t.Fatalf("persist plan for active cancellation test: %v", err)
	}
	activeCancelTaskLease, err := repository.ClaimNextTask(ctx, "cancel-run-agent", 30)
	if err != nil || activeCancelTaskLease == nil {
		t.Fatalf("claim live Task for Run cancellation test: lease=%+v error=%v", activeCancelTaskLease, err)
	}
	// Link a live Console Dispatch to this Agent Run so Run cancellation must
	// close the user-visible Dispatch lifecycle as well as the execution lease.
	dispatchConversationID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	dispatchMessageID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	dispatchTurnID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	dispatchID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	if _, err := pool.Exec(ctx, `
		INSERT INTO control_conversations (id, owner_user_id, workspace_id, project_id, engagement_id, title)
		VALUES ($1, $2, $3, $4, $5, 'Dispatch cancellation integration')
	`, dispatchConversationID, admin.User.ID, admin.WorkspaceID, createdProject.ID, readyEngagement.ID); err != nil {
		t.Fatalf("create Dispatch cancellation conversation: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO control_messages (id, conversation_id, role, sender_user_id, content)
		VALUES ($1, $2, 'USER_MESSAGE', $3, 'Cancel the active Agent Dispatch')
	`, dispatchMessageID, dispatchConversationID, admin.User.ID); err != nil {
		t.Fatalf("create Dispatch cancellation source message: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO control_turns (
			id, conversation_id, source_message_id, initiating_user_id,
			source_type, project_id, engagement_id, status
		) VALUES ($1, $2, $3, $4, 'HUMAN_MESSAGE', $5, $6, 'RUNNING')
	`, dispatchTurnID, dispatchConversationID, dispatchMessageID, admin.User.ID, createdProject.ID, readyEngagement.ID); err != nil {
		t.Fatalf("create Dispatch cancellation Control Turn: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO control_agent_dispatches (
			id, conversation_id, command_turn_id, project_id,
			agent_execution_id, agent_type, agent_name, assigned_objective, status, started_at
		) VALUES ($1, $2, $3, $4, $5, 'GENERAL', 'integration-agent', 'cancel lifecycle fixture', 'RUNNING', NOW())
	`, dispatchID, dispatchConversationID, dispatchTurnID, createdProject.ID, activeCancelTaskLease.AgentRunID); err != nil {
		t.Fatalf("create active Control Agent Dispatch fixture: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		UPDATE runtime_runs SET source_type='MANUAL_CONSOLE',source_command_id=NULL,source_control_turn_id=$2
		WHERE id=$1 AND project_id=$3
	`, activeCancelCandidate.ID, dispatchTurnID, createdProject.ID); err != nil {
		t.Fatalf("link active Runtime Run to Manual Console Turn: %v", err)
	}
	cancelledActiveRun, err := repository.CancelRun(ctx, admin.User.ID, createdProject.ID, activeCancelCandidate.ID,
		"Integration test verifies cascading cancellation of live Task and Agent leases.")
	if err != nil || cancelledActiveRun.Status != RunCancelled {
		t.Fatalf("cancel active Runtime Run: run=%+v error=%v", cancelledActiveRun, err)
	}
	var cancelledTaskStatus, cancelledAgentStatus string
	if err := pool.QueryRow(ctx, `
		SELECT task.status,agent.status
		FROM tasks task
		JOIN agent_runs agent ON agent.task_id=task.id AND agent.project_id=task.project_id
		WHERE task.id=$1 AND task.project_id=$2
		ORDER BY agent.created_at DESC LIMIT 1
	`, activeCancelTaskLease.TaskID, createdProject.ID).Scan(&cancelledTaskStatus, &cancelledAgentStatus); err != nil {
		t.Fatalf("read cancelled Task and Agent state: %v", err)
	}
	if cancelledTaskStatus != "CANCELLED" || cancelledAgentStatus != "CANCELLED" {
		t.Fatalf("Run cancellation left Task/Agent active: task=%s agent=%s", cancelledTaskStatus, cancelledAgentStatus)
	}
	var dispatchStatus string
	if err := pool.QueryRow(ctx, "SELECT status FROM control_agent_dispatches WHERE id=$1", dispatchID).Scan(&dispatchStatus); err != nil {
		t.Fatalf("read cancelled Control Agent Dispatch: %v", err)
	}
	if dispatchStatus != "CANCELLED" {
		t.Fatalf("Run cancellation left Console Dispatch status=%s, want CANCELLED", dispatchStatus)
	}
	var cancellationLifecycleEvents int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM control_turn_events
		WHERE command_turn_id=$1 AND event_type IN ('AGENT_WORK_CANCELLED','TURN_CANCELLED')
	`, dispatchTurnID).Scan(&cancellationLifecycleEvents); err != nil {
		t.Fatalf("count Manual Console cancellation lifecycle events: %v", err)
	}
	if cancellationLifecycleEvents != 2 {
		t.Fatalf("Manual Console cancellation lifecycle events=%d, want Agent work summary and terminal Turn event", cancellationLifecycleEvents)
	}
	var cancelledAgentCount int
	if err := pool.QueryRow(ctx, `
		SELECT (payload->>'agent_run_count')::integer
		FROM control_turn_events
		WHERE command_turn_id=$1 AND event_type='AGENT_WORK_CANCELLED'
	`, dispatchTurnID).Scan(&cancelledAgentCount); err != nil {
		t.Fatalf("read Agent work cancellation summary: %v", err)
	}
	if cancelledAgentCount < 1 {
		t.Fatalf("Agent work cancellation summary reports %d active Agent Runs, want at least one", cancelledAgentCount)
	}
	var remainingTaskLeases int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM task_leases WHERE task_id=$1 AND project_id=$2", activeCancelTaskLease.TaskID, createdProject.ID).Scan(&remainingTaskLeases); err != nil {
		t.Fatalf("count leases after Run cancellation: %v", err)
	}
	if remainingTaskLeases != 0 {
		t.Fatalf("Run cancellation retained %d Task leases, want none", remainingTaskLeases)
	}
	if _, err := repository.HeartbeatTask(ctx, *activeCancelTaskLease, 30); err == nil {
		t.Fatal("cancelled Task lease unexpectedly remained valid")
	}

}



func containsAgentDelegationRole(roles []AgentDelegationProfile, name string) bool {
	for _, role := range roles { if role.Name == name { return true } }
	return false
}

func containsRelatedAgentRun(agents []AgentRelatedRun, id string) bool {
	for _, agent := range agents { if agent.AgentRunID == id { return true } }
	return false
}


func TestPostgres18WorkerInstanceRegistryMultiInstanceLifecycle(t *testing.T) {
	databaseURL := os.Getenv("GQ_TEST_DATABASE_URL")
	if databaseURL == "" { t.Skip("GQ_TEST_DATABASE_URL is not configured") }
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil { t.Fatalf("connect to PostgreSQL: %v", err) }
	defer adminPool.Close()
	schema := fmt.Sprintf("gq_workers_%d", time.Now().UnixNano())
	quotedSchema := pgx.Identifier{schema}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+quotedSchema); err != nil { t.Fatalf("create worker test schema: %v", err) }
	defer func(){ _, _ = adminPool.Exec(context.Background(), "DROP SCHEMA "+quotedSchema+" CASCADE") }()
	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil { t.Fatal(err) }
	poolConfig.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil { t.Fatal(err) }
	defer pool.Close()
	if err := migrate.Run(ctx, pool, migrations.Files); err != nil { t.Fatalf("apply migrations: %v", err) }
	repository, err := NewPostgresRepository(pool)
	if err != nil { t.Fatal(err) }
	firstID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	secondID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	for _, registration := range []WorkerInstanceRegistration{
		{WorkerID:firstID+"-agent",WorkerType:"AGENT",Hostname:"worker-node-a",ProcessID:1001,LeaseSeconds:30},
		{WorkerID:secondID+"-agent",WorkerType:"AGENT",Hostname:"worker-node-b",ProcessID:2002,LeaseSeconds:30},
	} {
		if err := repository.RegisterWorkerInstance(ctx,registration); err != nil { t.Fatalf("register independent worker %s: %v",registration.WorkerID,err) }
		if err := repository.SetWorkerInstanceStatus(ctx,registration.WorkerID,"HEALTHY","",""); err != nil { t.Fatal(err) }
	}
	items, err := repository.ListWorkerInstances(ctx,100)
	if err != nil || len(items)!=2 { t.Fatalf("list multi-instance registry: count=%d error=%v",len(items),err) }
	if err := repository.HeartbeatWorkerInstance(ctx,firstID+"-agent",30); err != nil { t.Fatalf("heartbeat worker A: %v",err) }
	if _, err := pool.Exec(ctx,"UPDATE worker_instances SET lease_expires_at=NOW()-INTERVAL '1 second' WHERE worker_id=$1",secondID+"-agent"); err != nil { t.Fatal(err) }
	items, err = repository.ListWorkerInstances(ctx,100)
	if err != nil { t.Fatal(err) }
	states:=make(map[string]string,len(items))
	for _, item := range items { states[item.WorkerID]=item.Status }
	if states[firstID+"-agent"]!="HEALTHY" || states[secondID+"-agent"]!="STALE" {
		t.Fatalf("multi-instance health states=%v, want A HEALTHY and B STALE",states)
	}
	if err := repository.HeartbeatWorkerInstance(ctx,secondID+"-agent",30); err != nil { t.Fatalf("recover stale worker heartbeat: %v",err) }
	if err := repository.SetWorkerInstanceStatus(ctx,firstID+"-agent","RESTARTING","INJECTED_RESTART","worker restart recovery test"); err != nil { t.Fatal(err) }
	if err := repository.SetWorkerInstanceStatus(ctx,firstID+"-agent","HEALTHY","",""); err != nil { t.Fatal(err) }
	if err := repository.SetWorkerInstanceStatus(ctx,secondID+"-agent","STOPPED","",""); err != nil { t.Fatal(err) }
	items, err = repository.ListWorkerInstances(ctx,100)
	if err != nil { t.Fatal(err) }
	for _, item := range items {
		if item.WorkerID==firstID+"-agent" && (item.Status!="HEALTHY" || item.RestartCount!=1) {
			t.Fatalf("worker A lifecycle=%+v, want HEALTHY with one restart",item)
		}
		if item.WorkerID==secondID+"-agent" && item.Status!="STOPPED" {
			t.Fatalf("worker B lifecycle=%+v, want STOPPED",item)
		}
	}
	evidenceRepository, err := evidence.NewPostgresRepository(pool)
	if err != nil { t.Fatal(err) }
	evidenceService, err := evidence.NewService(evidenceRepository)
	if err != nil { t.Fatal(err) }
	builtinRegistry, err := toolgateway.NewBuiltinRegistry(evidenceService,pool)
	if err != nil { t.Fatalf("initialize built-in Tool Registry: %v",err) }
	toolService, err := toolgateway.NewService(pool,evidenceService,policy.NewEngine("policy-v1",nil),builtinRegistry)
	if err != nil { t.Fatal(err) }
	catalog, err := toolService.ListCapabilityCatalog(ctx)
	if err != nil { t.Fatalf("read persisted capability catalog: %v",err) }
	if len(catalog)<9 { t.Fatalf("capability catalog count=%d, want at least 9 seeded capabilities",len(catalog)) }
	foundAPISchema:=false
	for _, capability := range catalog {
		if capability.CapabilityKey=="api.schema_review" {
			foundAPISchema=true
			if capability.ToolKey!="builtin.api.schema_review" || !capability.HandlerAvailable || !capability.Enabled {
				t.Fatalf("API schema capability mapping=%+v, want enabled registered static-review handler",capability)
			}
		}
	}
	if !foundAPISchema { t.Fatal("API schema capability missing from persisted catalog") }
}
