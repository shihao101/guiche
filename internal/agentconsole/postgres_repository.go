package agentconsole

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/internal/identity"
)

var (
	ErrNotFound = errors.New("Agent Console resource not found")
	ErrForbidden = errors.New("Agent Console operation is not permitted")
	ErrInvalidInput = errors.New("Agent Console input is invalid")
	ErrTurnActive = errors.New("Conversation already has an active Command Turn")
	ErrIdempotencyConflict = errors.New("Idempotency key was already used with different content")
)

type PostgresRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresRepository(pool *pgxpool.Pool) (*PostgresRepository, error) {
	if pool == nil {
		return nil, errors.New("Agent Console PostgreSQL pool is required")
	}
	return &PostgresRepository{pool: pool}, nil
}

func (r *PostgresRepository) CreateConversation(
	ctx context.Context,
	ownerUserID string,
	input CreateConversationInput,
) (Conversation, error) {
	title := strings.TrimSpace(input.Title)
	if ownerUserID == "" || input.WorkspaceID == "" || input.ProjectID == "" ||
		input.EngagementID == "" || title == "" || len([]rune(title)) > 160 {
		return Conversation{}, ErrInvalidInput
	}
	id, err := identity.NewUUID()
	if err != nil {
		return Conversation{}, err
	}
	preference, err := json.Marshal(input.ModelPreference)
	if err != nil {
		return Conversation{}, fmt.Errorf("encode Agent Console model preference: %w", err)
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO control_conversations (
			id, owner_user_id, workspace_id, project_id, engagement_id,
			title, status, model_preference
		) VALUES ($1, $2, $3, $4, $5, $6, 'ACTIVE', $7)
	`, id, ownerUserID, input.WorkspaceID, input.ProjectID,
		input.EngagementID, title, preference)
	if err != nil {
		return Conversation{}, fmt.Errorf("persist Agent Console Conversation: %w", err)
	}
	return r.GetConversation(ctx, ownerUserID, id)
}

func (r *PostgresRepository) ListConversations(
	ctx context.Context,
	ownerUserID string,
	projectID string,
	limit int,
) ([]Conversation, error) {
	if ownerUserID == "" {
		return nil, ErrInvalidInput
	}
	limit = normalizeAgentConsoleListLimit(limit, 40, 100)
	rows, err := r.pool.Query(ctx, conversationSelect+`
		WHERE conversation.owner_user_id = $1
		  AND conversation.status = 'ACTIVE'
		  AND ($2 = '' OR conversation.project_id = $2)
		ORDER BY conversation.last_message_at DESC NULLS LAST,
		         conversation.updated_at DESC, conversation.id
		LIMIT $3
`, ownerUserID, projectID, limit)
	if err != nil {
		return nil, fmt.Errorf("list Agent Console Conversations: %w", err)
	}
	defer rows.Close()
	items := make([]Conversation, 0)
	for rows.Next() {
		item, err := scanConversation(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Agent Console Conversations: %w", err)
	}
	return items, nil
}

func (r *PostgresRepository) GetConversation(
	ctx context.Context,
	ownerUserID string,
	conversationID string,
) (Conversation, error) {
	item, err := scanConversation(r.pool.QueryRow(ctx, conversationSelect+`
		WHERE conversation.id = $1
		  AND conversation.owner_user_id = $2
		  AND conversation.status = 'ACTIVE'
	`, conversationID, ownerUserID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Conversation{}, ErrNotFound
	}
	if err != nil {
		return Conversation{}, fmt.Errorf("get Agent Console Conversation: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) UpdateConversationTitle(
	ctx context.Context,
	ownerUserID, conversationID, title string,
) (Conversation, error) {
	title = strings.TrimSpace(title)
	if title == "" || len([]rune(title)) > 160 {
		return Conversation{}, ErrInvalidInput
	}
	command, err := r.pool.Exec(ctx, `
		UPDATE control_conversations
		SET title = $3, updated_at = NOW()
		WHERE id = $1 AND owner_user_id = $2 AND status = 'ACTIVE'
	`, conversationID, ownerUserID, title)
	if err != nil {
		return Conversation{}, fmt.Errorf("update Agent Console Conversation title: %w", err)
	}
	if command.RowsAffected() != 1 {
		return Conversation{}, ErrNotFound
	}
	return r.GetConversation(ctx, ownerUserID, conversationID)
}

func (r *PostgresRepository) DeleteConversation(ctx context.Context, ownerUserID, conversationID string) error {
	command, err := r.pool.Exec(ctx, `
		DELETE FROM control_conversations
		WHERE id = $1 AND owner_user_id = $2
	`, conversationID, ownerUserID)
	if err != nil {
		return fmt.Errorf("delete Agent Console Conversation: %w", err)
	}
	if command.RowsAffected() != 1 {
		return ErrNotFound
	}
	return nil
}

func (r *PostgresRepository) ListMessages(
	ctx context.Context,
	ownerUserID, conversationID string,
	limit int,
) ([]Message, error) {
	limit = normalizeAgentConsoleListLimit(limit, 80, 200)
	rows, err := r.pool.Query(ctx, `
		SELECT message.id::text, message.conversation_id::text,
		       message.role, message.content, message.content_type,
		       message.metadata, message.created_at
		FROM control_messages message
		JOIN control_conversations conversation
		  ON conversation.id = message.conversation_id
		WHERE message.conversation_id = $1
		  AND conversation.owner_user_id = $2
		  AND conversation.status = 'ACTIVE'
		ORDER BY message.created_at DESC, message.id DESC
		LIMIT $3
	`, conversationID, ownerUserID, limit)
	if err != nil {
		return nil, fmt.Errorf("list Agent Console messages: %w", err)
	}
	defer rows.Close()
	items := make([]Message, 0)
	for rows.Next() {
		item, err := scanMessage(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Agent Console messages: %w", err)
	}
	for left, right := 0, len(items)-1; left < right; left, right = left+1, right-1 {
		items[left], items[right] = items[right], items[left]
	}
	return items, nil
}

func (r *PostgresRepository) CreateUserMessageTurn(
	ctx context.Context,
	ownerUserID string,
	input SendMessageInput,
) (Message, Turn, error) {
	content := strings.TrimSpace(input.Content)
	input.IdempotencyKey = strings.TrimSpace(input.IdempotencyKey)
	if ownerUserID == "" || input.ConversationID == "" || content == "" || len(input.IdempotencyKey) > 200 {
		return Message{}, Turn{}, ErrInvalidInput
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return Message{}, Turn{}, fmt.Errorf("begin Agent Console user message: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var projectID, engagementID, conversationStatus string
	err = tx.QueryRow(ctx, `
		SELECT COALESCE(project_id::text, ''),
		       COALESCE(engagement_id::text, ''),
		       status
		FROM control_conversations
		WHERE id = $1 AND owner_user_id = $2
		FOR UPDATE
	`, input.ConversationID, ownerUserID).Scan(&projectID, &engagementID, &conversationStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return Message{}, Turn{}, ErrNotFound
	}
	if err != nil {
		return Message{}, Turn{}, fmt.Errorf("lock Agent Console Conversation: %w", err)
	}
	if conversationStatus != "ACTIVE" || projectID == "" || engagementID == "" {
		return Message{}, Turn{}, ErrInvalidInput
	}
	// A retried HTTP request resolves to the original human message and Turn.
	// The conversation row lock serializes this lookup with concurrent sends.
	if input.IdempotencyKey != "" {
		existing, lookupErr := scanMessage(tx.QueryRow(ctx, `
			SELECT id::text, conversation_id::text, role, content,
			       content_type, metadata, created_at
			FROM control_messages
			WHERE conversation_id = $1
			  AND sender_user_id = $2
			  AND role = 'USER_MESSAGE'
			  AND metadata->>'idempotency_key' = $3
			FOR UPDATE
		`, input.ConversationID, ownerUserID, input.IdempotencyKey))
		if lookupErr == nil {
			if existing.Content != content {
				return Message{}, Turn{}, ErrIdempotencyConflict
			}
			existingTurn, turnErr := scanTurn(tx.QueryRow(ctx, turnSelect+`
				WHERE turn.source_message_id = $1
				  AND turn.conversation_id = $2
				  AND conversation.owner_user_id = $3
			`, existing.ID, input.ConversationID, ownerUserID))
			if turnErr != nil {
				return Message{}, Turn{}, fmt.Errorf("restore idempotent Control Turn: %w", turnErr)
			}
			if err := tx.Commit(ctx); err != nil {
				return Message{}, Turn{}, fmt.Errorf("commit idempotent human message lookup: %w", err)
			}
			return existing, existingTurn, nil
		}
		if !errors.Is(lookupErr, pgx.ErrNoRows) {
			return Message{}, Turn{}, fmt.Errorf("lookup idempotent human message: %w", lookupErr)
		}
	}
	var active bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM control_turns
			WHERE conversation_id = $1
			  AND (
				EXISTS (
					SELECT 1
					FROM runtime_runs run
					WHERE run.source_control_turn_id = control_turns.id
					  AND run.status NOT IN ('SUCCEEDED', 'FAILED', 'CANCELLED', 'BUDGET_EXHAUSTED')
				)
				OR (
					NOT EXISTS (
						SELECT 1 FROM runtime_runs run
						WHERE run.source_control_turn_id = control_turns.id
					)
					AND status IN (
						'RECEIVED', 'UNDERSTANDING', 'PLANNING',
						'WAITING_FOR_APPROVAL', 'DISPATCHING', 'RUNNING', 'PAUSED',
						'WAITING_FOR_USER', 'CANCELLING'
					)
				)
			  )
		)
	`, input.ConversationID).Scan(&active); err != nil {
		return Message{}, Turn{}, fmt.Errorf("check active Agent Console Command Turn: %w", err)
	}
	if active {
		return Message{}, Turn{}, ErrTurnActive
	}

	messageID, err := identity.NewUUID()
	if err != nil {
		return Message{}, Turn{}, err
	}
	turnID, err := identity.NewUUID()
	if err != nil {
		return Message{}, Turn{}, err
	}
	messageMetadata, _ := json.Marshal(map[string]any{
		"source_type": "HUMAN_MESSAGE",
		"idempotency_key": input.IdempotencyKey,
	})
	_, err = tx.Exec(ctx, `
		INSERT INTO control_messages (
			id, conversation_id, role, sender_user_id,
			content, content_type, metadata
		) VALUES ($1, $2, 'USER_MESSAGE', $3, $4, 'TEXT', $5)
	`, messageID, input.ConversationID, ownerUserID, content, messageMetadata)
	if err != nil {
		return Message{}, Turn{}, fmt.Errorf("persist human Conversation message: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO control_turns (
			id, conversation_id, source_message_id, initiating_user_id,
			source_type, project_id, engagement_id, status, instruction_summary
		) VALUES ($1, $2, $3, $4, 'HUMAN_MESSAGE', $5, $6, 'RECEIVED', $7)
	`, turnID, input.ConversationID, messageID, ownerUserID,
		projectID, engagementID, clipInstruction(content, 1000))
	if err != nil {
		return Message{}, Turn{}, fmt.Errorf("create human-origin Control Turn: %w", err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, input.ConversationID); err != nil {
		return Message{}, Turn{}, fmt.Errorf("lock Conversation event sequence: %w", err)
	}
	var conversationSequence int64
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(conversation_sequence_no), 0) + 1
		FROM control_turn_events WHERE conversation_id = $1
	`, input.ConversationID).Scan(&conversationSequence); err != nil {
		return Message{}, Turn{}, fmt.Errorf("allocate initial Conversation event sequence: %w", err)
	}
	eventID, err := identity.NewUUID()
	if err != nil {
		return Message{}, Turn{}, err
	}
	eventPayload, _ := json.Marshal(map[string]any{
		"message_id": messageID,
		"source_type": "HUMAN_MESSAGE",
	})
	_, err = tx.Exec(ctx, `
		INSERT INTO control_turn_events (
			id, conversation_id, command_turn_id, event_type,
			sequence_no, conversation_sequence_no, payload, occurred_at
		) VALUES ($1, $2, $3, 'HUMAN_MESSAGE_RECEIVED', 1, $4, $5, NOW())
	`, eventID, input.ConversationID, turnID, conversationSequence, eventPayload)
	if err != nil {
		return Message{}, Turn{}, fmt.Errorf("persist first Control Turn event: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE control_conversations
		SET updated_at = NOW(), last_message_at = NOW()
		WHERE id = $1 AND owner_user_id = $2
	`, input.ConversationID, ownerUserID); err != nil {
		return Message{}, Turn{}, fmt.Errorf("update Conversation last message timestamp: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Message{}, Turn{}, fmt.Errorf("commit human Control Turn: %w", err)
	}
	return Message{
			ID: messageID, ConversationID: input.ConversationID,
			Role: "USER_MESSAGE", Content: content, ContentType: "TEXT",
			Metadata: map[string]any{"source_type": "HUMAN_MESSAGE"},
		},
		Turn{
			ID: turnID, ConversationID: input.ConversationID,
			ProjectID: projectID, EngagementID: engagementID,
			Status: "RECEIVED", InstructionSummary: clipInstruction(content, 1000),
		}, nil
}

func (r *PostgresRepository) MarkTurnFailed(
	ctx context.Context,
	ownerUserID, turnID, reason string,
) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	var conversationID string
	err = tx.QueryRow(ctx, `
		UPDATE control_turns turn
		SET status = 'FAILED', completed_at = NOW()
		FROM control_conversations conversation
		WHERE turn.id = $1
		  AND turn.conversation_id = conversation.id
		  AND conversation.owner_user_id = $2
		  AND turn.status NOT IN ('COMPLETED', 'FAILED', 'CANCELLED')
		  AND NOT EXISTS (
		      SELECT 1 FROM runtime_runs run
		      WHERE run.source_control_turn_id = turn.id
		  )
		RETURNING turn.conversation_id::text
	`, turnID, ownerUserID).Scan(&conversationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("mark Control Turn failed: %w", err)
	}
	var sequence, conversationSequence int64
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(sequence_no), 0) + 1
		FROM control_turn_events WHERE command_turn_id = $1
	`, turnID).Scan(&sequence); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, conversationID); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(conversation_sequence_no), 0) + 1
		FROM control_turn_events WHERE conversation_id = $1
	`, conversationID).Scan(&conversationSequence); err != nil {
		return err
	}
	eventID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	payload, _ := json.Marshal(map[string]string{"reason": clipInstruction(reason, 1000)})
	if _, err := tx.Exec(ctx, `
		INSERT INTO control_turn_events (
			id, conversation_id, command_turn_id, event_type,
			sequence_no, conversation_sequence_no, payload, occurred_at
		) VALUES ($1, $2, $3, 'TURN_START_FAILED', $4, $5, $6, NOW())
	`, eventID, conversationID, turnID, sequence, conversationSequence, payload); err != nil {
		return fmt.Errorf("persist Control Turn start failure event: %w", err)
	}
	messageID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO control_messages (
			id, conversation_id, role, content, content_type, metadata
		) VALUES ($1, $2, 'SYSTEM_NOTICE', $3, 'TEXT', $4)
	`, messageID, conversationID, "执行未能启动："+clipInstruction(reason, 1000),
		[]byte(fmt.Sprintf(`{"control_turn_id":%q,"status":"FAILED"}`, turnID)))
	if err != nil {
		return fmt.Errorf("persist Control Turn failure notice: %w", err)
	}
	_, err = tx.Exec(ctx, "UPDATE control_conversations SET updated_at = NOW(), last_message_at = NOW() WHERE id = $1", conversationID)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *PostgresRepository) ListTurns(
	ctx context.Context,
	ownerUserID, conversationID string,
	limit int,
) ([]Turn, error) {
	limit = normalizeAgentConsoleListLimit(limit, 40, 100)
	rows, err := r.pool.Query(ctx, turnSelect+`
		WHERE turn.conversation_id = $1
		  AND conversation.owner_user_id = $2
		ORDER BY turn.created_at DESC, turn.id DESC
		LIMIT $3
	`, conversationID, ownerUserID, limit)
	if err != nil {
		return nil, fmt.Errorf("list Control Turns: %w", err)
	}
	defer rows.Close()
	items := make([]Turn, 0)
	for rows.Next() {
		item, err := scanTurn(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for left, right := 0, len(items)-1; left < right; left, right = left+1, right-1 {
		items[left], items[right] = items[right], items[left]
	}
	return items, nil
}

func (r *PostgresRepository) GetTurn(
	ctx context.Context,
	ownerUserID, conversationID, turnID string,
) (Turn, error) {
	item, err := scanTurn(r.pool.QueryRow(ctx, turnSelect+`
		WHERE turn.conversation_id = $1
		  AND conversation.owner_user_id = $2
		  AND turn.id = $3
	`, conversationID, ownerUserID, turnID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Turn{}, ErrNotFound
	}
	if err != nil {
		return Turn{}, fmt.Errorf("get Control Turn: %w", err)
	}
	return item, nil
}

func (r *PostgresRepository) ListAgentDispatches(
	ctx context.Context,
	ownerUserID, conversationID, turnID string,
) ([]AgentDispatch, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT dispatch.id::text, dispatch.command_turn_id::text,
		       dispatch.agent_execution_id::text, dispatch.agent_type,
		       dispatch.agent_name, dispatch.assigned_objective,
		       CASE agent.status
		           WHEN 'TIMED_OUT' THEN 'TIMED_OUT'
		           WHEN 'INITIALIZING' THEN 'INITIALIZING'
		           WHEN 'COMPLETING' THEN 'COMPLETING'
		           WHEN 'WAITING_APPROVAL' THEN 'WAITING_FOR_APPROVAL'
		           WHEN 'WAITING_MODEL' THEN 'WAITING_MODEL'
		           WHEN 'WAITING_TOOL' THEN 'WAITING_TOOL'
		           WHEN 'PAUSED' THEN 'PAUSED'
		           WHEN 'COMPLETED' THEN 'COMPLETED'
		           WHEN 'FAILED' THEN 'FAILED'
		           WHEN 'CANCELLED' THEN 'CANCELLED'
		           WHEN 'QUARANTINED' THEN 'QUARANTINED'
		           ELSE dispatch.status
		       END,
		       dispatch.started_at, dispatch.completed_at,
		       COALESCE(delegation.parent_agent_run_id::text, agent.parent_agent_run_id::text, '') AS parent_agent_execution_id,
		       COALESCE(delegation.id::text, '') AS delegation_id,
		       COALESCE(delegation.depth, 0)::integer AS depth,
		       COALESCE(agent.resumes_agent_run_id::text, '') AS resumes_agent_execution_id,
		       dispatch.created_at
		FROM control_agent_dispatches dispatch
		JOIN control_turns turn ON turn.id = dispatch.command_turn_id
		JOIN control_conversations conversation ON conversation.id = turn.conversation_id
		JOIN agent_runs agent
		  ON agent.id = dispatch.agent_execution_id
		 AND agent.project_id = dispatch.project_id
		LEFT JOIN agent_delegations delegation
		  ON delegation.child_task_id = agent.task_id
		 AND delegation.project_id = agent.project_id
		 AND delegation.runtime_run_id = agent.runtime_run_id
		WHERE dispatch.command_turn_id = $1
		  AND turn.conversation_id = $2
		  AND conversation.owner_user_id = $3
		UNION ALL
		SELECT delegation.id::text, turn.id::text,
		       COALESCE(delegation.child_agent_run_id::text, ''),
		       'SPECIALIST', delegation.child_role, delegation.objective, delegation.status,
		       COALESCE(delegation.accepted_at, delegation.created_at), delegation.completed_at,
		       delegation.parent_agent_run_id::text, delegation.id::text,
		       delegation.depth, ''::text, delegation.created_at
		FROM agent_delegations delegation
		JOIN runtime_runs run
		  ON run.id = delegation.runtime_run_id AND run.project_id = delegation.project_id
		JOIN control_turns turn ON turn.id = run.source_control_turn_id
		JOIN control_conversations conversation ON conversation.id = turn.conversation_id
		WHERE turn.id = $1
		  AND turn.conversation_id = $2
		  AND conversation.owner_user_id = $3
		  AND NOT EXISTS (
		      SELECT 1 FROM control_agent_dispatches existing
		      WHERE existing.command_turn_id = turn.id
		        AND existing.agent_execution_id = delegation.child_agent_run_id
		  )
		ORDER BY created_at, id
	`, turnID, conversationID, ownerUserID)
	if err != nil {
		return nil, fmt.Errorf("list Control Agent Dispatches: %w", err)
	}
	defer rows.Close()
	items := make([]AgentDispatch, 0)
	for rows.Next() {
		var item AgentDispatch
		var createdAt time.Time
		if err := rows.Scan(&item.ID, &item.CommandTurnID, &item.AgentExecutionID,
			&item.AgentType, &item.AgentName, &item.AssignedObjective,
			&item.Status, &item.StartedAt, &item.CompletedAt,
			&item.ParentAgentExecutionID, &item.DelegationID, &item.Depth,
			&item.ResumesAgentExecutionID, &createdAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func (r *PostgresRepository) ListTurnEvents(
	ctx context.Context,
	ownerUserID, conversationID string,
	afterSequence int64,
	limit int,
) ([]TurnEvent, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := r.pool.Query(ctx, `
		SELECT event.id::text, event.conversation_id::text,
		       event.command_turn_id::text, event.event_type,
		       event.conversation_sequence_no, event.payload, event.occurred_at, event.persisted_at
		FROM control_turn_events event
		JOIN control_conversations conversation
		  ON conversation.id = event.conversation_id
		WHERE event.conversation_id = $1
		  AND conversation.owner_user_id = $2
		  AND conversation.status = 'ACTIVE'
		  AND event.conversation_sequence_no > $3
		ORDER BY event.conversation_sequence_no
		LIMIT $4
	`, conversationID, ownerUserID, afterSequence, limit)
	if err != nil {
		return nil, fmt.Errorf("list Control Turn events: %w", err)
	}
	defer rows.Close()
	items := make([]TurnEvent, 0)
	for rows.Next() {
		var item TurnEvent
		var payload []byte
		if err := rows.Scan(&item.ID, &item.ConversationID, &item.CommandTurnID,
			&item.EventType, &item.Sequence, &payload, &item.OccurredAt, &item.PersistedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(payload, &item.Payload); err != nil {
			return nil, fmt.Errorf("decode Control Turn event payload: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

const conversationSelect = `
	SELECT conversation.id::text, conversation.owner_user_id::text,
	       COALESCE(conversation.workspace_id::text, ''),
	       COALESCE(conversation.project_id::text, ''),
	       COALESCE(conversation.engagement_id::text, ''),
	       conversation.title, conversation.status,
	       conversation.model_preference,
	       conversation.created_at, conversation.updated_at, conversation.last_message_at
	FROM control_conversations conversation
`

const turnSelect = `
	SELECT turn.id::text, turn.conversation_id::text,
	       COALESCE(turn.project_id::text, ''), COALESCE(turn.engagement_id::text, ''),
	       turn.status, turn.instruction_summary, turn.plan_summary,
	       COALESCE(run.id::text, ''), COALESCE(run.status, ''),
	       turn.created_at, turn.started_at, turn.completed_at
	FROM control_turns turn
	JOIN control_conversations conversation ON conversation.id = turn.conversation_id
	LEFT JOIN runtime_runs run ON run.source_control_turn_id = turn.id
`

func scanConversation(row interface{ Scan(...any) error }) (Conversation, error) {
	var item Conversation
	var preference []byte
	err := row.Scan(
		&item.ID, &item.OwnerUserID, &item.WorkspaceID, &item.ProjectID,
		&item.EngagementID, &item.Title, &item.Status, &preference,
		&item.CreatedAt, &item.UpdatedAt, &item.LastMessageAt,
	)
	if err != nil {
		return Conversation{}, err
	}
	if err := json.Unmarshal(preference, &item.ModelPreference); err != nil {
		return Conversation{}, err
	}
	return item, nil
}

func scanMessage(row interface{ Scan(...any) error }) (Message, error) {
	var item Message
	var metadata []byte
	err := row.Scan(
		&item.ID, &item.ConversationID, &item.Role, &item.Content,
		&item.ContentType, &metadata, &item.CreatedAt,
	)
	if err != nil {
		return Message{}, err
	}
	if err := json.Unmarshal(metadata, &item.Metadata); err != nil {
		return Message{}, err
	}
	return item, nil
}

func scanTurn(row interface{ Scan(...any) error }) (Turn, error) {
	var item Turn
	var plan []byte
	err := row.Scan(
		&item.ID, &item.ConversationID, &item.ProjectID, &item.EngagementID,
		&item.Status, &item.InstructionSummary, &plan, &item.RuntimeRunID,
		&item.RuntimeStatus, &item.CreatedAt, &item.StartedAt, &item.CompletedAt,
	)
	if err != nil {
		return Turn{}, err
	}
	if err := json.Unmarshal(plan, &item.PlanSummary); err != nil {
		return Turn{}, err
	}
	item.Status = effectiveControlTurnStatus(item.Status, item.RuntimeStatus)
	return item, nil
}

func effectiveControlTurnStatus(turnStatus, runtimeStatus string) string {
	switch runtimeStatus {
	case "CREATED", "QUEUED":
		return "QUEUED"
	case "INITIALIZING":
		return "DISPATCHING"
	case "PLANNING":
		return "PLANNING"
	case "RUNNING":
		return "RUNNING"
	case "WAITING_APPROVAL":
		return "WAITING_FOR_APPROVAL"
	case "WAITING_USER":
		return "WAITING_FOR_USER"
	case "PAUSED":
		return "PAUSED"
	case "CANCELLING":
		return "CANCELLING"
	case "SUCCEEDED":
		return "COMPLETED"
	case "FAILED", "BUDGET_EXHAUSTED":
		return "FAILED"
	case "CANCELLED":
		return "CANCELLED"
	default:
		if runtimeStatus != "" {
			// Unknown future Runtime states are treated conservatively as active
			// until they are explicitly classified as terminal above.
			return "RUNNING"
		}
		return turnStatus
	}
}

func clipInstruction(value string, max int) string {
	runes := []rune(strings.TrimSpace(value))
	if len(runes) > max {
		return string(runes[:max])
	}
	return string(runes)
}


func normalizeAgentConsoleListLimit(limit, fallback, maximum int) int {
	if fallback <= 0 {
		fallback = 40
	}
	if maximum < fallback {
		maximum = fallback
	}
	if limit <= 0 {
		return fallback
	}
	if limit > maximum {
		return maximum
	}
	return limit
}
