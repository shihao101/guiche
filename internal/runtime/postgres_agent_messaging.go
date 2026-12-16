package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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

	if existing, found, lookupErr := loadIdempotentAgentMessage(ctx, tx, input, trust); lookupErr != nil {
		return AgentMessage{}, fmt.Errorf("load Agent message idempotency replay: %w", lookupErr)
	} else if found {
		if err := tx.Commit(ctx); err != nil {
			return AgentMessage{}, fmt.Errorf("commit idempotent Agent message replay: %w", err)
		}
		return existing, nil
	}

	var engagementID, taskID, sourceControlTurnID string
	err = tx.QueryRow(ctx, `
		SELECT sender.engagement_id::text, sender.task_id::text,
		       COALESCE(run.source_control_turn_id::text,'')
		FROM agent_runs sender
		JOIN agent_runs receiver
		  ON receiver.id=$4 AND receiver.project_id=sender.project_id
		 AND receiver.runtime_run_id=sender.runtime_run_id
		JOIN runtime_runs run
		  ON run.id=sender.runtime_run_id AND run.project_id=sender.project_id
		WHERE sender.id=$1 AND sender.project_id=$2 AND sender.runtime_run_id=$3
		  AND sender.status NOT IN ('COMPLETED','FAILED','CANCELLED','QUARANTINED','TIMED_OUT')
		  AND receiver.status NOT IN ('COMPLETED','FAILED','CANCELLED','QUARANTINED','TIMED_OUT')
		  AND run.status NOT IN ('CANCELLED','FAILED','SUCCEEDED','BUDGET_EXHAUSTED')
		FOR SHARE OF sender, receiver, run
	`, input.SenderAgentRunID, input.ProjectID, input.RuntimeRunID, input.ReceiverAgentRunID).Scan(&engagementID, &taskID, &sourceControlTurnID)
	if errors.Is(err, pgx.ErrNoRows) {
		return AgentMessage{}, ErrAgentMessageUnavailable
	}
	if err != nil {
		return AgentMessage{}, fmt.Errorf("validate Agent message participants: %w", err)
	}
	if input.DelegationID != "" {
		var related bool
		if err := tx.QueryRow(ctx, `
			WITH RECURSIVE parent_lineage(id,path) AS (
				SELECT parent_agent_run_id,ARRAY[parent_agent_run_id] FROM agent_delegations
				WHERE id=$1 AND project_id=$2 AND runtime_run_id=$3
				UNION ALL
				SELECT resumed.id,parent_lineage.path || resumed.id
				FROM agent_runs resumed
				JOIN parent_lineage ON resumed.resumes_agent_run_id=parent_lineage.id
				WHERE resumed.project_id=$2 AND resumed.runtime_run_id=$3
				  AND NOT resumed.id=ANY(parent_lineage.path)
			),
			child_lineage(id,path) AS (
				SELECT child_agent_run_id,ARRAY[child_agent_run_id] FROM agent_delegations
				WHERE id=$1 AND project_id=$2 AND runtime_run_id=$3 AND child_agent_run_id IS NOT NULL
				UNION ALL
				SELECT resumed.id,child_lineage.path || resumed.id
				FROM agent_runs resumed
				JOIN child_lineage ON resumed.resumes_agent_run_id=child_lineage.id
				WHERE resumed.project_id=$2 AND resumed.runtime_run_id=$3
				  AND NOT resumed.id=ANY(child_lineage.path)
			)
			SELECT EXISTS (
				SELECT 1 FROM agent_delegations delegation
				WHERE delegation.id=$1 AND delegation.project_id=$2 AND delegation.runtime_run_id=$3
				  AND delegation.child_agent_run_id IS NOT NULL
				  AND (
					($4 IN (SELECT id FROM parent_lineage) AND $5 IN (SELECT id FROM child_lineage))
					OR ($5 IN (SELECT id FROM parent_lineage) AND $4 IN (SELECT id FROM child_lineage))
				  )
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
		existing, found, lookupErr := loadIdempotentAgentMessage(ctx, tx, input, trust)
		if lookupErr != nil {
			return AgentMessage{}, fmt.Errorf("load idempotent Agent message: %w", lookupErr)
		}
		if !found { return AgentMessage{}, ErrAgentCollaborationInvalid }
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
	if sourceControlTurnID != "" {
		if err := appendControlTurnEventInTx(ctx, tx, sourceControlTurnID,
			"AGENT_MESSAGE_SENT", map[string]any{
				"message_id": messageID,
				"sender_agent_run_id": input.SenderAgentRunID,
				"receiver_agent_run_id": input.ReceiverAgentRunID,
				"message_type": input.MessageType,
				"delegation_id": input.DelegationID,
			}); err != nil {
			return AgentMessage{}, fmt.Errorf("publish Agent collaboration message to Console: %w", err)
		}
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

// ReceiveAgentMessages leases a configurable batch from one Agent Execution mailbox; zero means unlimited.
// Delivery is at-least-once; consumers must acknowledge only after durable handling.
func (r *PostgresRepository) ReceiveAgentMessages(ctx context.Context, projectID, runtimeRunID, receiverAgentRunID, workerID string, limit int) ([]AgentMessage, error) {
	if projectID == "" || runtimeRunID == "" || receiverAgentRunID == "" || workerID == "" || limit < 0 {
		return nil, ErrAgentCollaborationInvalid
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin Agent mailbox transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(ctx, `
		WITH RECURSIVE lineage(id,resumes_agent_run_id,path) AS (
			SELECT id,resumes_agent_run_id,ARRAY[id] FROM agent_runs
			WHERE id=$3 AND project_id=$1 AND runtime_run_id=$2
			UNION ALL
			SELECT previous.id,previous.resumes_agent_run_id,lineage.path || previous.id
			FROM agent_runs previous JOIN lineage ON previous.id=lineage.resumes_agent_run_id
			WHERE previous.project_id=$1 AND previous.runtime_run_id=$2
			  AND NOT previous.id=ANY(lineage.path)
		)
		UPDATE agent_messages SET status='EXPIRED',lease_owner=NULL,lease_until=NULL
		WHERE project_id=$1 AND runtime_run_id=$2
		  AND receiver_agent_run_id IN (SELECT id FROM lineage)
		  AND status IN ('PENDING','PROCESSING') AND expires_at <= NOW()
	`, projectID, runtimeRunID, receiverAgentRunID); err != nil {
		return nil, fmt.Errorf("expire Agent mailbox messages: %w", err)
	}

	rows, err := tx.Query(ctx, `
		WITH RECURSIVE lineage(id,resumes_agent_run_id,path) AS (
			SELECT id,resumes_agent_run_id,ARRAY[id] FROM agent_runs
			WHERE id=$3 AND project_id=$1 AND runtime_run_id=$2
			UNION ALL
			SELECT previous.id,previous.resumes_agent_run_id,lineage.path || previous.id
			FROM agent_runs previous JOIN lineage ON previous.id=lineage.resumes_agent_run_id
			WHERE previous.project_id=$1 AND previous.runtime_run_id=$2
			  AND NOT previous.id=ANY(lineage.path)
		)
		SELECT id::text,project_id::text,runtime_run_id::text,
		       sender_agent_run_id::text,receiver_agent_run_id::text,
		       COALESCE(delegation_id::text,''),message_type,correlation_id::text,
		       content_schema,content,trust_classification,attempts,lease_generation,
		       created_at,expires_at
		FROM agent_messages
		WHERE project_id=$1 AND runtime_run_id=$2
		  AND receiver_agent_run_id IN (SELECT id FROM lineage)
		  AND expires_at > NOW() AND (max_attempts <= 0 OR attempts < max_attempts)
		  AND (status='PENDING' OR (status='PROCESSING' AND lease_until <= NOW()))
		ORDER BY created_at,id
		LIMIT NULLIF($4, 0)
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
			&item.Attempts, &item.LeaseGeneration, &createdAt, &expiresAt,
		); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan Agent mailbox message: %w", err)
		}
		item.CreatedAt = createdAt.UTC().Format(time.RFC3339Nano)
		item.ExpiresAt = expiresAt.UTC().Format(time.RFC3339Nano)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("iterate Agent mailbox messages: %w", err)
	}
	rows.Close()

	for index := range items {
		item := &items[index]
		var leaseExpiresAt time.Time
		err := tx.QueryRow(ctx, `
			UPDATE agent_messages
			SET status='PROCESSING',attempts=attempts+1,lease_owner=$3,
			    lease_until=NOW()+INTERVAL '30 seconds',lease_generation=lease_generation+1
			WHERE id=$1 AND project_id=$2
			  AND (status='PENDING' OR (status='PROCESSING' AND lease_until <= NOW()))
			RETURNING attempts,lease_generation,lease_until
		`, item.ID, projectID, workerID).Scan(&item.Attempts, &item.LeaseGeneration, &leaseExpiresAt)
		if err != nil {
			return nil, fmt.Errorf("lease Agent mailbox message: %w", err)
		}
		item.Status = "PROCESSING"
		item.LeaseOwner = workerID
		item.LeaseExpiresAt = leaseExpiresAt.UTC().Format(time.RFC3339Nano)
	}
	if _, err := tx.Exec(ctx, `
		WITH RECURSIVE lineage(id,resumes_agent_run_id,path) AS (
			SELECT id,resumes_agent_run_id,ARRAY[id] FROM agent_runs
			WHERE id=$3 AND project_id=$1 AND runtime_run_id=$2
			UNION ALL
			SELECT previous.id,previous.resumes_agent_run_id,lineage.path || previous.id
			FROM agent_runs previous JOIN lineage ON previous.id=lineage.resumes_agent_run_id
			WHERE previous.project_id=$1 AND previous.runtime_run_id=$2
			  AND NOT previous.id=ANY(lineage.path)
		)
		UPDATE agent_messages SET status='FAILED',lease_owner=NULL,lease_until=NULL,
			last_error_code='DELIVERY_ATTEMPTS_EXHAUSTED',
			last_error_summary='Message exceeded its delivery attempt limit.'
		WHERE project_id=$1 AND runtime_run_id=$2
		  AND receiver_agent_run_id IN (SELECT id FROM lineage)
		  AND status IN ('PENDING','PROCESSING') AND max_attempts > 0 AND attempts >= max_attempts
		  AND expires_at > NOW()
		  AND (status='PENDING' OR lease_until <= NOW())
	`, projectID, runtimeRunID, receiverAgentRunID); err != nil {
		return nil, fmt.Errorf("fail exhausted Agent messages: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit Agent mailbox claim: %w", err)
	}
	return items, nil
}

// ExtendAgentMessageLease renews a message lease while its receiver is still
// processing the associated AI decision round. Owner and generation fence
// stale workers from extending a newer delivery.
func (r *PostgresRepository) ExtendAgentMessageLease(ctx context.Context, projectID, runtimeRunID, receiverAgentRunID, messageID, workerID string, leaseGeneration int64) error {
	if projectID == "" || runtimeRunID == "" || receiverAgentRunID == "" ||
		messageID == "" || workerID == "" || leaseGeneration <= 0 {
		return ErrAgentCollaborationInvalid
	}
	command, err := r.pool.Exec(ctx, `
		UPDATE agent_messages
		SET lease_until=NOW()+INTERVAL '30 seconds'
		WHERE id=$1 AND project_id=$2 AND runtime_run_id=$3
		  AND receiver_agent_run_id=$4 AND status='PROCESSING'
		  AND lease_owner=$5 AND lease_generation=$6
		  AND lease_until > NOW() AND expires_at > NOW()
	`, messageID, projectID, runtimeRunID, receiverAgentRunID, workerID, leaseGeneration)
	if err != nil {
		return fmt.Errorf("extend Agent message lease: %w", err)
	}
	if command.RowsAffected() != 1 {
		return ErrAgentMessageUnavailable
	}
	return nil
}

// NackAgentMessage releases a failed delivery with bounded exponential backoff.
// Lease owner and generation fence stale workers from delaying a newer claim.
func (r *PostgresRepository) NackAgentMessage(ctx context.Context, projectID, runtimeRunID, receiverAgentRunID, messageID, workerID string, leaseGeneration int64, errorCode, errorSummary string) error {
	if projectID == "" || runtimeRunID == "" || receiverAgentRunID == "" || messageID == "" || workerID == "" || leaseGeneration <= 0 || strings.TrimSpace(errorCode) == "" || len(errorCode) > 120 || len(errorSummary) > 1200 { return ErrAgentCollaborationInvalid }
	command, err := r.pool.Exec(ctx, `
		UPDATE agent_messages
		SET status=CASE WHEN max_attempts > 0 AND attempts >= max_attempts THEN 'FAILED' ELSE 'PROCESSING' END,
		    lease_owner=NULL,
		    lease_until=CASE WHEN max_attempts > 0 AND attempts >= max_attempts THEN NULL
		      ELSE NOW() + make_interval(secs => LEAST(900, 5 * power(2, LEAST(8, GREATEST(0, attempts-1))))::int) END,
		    last_error_code=$7,last_error_summary=$8
		WHERE id=$1 AND project_id=$2 AND runtime_run_id=$3 AND receiver_agent_run_id=$4
		  AND status='PROCESSING' AND lease_owner=$5 AND lease_generation=$6 AND lease_until > NOW()
	`, messageID, projectID, runtimeRunID, receiverAgentRunID, workerID, leaseGeneration, errorCode, safeSummary(errorSummary))
	if err != nil { return fmt.Errorf("nack Agent message: %w", err) }
	if command.RowsAffected() != 1 { return ErrAgentMessageUnavailable }
	return nil
}
// AcknowledgeAgentMessage marks a mailbox item as durably handled by its receiver.
func (r *PostgresRepository) AcknowledgeAgentMessage(ctx context.Context, projectID, runtimeRunID, receiverAgentRunID, messageID, workerID string, leaseGeneration int64) error {
	if projectID == "" || runtimeRunID == "" || receiverAgentRunID == "" ||
		messageID == "" || workerID == "" || leaseGeneration <= 0 {
		return ErrAgentCollaborationInvalid
	}
	command, err := r.pool.Exec(ctx, `
		UPDATE agent_messages
		SET status='ACKNOWLEDGED',acknowledged_at=COALESCE(acknowledged_at,NOW()),
		    lease_owner=NULL,lease_until=NULL
		WHERE id=$1 AND project_id=$2 AND runtime_run_id=$3
		  AND receiver_agent_run_id=$4 AND status='PROCESSING'
		  AND lease_owner=$5 AND lease_generation=$6 AND lease_until > NOW()
		  AND expires_at > NOW()
	`, messageID, projectID, runtimeRunID, receiverAgentRunID, workerID, leaseGeneration)
	if err != nil {
		return fmt.Errorf("acknowledge Agent message: %w", err)
	}
	if command.RowsAffected() == 1 {
		return nil
	}
	var acknowledged bool
	if err := r.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM agent_messages
			WHERE id=$1 AND project_id=$2 AND runtime_run_id=$3
			  AND receiver_agent_run_id=$4 AND status='ACKNOWLEDGED'
		)
	`, messageID, projectID, runtimeRunID, receiverAgentRunID).Scan(&acknowledged); err != nil {
		return fmt.Errorf("verify Agent message acknowledgement: %w", err)
	}
	if acknowledged {
		return nil
	}
	return ErrAgentMessageUnavailable
}

func loadIdempotentAgentMessage(ctx context.Context, tx pgx.Tx, input AgentMessageInput, trust json.RawMessage) (AgentMessage, bool, error) {
	var existing AgentMessage
	var createdAt, expiresAt time.Time
	var samePayload bool
	err := tx.QueryRow(ctx, `
		SELECT id::text,project_id::text,runtime_run_id::text,
		       sender_agent_run_id::text,receiver_agent_run_id::text,
		       COALESCE(delegation_id::text,''),message_type,correlation_id::text,
		       content_schema,content,trust_classification,status,attempts,created_at,expires_at,
		       (receiver_agent_run_id=$4 AND COALESCE(delegation_id::text,'')=$5
		        AND message_type=$6 AND content_schema=$7
		        AND content=$8::jsonb AND trust_classification=$9::jsonb
		        AND correlation_id=$10) AS same_payload
		FROM agent_messages
		WHERE runtime_run_id=$1 AND sender_agent_run_id=$2 AND idempotency_key=$3
	`, input.RuntimeRunID, input.SenderAgentRunID, input.IdempotencyKey,
		input.ReceiverAgentRunID, input.DelegationID, string(input.MessageType),
		input.ContentSchema, []byte(input.Content), []byte(trust), input.CorrelationID).Scan(
		&existing.ID, &existing.ProjectID, &existing.RuntimeRunID,
		&existing.SenderAgentRunID, &existing.ReceiverAgentRunID,
		&existing.DelegationID, &existing.MessageType, &existing.CorrelationID,
		&existing.ContentSchema, &existing.Content, &existing.TrustClassification,
		&existing.Status, &existing.Attempts, &createdAt, &expiresAt, &samePayload,
	)
	if errors.Is(err, pgx.ErrNoRows) { return AgentMessage{}, false, nil }
	if err != nil { return AgentMessage{}, false, err }
	if existing.ProjectID != input.ProjectID || !samePayload {
		return AgentMessage{}, false, ErrAgentCollaborationInvalid
	}
	existing.CreatedAt = createdAt.UTC().Format(time.RFC3339Nano)
	existing.ExpiresAt = expiresAt.UTC().Format(time.RFC3339Nano)
	return existing, true, nil
}
