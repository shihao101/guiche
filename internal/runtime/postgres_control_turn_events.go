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

func controlTurnStatusForRunStatus(status RunStatus) string {
	switch status {
	case RunCreated, RunQueued:
		return "QUEUED"
	case RunInitializing:
		return "DISPATCHING"
	case RunPlanning:
		return "PLANNING"
	case RunRunning:
		return "RUNNING"
	case RunWaitingApproval:
		return "WAITING_FOR_APPROVAL"
	case RunWaitingUser:
		return "WAITING_FOR_USER"
	case RunPaused:
		return "PAUSED"
	case RunCancelling:
		return "CANCELLING"
	default:
		return ""
	}
}

func appendControlTurnEventInTx(
	ctx context.Context,
	tx pgx.Tx,
	controlTurnID string,
	eventType string,
	payload map[string]any,
) error {
	if controlTurnID == "" || eventType == "" {
		return errors.New("Control Turn ID and event type are required")
	}
	var conversationID string
	err := tx.QueryRow(ctx, `
		SELECT conversation_id::text
		FROM control_turns
		WHERE id = $1
		FOR UPDATE
	`, controlTurnID).Scan(&conversationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrAuthorizationLost
	}
	if err != nil {
		return fmt.Errorf("lock Control Turn event stream: %w", err)
	}
	var sequence, conversationSequence int64
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(sequence_no), 0) + 1
		FROM control_turn_events WHERE command_turn_id = $1
	`, controlTurnID).Scan(&sequence); err != nil {
		return fmt.Errorf("allocate Control Turn event sequence: %w", err)
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, conversationID); err != nil {
		return fmt.Errorf("lock Conversation event sequence: %w", err)
	}
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(conversation_sequence_no), 0) + 1
		FROM control_turn_events WHERE conversation_id = $1
	`, conversationID).Scan(&conversationSequence); err != nil {
		return fmt.Errorf("allocate Conversation event sequence: %w", err)
	}
	eventID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode Control Turn event payload: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO control_turn_events (
			id, conversation_id, command_turn_id, event_type,
			sequence_no, conversation_sequence_no, payload, occurred_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
	`, eventID, conversationID, controlTurnID, eventType, sequence, conversationSequence, encoded)
	if err != nil {
		return fmt.Errorf("persist Control Turn event: %w", err)
	}
	return nil
}

func completeManualConsoleTurnInTx(
	ctx context.Context,
	tx pgx.Tx,
	runtimeRunID string,
	projectID string,
	finalStatus string,
	summary string,
) error {
	if finalStatus != "COMPLETED" && finalStatus != "FAILED" && finalStatus != "CANCELLED" {
		return fmt.Errorf("unsupported terminal Control Turn status %q", finalStatus)
	}
	var controlTurnID, conversationID, ownerUserID, currentStatus string
	err := tx.QueryRow(ctx, `
		SELECT run.source_control_turn_id::text,
		       turn.conversation_id::text,
		       turn.initiating_user_id::text,
		       turn.status
		FROM runtime_runs run
		JOIN control_turns turn ON turn.id = run.source_control_turn_id
		WHERE run.id = $1 AND run.project_id = $2
		  AND run.source_type = 'MANUAL_CONSOLE'
		FOR UPDATE OF turn
	`, runtimeRunID, projectID).Scan(&controlTurnID, &conversationID, &ownerUserID, &currentStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load Manual Console Turn for finalization: %w", err)
	}
	// Runtime finalization may be retried after a worker crash or a lost
	// transaction acknowledgement. A terminal Turn is authoritative: do not
	// append another assistant message or duplicate its terminal event.
	switch currentStatus {
	case "COMPLETED", "FAILED", "CANCELLED":
		return nil
	}

	planSummary, err := json.Marshal(map[string]any{
		"runtime_run_id": runtimeRunID,
		"status": finalStatus,
		"summary": summary,
	})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		UPDATE control_turns
		SET status = $2, plan_summary = $3,
		    completed_at = NOW()
		WHERE id = $1
		  AND status NOT IN ('COMPLETED', 'FAILED', 'CANCELLED')
	`, controlTurnID, finalStatus, planSummary)
	if err != nil {
		return fmt.Errorf("finalize Manual Console Control Turn: %w", err)
	}
	messageID, err := identity.NewUUID()
	if err != nil {
		return err
	}
	metadata, _ := json.Marshal(map[string]any{
		"runtime_run_id": runtimeRunID,
		"control_turn_id": controlTurnID,
		"status": finalStatus,
	})
	_, err = tx.Exec(ctx, `
		INSERT INTO control_messages (
			id, conversation_id, role, sender_user_id, content,
			content_type, metadata
		) VALUES ($1, $2, 'ASSISTANT_MESSAGE', NULL, $3, 'TEXT', $4)
	`, messageID, conversationID, summary, metadata)
	if err != nil {
		return fmt.Errorf("persist Manual Console Assistant response: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE control_conversations
		SET updated_at = NOW(), last_message_at = NOW()
		WHERE id = $1 AND owner_user_id = $2
	`, conversationID, ownerUserID); err != nil {
		return fmt.Errorf("update Manual Console conversation activity: %w", err)
	}
	return appendControlTurnEventInTx(ctx, tx, controlTurnID,
		"TURN_"+finalStatus, map[string]any{
			"runtime_run_id": runtimeRunID,
			"assistant_message_id": messageID,
			"summary": summary,
			"status": finalStatus,
			"completed_at": time.Now().UTC(),
		})
}
