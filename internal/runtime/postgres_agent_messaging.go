package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shihao101/guiche/internal/identity"
)

// SendAgentMessage persists an immutable, size-limited message between Agent
// Executions in the same Project and Runtime Run.
func (r *PostgresRepository) SendAgentMessage(ctx context.Context, input AgentMessageInput) (AgentMessage, error) {
	if err := validateAgentMessageInput(input); err != nil {
		return AgentMessage{}, err
	}
	trust := input.TrustClassification
	if len(trust) == 0 {
		trust = json.RawMessage("{}")
	}
	messageID, err := identity.NewUUID()
	if err != nil {
		return AgentMessage{}, err
	}
	expiry := input.ExpiresInSeconds
	if expiry == 0 {
		expiry = 24 * 60 * 60
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return AgentMessage{}, fmt.Errorf("begin Agent message transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()

	var engagementID, taskID string
	err = tx.QueryRow(ctx, `
		SELECT sender.engagement_id::text, sender.task_id::text
		FROM agent_runs sender
		JOIN agent_runs receiver
		  ON receiver.id=$4 AND receiver.project_id=sender.project_id
		 AND receiver.runtime_run_id=sender.runtime_run_id
		JOIN runtime_runs run
		  ON run.id=sender.runtime_run_id AND run.project_id=sender.project_id
		WHERE sender.id=$1 AND sender.project_id=$2 AND sender.runtime_run_id=$3
		  AND sender.status NOT IN ('CANCELLED','QUARANTINED')
		  AND receiver.status NOT IN ('CANCELLED','QUARANTINED')
		  AND run.status NOT IN ('CANCELLED','FAILED','SUCCEEDED','BUDGET_EXHAUSTED')
		FOR SHARE OF sender, receiver, run
	`, input.SenderAgentRunID, input.ProjectID, input.RuntimeRunID, input.ReceiverAgentRunID).Scan(&engagementID, &taskID)
	if errors.Is(err, pgx.ErrNoRows) {
		return AgentMessage{}, ErrAgentMessageUnavailable
	}
	if err != nil {
		return AgentMessage{}, fmt.Errorf("validate Agent message participants: %w", err)
	}
	if input.DelegationID != "" {
		var related bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM agent_delegations
				WHERE id=$1 AND project_id=$2 AND runtime_run_id=$3
				  AND parent_agent_run_id IN ($4,$5)
				  AND (child_agent_run_id IS NULL OR child_agent_run_id IN ($4,$5))
			)
		`, input.DelegationID, input.ProjectID, input.RuntimeRunID,
			input.SenderAgentRunID, input.ReceiverAgentRunID).Scan(&related); err != nil {
			return AgentMessage{}, fmt.Errorf("validate Agent message delegation: %w", err)
		}
		if !related {
			return AgentMessage{}, ErrAgentMessageUnavailable
		}
	}

	var createdAt, expiresAt time.Time
	var status string
	var attempts int
	err = tx.QueryRow(ctx, `
		INSERT INTO agent_messages (
			id,project_id,runtime_run_id,sender_agent_run_id,receiver_agent_run_id,
			delegation_id,message_type,correlation_id,content_schema,content,
			trust_classification,idempotency_key,status,expires_at
		) VALUES (
			$1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7,$8,$9,$10::jsonb,$11::jsonb,
			$12,'PENDING',NOW()+($13*INTERVAL '1 second')
		)
		ON CONFLICT (runtime_run_id,sender_agent_run_id,idempotency_key) DO NOTHING
		RETURNING created_at,expires_at,status,attempts
	`, messageID, input.ProjectID, input.RuntimeRunID, input.SenderAgentRunID,
		input.ReceiverAgentRunID, input.DelegationID, string(input.MessageType),
		input.CorrelationID, input.ContentSchema, []byte(input.Content), []byte(trust),
		input.IdempotencyKey, expiry).Scan(&createdAt, &expiresAt, &status, &attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		var existing AgentMessage
		var existingCreated, existingExpiry time.Time
		err = tx.QueryRow(ctx, `
			SELECT id::text,project_id::text,runtime_run_id::text,
			       sender_agent_run_id::text,receiver_agent_run_id::text,
			       COALESCE(delegation_id::text,''),message_type,correlation_id::text,
			       content_schema,content,trust_classification,status,attempts,created_at,expires_at
			FROM agent_messages
			WHERE runtime_run_id=$1 AND sender_agent_run_id=$2 AND idempotency_key=$3
		`, input.RuntimeRunID, input.SenderAgentRunID, input.IdempotencyKey).Scan(
			&existing.ID, &existing.ProjectID, &existing.RuntimeRunID,
			&existing.SenderAgentRunID, &existing.ReceiverAgentRunID,
			&existing.DelegationID, &existing.MessageType, &existing.CorrelationID,
			&existing.ContentSchema, &existing.Content, &existing.TrustClassification,
			&existing.Status, &existing.Attempts, &existingCreated, &existingExpiry,
		)
		if err != nil {
			return AgentMessage{}, fmt.Errorf("load idempotent Agent message: %w", err)
		}
		if existing.ProjectID != input.ProjectID || existing.ReceiverAgentRunID != input.ReceiverAgentRunID ||
			existing.MessageType != input.MessageType || existing.ContentSchema != input.ContentSchema ||
			string(existing.Content) != string(input.Content) || string(existing.TrustClassification) != string(trust) {
			return AgentMessage{}, ErrAgentCollaborationInvalid
		}
		existing.CreatedAt = existingCreated.UTC().Format(time.RFC3339Nano)
		existing.ExpiresAt = existingExpiry.UTC().Format(time.RFC3339Nano)
		if err := tx.Commit(ctx); err != nil {
			return AgentMessage{}, fmt.Errorf("commit idempotent Agent message read: %w", err)
		}
		return existing, nil
	}
	if err != nil {
		return AgentMessage{}, fmt.Errorf("persist Agent message: %w", err)
	}
	if err := appendRuntimeEvent(ctx, tx, input.ProjectID, engagementID, taskID,
		"AGENT_MESSAGE_SENT", "Agent 之间发送了一条结构化协作消息。",
		map[string]any{"message_id": messageID, "sender_agent_run_id": input.SenderAgentRunID,
			"receiver_agent_run_id": input.ReceiverAgentRunID, "message_type": input.MessageType}); err != nil {
		return AgentMessage{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return AgentMessage{}, fmt.Errorf("commit Agent message: %w", err)
	}
	return AgentMessage{
		ID: messageID, ProjectID: input.ProjectID, RuntimeRunID: input.RuntimeRunID,
		SenderAgentRunID: input.SenderAgentRunID, ReceiverAgentRunID: input.ReceiverAgentRunID,
		DelegationID: input.DelegationID, MessageType: input.MessageType,
		CorrelationID: input.CorrelationID, ContentSchema: input.ContentSchema,
		Content: append(json.RawMessage(nil), input.Content...),
		TrustClassification: append(json.RawMessage(nil), trust...),
		Status: status, Attempts: attempts,
		CreatedAt: createdAt.UTC().Format(time.RFC3339Nano),
		ExpiresAt: expiresAt.UTC().Format(time.RFC3339Nano),
	}, nil
}

// ReceiveAgentMessages leases a bounded batch from one Agent Execution mailbox.
// Delivery is at-least-once; consumers must acknowledge only after durable handling.
func (r *PostgresRepository) ReceiveAgentMessages(ctx context.Context, projectID, runtimeRunID, receiverAgentRunID string, limit int) ([]AgentMessage, error) {
	if projectID == "" || runtimeRunID == "" || receiverAgentRunID == "" || limit < 1 || limit > 50 {
		return nil, ErrAgentCollaborationInvalid
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin Agent mailbox transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(ctx, `
		UPDATE agent_messages SET status='EXPIRED'
		WHERE project_id=$1 AND runtime_run_id=$2 AND receiver_agent_run_id=$3
		  AND status IN ('PENDING','PROCESSING') AND expires_at <= NOW()
	`, projectID, runtimeRunID, receiverAgentRunID); err != nil {
		return nil, fmt.Errorf("expire Agent mailbox messages: %w", err)
	}

	rows, err := tx.Query(ctx, `
		SELECT id::text,project_id::text,runtime_run_id::text,
		       sender_agent_run_id::text,receiver_agent_run_id::text,
		       COALESCE(delegation_id::text,''),message_type,correlation_id::text,
		       content_schema,content,trust_classification,attempts,created_at,expires_at
		FROM agent_messages
		WHERE project_id=$1 AND runtime_run_id=$2 AND receiver_agent_run_id=$3
		  AND status='PENDING' AND expires_at > NOW() AND attempts < max_attempts
		ORDER BY created_at,id
		LIMIT $4
		FOR UPDATE SKIP LOCKED
	`, projectID, runtimeRunID, receiverAgentRunID, limit)
	if err != nil {
		return nil, fmt.Errorf("claim Agent mailbox messages: %w", err)
	}
	items := make([]AgentMessage, 0)
	for rows.Next() {
		var item AgentMessage
		var createdAt, expiresAt time.Time
		if err := rows.Scan(
			&item.ID, &item.ProjectID, &item.RuntimeRunID,
			&item.SenderAgentRunID, &item.ReceiverAgentRunID,
			&item.DelegationID, &item.MessageType, &item.CorrelationID,
			&item.ContentSchema, &item.Content, &item.TrustClassification,
			&item.Attempts, &createdAt, &expiresAt,
		); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan Agent mailbox message: %w", err)
		}
		item.Status = "PROCESSING"
		item.Attempts++
		item.CreatedAt = createdAt.UTC().Format(time.RFC3339Nano)
		item.ExpiresAt = expiresAt.UTC().Format(time.RFC3339Nano)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("iterate Agent mailbox messages: %w", err)
	}
	rows.Close()
	for _, item := range items {
		if _, err := tx.Exec(ctx, `
			UPDATE agent_messages SET status='PROCESSING',attempts=attempts+1
			WHERE id=$1 AND project_id=$2 AND status='PENDING'
		`, item.ID, projectID); err != nil {
			return nil, fmt.Errorf("mark Agent message as processing: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE agent_messages SET status='FAILED',last_error_code='DELIVERY_ATTEMPTS_EXHAUSTED',
			last_error_summary='Message exceeded its delivery attempt limit.'
		WHERE project_id=$1 AND runtime_run_id=$2 AND receiver_agent_run_id=$3
		  AND status='PENDING' AND attempts >= max_attempts AND expires_at > NOW()
	`, projectID, runtimeRunID, receiverAgentRunID); err != nil {
		return nil, fmt.Errorf("fail exhausted Agent messages: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit Agent mailbox claim: %w", err)
	}
	return items, nil
}

// AcknowledgeAgentMessage marks a mailbox item as durably handled by its receiver.
func (r *PostgresRepository) AcknowledgeAgentMessage(ctx context.Context, projectID, runtimeRunID, receiverAgentRunID, messageID string) error {
	if projectID == "" || runtimeRunID == "" || receiverAgentRunID == "" || messageID == "" {
		return ErrAgentCollaborationInvalid
	}
	command, err := r.pool.Exec(ctx, `
		UPDATE agent_messages
		SET status='ACKNOWLEDGED',acknowledged_at=COALESCE(acknowledged_at,NOW())
		WHERE id=$1 AND project_id=$2 AND runtime_run_id=$3
		  AND receiver_agent_run_id=$4 AND status IN ('PENDING','PROCESSING','ACKNOWLEDGED')
		  AND expires_at > NOW()
	`, messageID, projectID, runtimeRunID, receiverAgentRunID)
	if err != nil {
		return fmt.Errorf("acknowledge Agent message: %w", err)
	}
	if command.RowsAffected() == 1 {
		return nil
	}
	return ErrAgentMessageUnavailable
}
