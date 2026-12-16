package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shihao101/guiche/internal/identity"
)

// SaveAgentCheckpoint stores a content-addressed, immutable Agent continuation
// point. A checkpoint is scoped to the same Project, Run, Task and Agent Run.
func (r *PostgresRepository) SaveAgentCheckpoint(ctx context.Context, input AgentCheckpointInput) (AgentCheckpoint, error) {
	stateHash, err := validateAgentCheckpointInput(input)
	if err != nil {
		return AgentCheckpoint{}, err
	}
	var canonicalState string
	if err := txCanonicalAgentState(ctx, r.pool, input.StateSnapshot, &canonicalState); err != nil {
		return AgentCheckpoint{}, err
	}
	sum := sha256.Sum256([]byte(canonicalState))
	stateHash = hex.EncodeToString(sum[:])
	budget := input.BudgetSnapshot
	if len(budget) == 0 { budget = json.RawMessage("{}") }
	contextRef := input.ContextReference
	if len(contextRef) == 0 { contextRef = json.RawMessage("{}") }
	if input.PendingInvocationRefs == nil { input.PendingInvocationRefs = []string{} }
	if input.PendingMessageIDs == nil { input.PendingMessageIDs = []string{} }
	invocationsJSON, _ := json.Marshal(input.PendingInvocationRefs)
	messagesJSON, _ := json.Marshal(input.PendingMessageIDs)
	checkpointID, err := identity.NewUUID()
	if err != nil { return AgentCheckpoint{}, err }

	tx, err := r.pool.Begin(ctx)
	if err != nil { return AgentCheckpoint{}, fmt.Errorf("begin Agent checkpoint transaction: %w", err) }
	defer func() { _ = tx.Rollback(context.Background()) }()
	lease := TaskLease{TaskID: input.TaskID, ProjectID: input.ProjectID, RuntimeRunID: input.RuntimeRunID,
		AgentRunID: input.AgentRunID, WorkerID: input.WorkerID, Token: input.LeaseToken, Generation: input.LeaseGeneration}
	leaseHash := sha256.Sum256([]byte(input.LeaseToken))
	if err := verifyTaskLease(ctx, tx, lease, leaseHash[:]); err != nil { return AgentCheckpoint{}, err }

	var engagementID, sourceControlTurnID string
	err = tx.QueryRow(ctx, `
		SELECT COALESCE(task.engagement_id::text,'' ),
		       COALESCE(run.source_control_turn_id::text,'')
		FROM agent_runs agent
		JOIN tasks task ON task.id=agent.task_id AND task.project_id=agent.project_id
		JOIN runtime_runs run ON run.id=agent.runtime_run_id AND run.project_id=agent.project_id
		WHERE agent.id=$1 AND agent.project_id=$2 AND agent.runtime_run_id=$3
		  AND task.id=$4 AND agent.status IN ('INITIALIZING','RUNNING','WAITING_MODEL','WAITING_TOOL','WAITING_APPROVAL','PAUSED')
		  AND task.status IN ('RUNNING','WAITING_APPROVAL','PAUSED')
		  AND run.status='RUNNING'
		FOR UPDATE OF agent,task,run
	`, input.AgentRunID, input.ProjectID, input.RuntimeRunID, input.TaskID).Scan(&engagementID, &sourceControlTurnID)
	if errors.Is(err, pgx.ErrNoRows) { return AgentCheckpoint{}, ErrAgentCheckpointInvalid }
	if err != nil { return AgentCheckpoint{}, fmt.Errorf("validate Agent checkpoint owner: %w", err) }

	if input.LastEventSequence == 0 {
		if err := tx.QueryRow(ctx, `SELECT COALESCE(event_sequence,0) FROM projects WHERE id=$1`, input.ProjectID).Scan(&input.LastEventSequence); err != nil {
			return AgentCheckpoint{}, fmt.Errorf("read checkpoint event sequence: %w", err)
		}
	}
	var checkpointNumber int64
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(checkpoint_number),0)+1
		FROM agent_checkpoints
		WHERE project_id=$1 AND runtime_run_id=$2 AND agent_run_id=$3
	`, input.ProjectID, input.RuntimeRunID, input.AgentRunID).Scan(&checkpointNumber); err != nil {
		return AgentCheckpoint{}, fmt.Errorf("allocate Agent checkpoint sequence: %w", err)
	}
	var createdAt time.Time
	err = tx.QueryRow(ctx, `
		INSERT INTO agent_checkpoints (
			id,project_id,runtime_run_id,task_id,agent_run_id,checkpoint_number,
			checkpoint_type,state_snapshot,state_hash,current_turn,current_step,
			last_event_sequence,pending_invocation_refs,pending_message_ids,
			budget_snapshot,context_reference
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8::jsonb,$9,$10,$11,$12,
			$13::jsonb,$14::jsonb,$15::jsonb,$16::jsonb
		)
		RETURNING created_at
	`, checkpointID, input.ProjectID, input.RuntimeRunID, input.TaskID,
		input.AgentRunID, checkpointNumber, input.CheckpointType,
		[]byte(input.StateSnapshot), stateHash, input.CurrentTurn, input.CurrentStep,
		input.LastEventSequence, invocationsJSON, messagesJSON, []byte(budget), []byte(contextRef),
	).Scan(&createdAt)
	if err != nil { return AgentCheckpoint{}, fmt.Errorf("persist immutable Agent checkpoint: %w", err) }
	if err := appendRuntimeEvent(ctx, tx, input.ProjectID, engagementID, input.TaskID,
		"AGENT_CHECKPOINT_SAVED", "Agent Runtime 保存了一个不可变恢复检查点。",
		map[string]any{"checkpoint_id": checkpointID, "checkpoint_number": checkpointNumber,
			"checkpoint_type": input.CheckpointType, "state_hash": stateHash}); err != nil {
		return AgentCheckpoint{}, err
	}
	if sourceControlTurnID != "" {
		if err := appendControlTurnEventInTx(ctx, tx, sourceControlTurnID,
			"AGENT_CHECKPOINT_SAVED", map[string]any{
				"checkpoint_id": checkpointID,
				"checkpoint_number": checkpointNumber,
				"checkpoint_type": input.CheckpointType,
				"agent_run_id": input.AgentRunID,
				"state_hash": stateHash,
			}); err != nil {
			return AgentCheckpoint{}, fmt.Errorf("publish Agent checkpoint to Console: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil { return AgentCheckpoint{}, fmt.Errorf("commit Agent checkpoint: %w", err) }
	return AgentCheckpoint{
		ID: checkpointID, ProjectID: input.ProjectID, RuntimeRunID: input.RuntimeRunID,
		TaskID: input.TaskID, AgentRunID: input.AgentRunID, CheckpointNumber: checkpointNumber,
		CheckpointType: input.CheckpointType, StateSnapshot: append(json.RawMessage(nil), canonicalState...),
		StateHash: stateHash, CurrentTurn: input.CurrentTurn, CurrentStep: input.CurrentStep,
		LastEventSequence: input.LastEventSequence, PendingInvocationRefs: input.PendingInvocationRefs,
		PendingMessageIDs: input.PendingMessageIDs, BudgetSnapshot: append(json.RawMessage(nil), budget...),
		ContextReference: append(json.RawMessage(nil), contextRef...),
		CreatedAt: createdAt.UTC().Format(time.RFC3339Nano),
	}, nil
}

// LatestAgentCheckpoint retrieves and verifies the newest checkpoint for one Agent.
func (r *PostgresRepository) LatestAgentCheckpoint(ctx context.Context, projectID, runtimeRunID, agentRunID string) (AgentCheckpoint, error) {
	if projectID == "" || runtimeRunID == "" || agentRunID == "" { return AgentCheckpoint{}, ErrAgentCheckpointInvalid }
	var item AgentCheckpoint
	var state, invocations, messages, budget, contextRef []byte
	var createdAt time.Time
	err := r.pool.QueryRow(ctx, `
		SELECT id::text,project_id::text,runtime_run_id::text,task_id::text,
		       agent_run_id::text,checkpoint_number,checkpoint_type,state_snapshot,
		       state_hash,current_turn,current_step,last_event_sequence,
		       pending_invocation_refs,pending_message_ids,budget_snapshot,
		       context_reference,created_at
		FROM agent_checkpoints
		WHERE project_id=$1 AND runtime_run_id=$2 AND agent_run_id=$3
		ORDER BY checkpoint_number DESC
		LIMIT 1
	`, projectID, runtimeRunID, agentRunID).Scan(
		&item.ID,&item.ProjectID,&item.RuntimeRunID,&item.TaskID,&item.AgentRunID,
		&item.CheckpointNumber,&item.CheckpointType,&state,&item.StateHash,
		&item.CurrentTurn,&item.CurrentStep,&item.LastEventSequence,
		&invocations,&messages,&budget,&contextRef,&createdAt,
	)
	if errors.Is(err, pgx.ErrNoRows) { return AgentCheckpoint{}, ErrTaskNotFound }
	if err != nil { return AgentCheckpoint{}, fmt.Errorf("load latest Agent checkpoint: %w", err) }
	sum := sha256.Sum256(state)
	if hex.EncodeToString(sum[:]) != item.StateHash { return AgentCheckpoint{}, ErrAgentCheckpointInvalid }
	item.StateSnapshot = append(json.RawMessage(nil), state...)
	if err := json.Unmarshal(invocations, &item.PendingInvocationRefs); err != nil { return AgentCheckpoint{}, ErrAgentCheckpointInvalid }
	if err := json.Unmarshal(messages, &item.PendingMessageIDs); err != nil { return AgentCheckpoint{}, ErrAgentCheckpointInvalid }
	item.BudgetSnapshot = append(json.RawMessage(nil), budget...)
	item.ContextReference = append(json.RawMessage(nil), contextRef...)
	item.CreatedAt = createdAt.UTC().Format(time.RFC3339Nano)
	return item, nil
}

func txCanonicalAgentState(ctx context.Context, pool interface{ QueryRow(context.Context, string, ...any) pgx.Row }, state json.RawMessage, output *string) error {
	if err := pool.QueryRow(ctx, `SELECT $1::jsonb::text`, []byte(state)).Scan(output); err != nil {
		return fmt.Errorf("canonicalize Agent checkpoint JSON: %w", err)
	}
	return nil
}
