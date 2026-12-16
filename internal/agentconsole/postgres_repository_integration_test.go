package agentconsole

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/auth"
	"github.com/shihao101/guiche/internal/database/migrate"
	"github.com/shihao101/guiche/internal/identity"
	"github.com/shihao101/guiche/internal/project"
	"github.com/shihao101/guiche/internal/runtime"
	"github.com/shihao101/guiche/migrations"
)

func TestPostgres18ManualConsoleHumanTurnAndRuntimeOrigin(t *testing.T) {
	databaseURL := os.Getenv("GQ_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("GQ_TEST_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect to PostgreSQL 18 test service: %v", err)
	}
	defer adminPool.Close()

	schema := fmt.Sprintf("gq_console_test_%d", time.Now().UnixNano())
	quotedSchema := pgx.Identifier{schema}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+quotedSchema); err != nil {
		t.Fatalf("create isolated Agent Console test schema: %v", err)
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
		t.Fatalf("create isolated Agent Console PostgreSQL pool: %v", err)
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
	admin, err := auth.BootstrapFirstAdministrator(ctx, authRepository, "console-admin", "console-password-123")
	if err != nil {
		t.Fatalf("bootstrap Agent Console integration administrator: %v", err)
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
		Name: "Agent Console Synthetic Project",
		Description: "Synthetic PostgreSQL integration fixture only.",
	})
	if err != nil {
		t.Fatalf("create isolated Agent Console Project: %v", err)
	}
	authDraft, err := projectService.CreateAuthorization(ctx, admin.User.ID, project.CreateAuthorizationInput{
		ProjectID: createdProject.ID,
		Name: "Agent Console synthetic authorization",
		AuthorityName: "Integration Test Owner",
		AuthorizationSource: "USER_ATTESTATION",
		AuthorizationNote: "Synthetic example.invalid scope; no real target is contacted.",
		ValidFrom: time.Now().UTC().Add(-time.Hour),
		Confirmed: true,
		Scopes: []project.AuthorizationScopeInput{{
			TargetType: "DOMAIN",
			TargetValue: "console.example.invalid",
			Action: "INCLUDE",
		}},
	})
	if err != nil {
		t.Fatalf("create synthetic Authorization: %v", err)
	}
	activeAuthorization, err := projectService.ActivateAuthorization(ctx, admin.User.ID, createdProject.ID, authDraft.ID)
	if err != nil {
		t.Fatalf("activate synthetic Authorization: %v", err)
	}
	engagementDraft, err := projectService.CreateEngagement(ctx, admin.User.ID, project.CreateEngagementInput{
		ProjectID: createdProject.ID,
		Name: "Manual Console Synthetic Engagement",
		Description: "No external network target; used to verify Human Turn provenance.",
		AuthorizationID: activeAuthorization.ID,
		Domains: []string{"API"},
	})
	if err != nil {
		t.Fatalf("create synthetic Engagement: %v", err)
	}
	readyEngagement, err := projectService.SetEngagementReady(ctx, admin.User.ID, createdProject.ID, engagementDraft.ID, activeAuthorization.ID)
	if err != nil {
		t.Fatalf("mark synthetic Engagement ready: %v", err)
	}

	runtimeRepository, err := runtime.NewPostgresRepository(pool)
	if err != nil {
		t.Fatal(err)
	}
	conversationRepository, err := NewPostgresRepository(pool)
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(conversationRepository, projectService, runtimeRepository)
	if err != nil {
		t.Fatal(err)
	}

	conversation, err := service.CreateConversation(ctx, admin.User.ID, CreateConversationInput{
		ProjectID: createdProject.ID,
		EngagementID: readyEngagement.ID,
		Title: "Synthetic API review conversation",
	})
	if err != nil {
		t.Fatalf("create owned Agent Console Conversation: %v", err)
	}
	if conversation.Status != "ACTIVE" || conversation.ProjectID != createdProject.ID ||
		conversation.EngagementID != readyEngagement.ID {
		t.Fatalf("unexpected persisted Agent Console Conversation: %+v", conversation)
	}
	if _, err := conversationRepository.GetConversation(ctx, "00000000-0000-4000-8000-000000000001", conversation.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-user Conversation read error = %v, want ErrNotFound", err)
	}

	instruction := "请仅分析当前授权测试活动中的用户上传 API Schema 证据，不访问任何外部目标。"
	created, err := service.SendMessage(ctx, admin.User.ID, SendMessageInput{
		ConversationID: conversation.ID,
		Content: instruction,
		IdempotencyKey: "console-synthetic-message-001",
	})
	if err != nil {
		t.Fatalf("send human message and create Manual Console Runtime Run: %v", err)
	}
	if created.Message.Role != "USER_MESSAGE" || created.Turn.Status != "PLANNING" ||
		created.RuntimeRunID == "" || created.RuntimeStatus != "QUEUED" {
		t.Fatalf("unexpected human message / Control Turn / Runtime result: %+v", created)
	}

	// A late error returned while reading an already-committed Runtime Run must
	// not overwrite the Control Turn's active lifecycle with FAILED.
	if err := conversationRepository.MarkTurnFailed(ctx, admin.User.ID, created.Turn.ID, "simulated post-commit read error"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("MarkTurnFailed after Runtime commit error = %v, want ErrNotFound/no-op", err)
	}
	var persistedTurnStatus string
	if err := pool.QueryRow(ctx, "SELECT status FROM control_turns WHERE id = $1", created.Turn.ID).Scan(&persistedTurnStatus); err != nil {
		t.Fatal(err)
	}
	if persistedTurnStatus != "PLANNING" {
		t.Fatalf("committed Runtime Run Turn status = %s, want PLANNING", persistedTurnStatus)
	}

	// A transport retry with the same key and payload must recover the original
	// message, Control Turn and Runtime Run instead of creating a second Turn.
	retried, err := service.SendMessage(ctx, admin.User.ID, SendMessageInput{
		ConversationID: conversation.ID,
		Content: instruction,
		IdempotencyKey: "console-synthetic-message-001",
	})
	if err != nil {
		t.Fatalf("retry idempotent human message: %v", err)
	}
	if retried.Message.ID != created.Message.ID || retried.Turn.ID != created.Turn.ID ||
		retried.RuntimeRunID != created.RuntimeRunID {
		t.Fatalf("idempotent retry created a different lifecycle: first=%+v retry=%+v", created, retried)
	}
	// Two concurrent starts for the same freshly-created HUMAN_MESSAGE Turn
	// must converge on one durable Runtime Run instead of one request losing
	// the row-lock race after the first request advances the Turn to PLANNING.
	concurrentConversation, err := service.CreateConversation(ctx, admin.User.ID, CreateConversationInput{
		ProjectID: createdProject.ID, EngagementID: readyEngagement.ID, Title: "Concurrent Manual Console start",
	})
	if err != nil { t.Fatalf("create concurrent-start Conversation: %v", err) }
	concurrentInstruction := "验证同一人工 Turn 的并发启动幂等性。"
	concurrentMessage, concurrentTurn, err := conversationRepository.CreateUserMessageTurn(ctx, admin.User.ID, SendMessageInput{
		ConversationID: concurrentConversation.ID, Content: concurrentInstruction, IdempotencyKey: "console-concurrent-start-001",
	})
	if err != nil { t.Fatalf("create concurrent-start HUMAN_MESSAGE Turn: %v", err) }
	if concurrentMessage.ID == "" || concurrentTurn.Status != "RECEIVED" {
		t.Fatalf("unexpected concurrent-start source message/Turn: message=%+v turn=%+v", concurrentMessage, concurrentTurn)
	}
	type startResult struct { run runtime.RuntimeRun; err error }
	startResults := make(chan startResult, 2)
	var startWG sync.WaitGroup
	for i := 0; i < 2; i++ {
		startWG.Add(1)
		go func() {
			defer startWG.Done()
			run, startErr := runtimeRepository.StartManualConsoleRun(ctx, admin.User.ID, runtime.StartManualConsoleRunInput{
				ControlTurnID: concurrentTurn.ID, Objective: concurrentInstruction, IdempotencyKey: "console-concurrent-start-001",
			})
			startResults <- startResult{run: run, err: startErr}
		}()
	}
	startWG.Wait()
	close(startResults)
	var concurrentRunID string
	for result := range startResults {
		if result.err != nil { t.Fatalf("concurrent Manual Console Run start failed: %v", result.err) }
		if concurrentRunID == "" { concurrentRunID = result.run.ID } else if result.run.ID != concurrentRunID {
			t.Fatalf("concurrent Manual Console starts created different Runtime Runs: %s and %s", concurrentRunID, result.run.ID)
		}
	}
	var concurrentRunCount int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM runtime_runs WHERE source_control_turn_id=$1", concurrentTurn.ID).Scan(&concurrentRunCount); err != nil {
		t.Fatalf("count concurrent Manual Console Runtime Runs: %v", err)
	}
	if concurrentRunCount != 1 { t.Fatalf("concurrent Manual Console Runtime Runs=%d, want exactly one", concurrentRunCount) }
	if _, err := service.SendMessage(ctx, admin.User.ID, SendMessageInput{
		ConversationID: conversation.ID,
		Content: "不同的指令内容",
		IdempotencyKey: "console-synthetic-message-001",
	}); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("reused idempotency key error = %v, want ErrIdempotencyConflict", err)
	}

	var turnSource, turnStatus, turnOwner string
	if err := pool.QueryRow(ctx, `
		SELECT source_type, status, initiating_user_id::text
		FROM control_turns WHERE id = $1
	`, created.Turn.ID).Scan(&turnSource, &turnStatus, &turnOwner); err != nil {
		t.Fatalf("load source Control Turn: %v", err)
	}
	if turnSource != "HUMAN_MESSAGE" || turnStatus != "PLANNING" || turnOwner != admin.User.ID {
		t.Fatalf("Control Turn provenance/status/owner = %s/%s/%s", turnSource, turnStatus, turnOwner)
	}

	var runSource, sourceControlTurn string
	if err := pool.QueryRow(ctx, `
		SELECT source_type, source_control_turn_id::text
		FROM runtime_runs WHERE id = $1
	`, created.RuntimeRunID).Scan(&runSource, &sourceControlTurn); err != nil {
		t.Fatalf("load Manual Console Runtime Run: %v", err)
	}
	if runSource != "MANUAL_CONSOLE" || sourceControlTurn != created.Turn.ID {
		t.Fatalf("Runtime Run provenance = %s/%s, want MANUAL_CONSOLE/%s", runSource, sourceControlTurn, created.Turn.ID)
	}

	// Materialize a synthetic parent/child Agent pair and its delegation. The
	// Console query must enrich the existing child Dispatch from authoritative
	// Agent Run + Delegation rows instead of hiding the hierarchy behind UNION.
	var agentProfileID string
	if err := pool.QueryRow(ctx, `
		SELECT id::text FROM agent_profiles
		WHERE name='SUPERVISOR' AND project_id IS NULL
		ORDER BY created_at LIMIT 1
	`).Scan(&agentProfileID); err != nil {
		t.Fatalf("load seeded Agent profile for dispatch hierarchy: %v", err)
	}
	parentTaskID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	childTaskID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	parentAgentRunID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	childAgentRunID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	previousAgentRunID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	delegationID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	childDispatchID, err := identity.NewUUID()
	if err != nil { t.Fatal(err) }
	if _, err := pool.Exec(ctx, `
		INSERT INTO tasks (id, project_id, engagement_id, runtime_run_id, task_type, title, status)
		VALUES
			($1, $3, $4, $5, 'AGENT_TASK', 'Synthetic parent Agent task', 'RUNNING'),
			($2, $3, $4, $5, 'AGENT_DELEGATION', 'Synthetic child Agent task', 'RUNNING')
	`, parentTaskID, childTaskID, createdProject.ID, readyEngagement.ID, created.RuntimeRunID); err != nil {
		t.Fatalf("create synthetic Agent tasks for Console hierarchy: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO agent_runs (
			id, project_id, engagement_id, task_id, agent_profile_id,
			status, runtime_run_id
		) VALUES ($1, $2, $3, $4, $5, 'RUNNING', $6)
	`, parentAgentRunID, createdProject.ID, readyEngagement.ID, parentTaskID, agentProfileID, created.RuntimeRunID); err != nil {
		t.Fatalf("create synthetic parent Agent Run: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO agent_runs (
			id, project_id, engagement_id, task_id, agent_profile_id,
			parent_agent_run_id, status, runtime_run_id, created_at, completed_at
		) VALUES ($1, $2, $3, $4, $5, $6, 'TIMED_OUT', $7, NOW() - INTERVAL '1 minute', NOW() - INTERVAL '1 minute')
	`, previousAgentRunID, createdProject.ID, readyEngagement.ID, childTaskID,
		agentProfileID, parentAgentRunID, created.RuntimeRunID); err != nil {
		t.Fatalf("create synthetic previous Agent attempt: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO agent_runs (
			id, project_id, engagement_id, task_id, agent_profile_id,
			parent_agent_run_id, resumes_agent_run_id, status, runtime_run_id
		) VALUES ($1, $2, $3, $4, $5, $6, $7, 'RUNNING', $8)
	`, childAgentRunID, createdProject.ID, readyEngagement.ID, childTaskID,
		agentProfileID, parentAgentRunID, previousAgentRunID, created.RuntimeRunID); err != nil {
		t.Fatalf("create resumed child Agent Run: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO agent_delegations (
			id, project_id, runtime_run_id, parent_agent_run_id, child_agent_run_id,
			parent_task_id, child_task_id, delegation_key, child_role, depth, status, objective
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'API_SPECIALIST', 1, 'RUNNING', 'Review a delegated synthetic API task')
	`, delegationID, createdProject.ID, created.RuntimeRunID, parentAgentRunID,
		childAgentRunID, parentTaskID, childTaskID,
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"); err != nil {
		t.Fatalf("create synthetic Agent Delegation: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO control_agent_dispatches (
			id, conversation_id, command_turn_id, project_id,
			agent_execution_id, agent_type, agent_name, assigned_objective, status, started_at
		) VALUES ($1, $2, $3, $4, $5, 'SPECIALIST', 'API Specialist', 'Review delegated API task', 'RUNNING', NOW())
	`, childDispatchID, conversation.ID, created.Turn.ID, createdProject.ID, childAgentRunID); err != nil {
		t.Fatalf("create synthetic child Console Dispatch: %v", err)
	}
	dispatches, err := conversationRepository.ListAgentDispatches(ctx, admin.User.ID, conversation.ID, created.Turn.ID)
	if err != nil {
		t.Fatalf("list hierarchical Agent Dispatches: %v", err)
	}
	childDispatchCount := 0
	for _, dispatch := range dispatches {
		if dispatch.AgentExecutionID != childAgentRunID { continue }
		childDispatchCount++
		if dispatch.ParentAgentExecutionID != parentAgentRunID ||
			dispatch.DelegationID != delegationID || dispatch.Depth != 1 ||
			dispatch.ResumesAgentExecutionID != previousAgentRunID {
			t.Fatalf("child Console Dispatch lost its Agent hierarchy/retry lineage: %+v", dispatch)
		}
	}
	if childDispatchCount != 1 {
		t.Fatalf("child Console Dispatch count=%d, want exactly one enriched Dispatch; all=%+v", childDispatchCount, dispatches)
	}

	// A worker lease can expire between heartbeats. Even if an older Dispatch
	// row still says RUNNING, the authoritative Agent Run timeout must be shown.
	if _, err := pool.Exec(ctx, "UPDATE agent_runs SET status='TIMED_OUT' WHERE id=$1", childAgentRunID); err != nil {
		t.Fatalf("mark synthetic child Agent Run timed out: %v", err)
	}
	timedOutDispatches, err := conversationRepository.ListAgentDispatches(ctx, admin.User.ID, conversation.ID, created.Turn.ID)
	if err != nil {
		t.Fatalf("list timed-out Agent Dispatch: %v", err)
	}
	var projectedDispatchStatus string
	for _, dispatch := range timedOutDispatches {
		if dispatch.AgentExecutionID == childAgentRunID {
			projectedDispatchStatus = dispatch.Status
			break
		}
	}
	if projectedDispatchStatus != "TIMED_OUT" {
		t.Fatalf("timed-out Agent Run Dispatch status=%q, want TIMED_OUT", projectedDispatchStatus)
	}

	events, err := service.ListTurnEvents(ctx, admin.User.ID, conversation.ID, 0, 20)
	if err != nil {
		t.Fatalf("replay Conversation-wide events: %v", err)
	}
	if len(events) < 2 || events[0].EventType != "HUMAN_MESSAGE_RECEIVED" ||
		events[1].EventType != "RUNTIME_RUN_CREATED" ||
		events[0].Sequence >= events[1].Sequence {
		t.Fatalf("human-origin event replay was not globally ordered: %+v", events)
	}
	var persistedCursor int64
	if err := pool.QueryRow(ctx, `
		SELECT conversation_sequence_no
		FROM control_turn_events
		WHERE id = $1
	`, events[1].ID).Scan(&persistedCursor); err != nil {
		t.Fatalf("read persisted Conversation event cursor: %v", err)
	}
	if persistedCursor != events[1].Sequence {
		t.Fatalf("replayed cursor=%d, persisted cursor=%d", events[1].Sequence, persistedCursor)
	}
	var duplicateCursors int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) - COUNT(DISTINCT conversation_sequence_no)
		FROM control_turn_events WHERE conversation_id = $1
	`, conversation.ID).Scan(&duplicateCursors); err != nil {
		t.Fatalf("check Conversation event cursor uniqueness: %v", err)
	}
	if duplicateCursors != 0 {
		t.Fatalf("Conversation has %d duplicate event cursors", duplicateCursors)
	}

	if _, err := service.SendMessage(ctx, admin.User.ID, SendMessageInput{
		ConversationID: conversation.ID,
		Content: "本轮尚未完成时不应启动第二轮。",
		IdempotencyKey: "console-synthetic-message-002",
	}); !errors.Is(err, ErrTurnActive) {
		t.Fatalf("second active Turn error = %v, want ErrTurnActive", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE control_turns SET status='WAITING_FOR_USER' WHERE id=$1", created.Turn.ID); err != nil {
		t.Fatalf("set Control Turn to WAITING_FOR_USER: %v", err)
	}
	if _, err := service.SendMessage(ctx, admin.User.ID, SendMessageInput{
		ConversationID: conversation.ID,
		Content: "等待用户补充时也不应启动第二轮。",
		IdempotencyKey: "console-synthetic-message-waiting-user",
	}); !errors.Is(err, ErrTurnActive) {
		t.Fatalf("WAITING_FOR_USER active Turn error = %v, want ErrTurnActive", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE control_turns SET status='PLANNING' WHERE id=$1", created.Turn.ID); err != nil {
		t.Fatalf("restore Control Turn after WAITING_FOR_USER assertion: %v", err)
	}

	// The Runtime Run is authoritative if the Control Turn row temporarily
	// lags behind it. A stale terminal Turn must neither hide the active Run
	// from the UI nor allow a second human instruction.
	if _, err := pool.Exec(ctx, "UPDATE control_turns SET status='FAILED' WHERE id=$1", created.Turn.ID); err != nil {
		t.Fatalf("simulate stale terminal Control Turn state: %v", err)
	}
	projectedTurns, err := service.ListTurns(ctx, admin.User.ID, conversation.ID, 20)
	if err != nil {
		t.Fatalf("list Turns with stale Control Turn state: %v", err)
	}
	var projectedStatus string
	for _, item := range projectedTurns {
		if item.ID == created.Turn.ID {
			projectedStatus = item.Status
			break
		}
	}
	if projectedStatus != "QUEUED" {
		t.Fatalf("Runtime-backed Control Turn status=%q, want QUEUED while Runtime Run is QUEUED", projectedStatus)
	}
	if _, err := service.SendMessage(ctx, admin.User.ID, SendMessageInput{
		ConversationID: conversation.ID,
		Content: "Runtime 仍在排队时不应因 Turn 状态滞后而启动第二轮。",
		IdempotencyKey: "console-synthetic-message-runtime-active",
	}); !errors.Is(err, ErrTurnActive) {
		t.Fatalf("active Runtime Run with stale terminal Turn error = %v, want ErrTurnActive", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE control_turns SET status='PLANNING' WHERE id=$1", created.Turn.ID); err != nil {
		t.Fatalf("restore Control Turn after Runtime lifecycle assertion: %v", err)
	}

	assistantMessageID, err := identity.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	forgedTurnID, err := identity.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO control_messages (
			id, conversation_id, role, sender_user_id, content, content_type
		) VALUES ($1, $2, 'ASSISTANT_MESSAGE', NULL, 'model-generated message', 'TEXT')
	`, assistantMessageID, conversation.ID); err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO control_turns (
			id, conversation_id, source_message_id, initiating_user_id,
			source_type, project_id, engagement_id, status
		) VALUES ($1, $2, $3, $4, 'HUMAN_MESSAGE', $5, $6, 'RECEIVED')
	`, forgedTurnID, conversation.ID, assistantMessageID, admin.User.ID, createdProject.ID, readyEngagement.ID)
	if err == nil {
		t.Fatal("Assistant-generated message was incorrectly allowed to create a HUMAN_MESSAGE Control Turn")
	}

	forgedRunID, err := identity.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO runtime_runs (
			id, project_id, engagement_id, owner_user_id, source_type,
			source_control_turn_id, status, objective
		) VALUES ($1, $2, $3, $4, 'MANUAL_CONSOLE', $5, 'QUEUED', 'forged worker-originated execution')
	`, forgedRunID, createdProject.ID, readyEngagement.ID, admin.User.ID, forgedTurnID)
	if err == nil {
		t.Fatal("Runtime Run with forged Control Turn source was incorrectly accepted")
	}

	// Conversely, a stale active-looking Turn must not block a new instruction
	// after its authoritative Runtime Run has already reached a terminal state.
	if _, err := pool.Exec(ctx, "UPDATE runtime_runs SET status='CANCELLED', completed_at=NOW() WHERE id=$1", created.RuntimeRunID); err != nil {
		t.Fatalf("mark synthetic Runtime Run terminal: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE control_turns SET status='RUNNING' WHERE id=$1", created.Turn.ID); err != nil {
		t.Fatalf("simulate stale active Control Turn state: %v", err)
	}
	afterTerminalRun, err := service.SendMessage(ctx, admin.User.ID, SendMessageInput{
		ConversationID: conversation.ID,
		Content: "Runtime 已终态时允许开始下一条人工指令。",
		IdempotencyKey: "console-synthetic-message-after-terminal-run",
	})
	if err != nil {
		t.Fatalf("send message after authoritative Runtime terminal state: %v", err)
	}
	if afterTerminalRun.RuntimeRunID == "" || afterTerminalRun.RuntimeStatus != "QUEUED" {
		t.Fatalf("new Turn after terminal Runtime Run did not start: %+v", afterTerminalRun)
	}
}
