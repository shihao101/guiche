package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// GetRunExecutionSnapshot returns the persisted execution graph for one Run.
// The caller must authorize access to the Run before invoking this read model.
func (r *PostgresRepository) GetRunExecutionSnapshot(ctx context.Context, projectID, runID string) (RuntimeExecutionSnapshot, error) {
	if projectID == "" || runID == "" {
		return RuntimeExecutionSnapshot{}, ErrRunNotFound
	}
	var exists bool
	if err := r.pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM runtime_runs WHERE id=$1 AND project_id=$2)
	`, runID, projectID).Scan(&exists); err != nil {
		return RuntimeExecutionSnapshot{}, fmt.Errorf("verify Runtime Run execution scope: %w", err)
	}
	if !exists {
		return RuntimeExecutionSnapshot{}, ErrRunNotFound
	}
	result := RuntimeExecutionSnapshot{
		RunID: runID,
		PlanRevisions: make([]RuntimePlanRevisionSnapshot, 0),
		Tasks: make([]RuntimeTaskSnapshot, 0),
		Agents: make([]RuntimeAgentSnapshot, 0),
		Delegations: make([]RuntimeDelegationSnapshot, 0),
		Messages: make([]RuntimeAgentMessageSnapshot, 0),
	}

	planRows, err := r.pool.Query(ctx, `
		SELECT id::text, revision_number,
		       COALESCE(plan->>'plan_title',''),
		       COALESCE(plan->>'objective',''),
		       COALESCE(plan->>'reasoning_summary',''),
		       change_reason, validation_status, created_at
		FROM plan_revisions
		WHERE runtime_run_id=$1 AND project_id=$2
		ORDER BY revision_number
	`, runID, projectID)
	if err != nil { return result, fmt.Errorf("list Runtime Run plan revisions: %w", err) }
	for planRows.Next() {
		var item RuntimePlanRevisionSnapshot
		if err := planRows.Scan(&item.ID,&item.RevisionNumber,&item.PlanTitle,&item.Objective,
			&item.ReasoningSummary,&item.ChangeReason,&item.ValidationStatus,&item.CreatedAt); err != nil {
			planRows.Close()
			return result, fmt.Errorf("scan Runtime Run plan revision: %w", err)
		}
		result.PlanRevisions = append(result.PlanRevisions,item)
	}
	if err := planRows.Err(); err != nil { planRows.Close(); return result, fmt.Errorf("iterate Runtime Run plan revisions: %w",err) }
	planRows.Close()

	taskRows, err := r.pool.Query(ctx, `
		SELECT task.id::text, COALESCE(task.plan_revision_id::text,''), task.title,
		       task.description, COALESCE(task.domain,''), task.status, task.priority,
		       COALESCE(task.suggested_agent_role,''), task.target_refs,
		       task.required_capabilities, task.completion_criteria,
		       task.attempt_count, task.created_at,
		       (SELECT COUNT(*)::int FROM agent_runs agent
		        WHERE agent.task_id=task.id AND agent.project_id=task.project_id
		          AND agent.runtime_run_id=task.runtime_run_id)
		FROM tasks task
		WHERE task.runtime_run_id=$1 AND task.project_id=$2
		ORDER BY task.priority DESC, task.created_at, task.id
		LIMIT 500
	`, runID, projectID)
	if err != nil { return result, fmt.Errorf("list Runtime Run tasks: %w", err) }
	for taskRows.Next() {
		var item RuntimeTaskSnapshot
		var targets, capabilities, criteria []byte
		if err := taskRows.Scan(&item.ID,&item.PlanRevisionID,&item.Title,&item.Description,
			&item.Domain,&item.Status,&item.Priority,&item.AgentRole,&targets,&capabilities,
			&criteria,&item.AttemptCount,&item.CreatedAt,&item.AgentExecutionCount); err != nil {
			taskRows.Close()
			return result, fmt.Errorf("scan Runtime Run task: %w",err)
		}
		if err := json.Unmarshal(targets,&item.TargetRefs); err != nil { taskRows.Close(); return result, fmt.Errorf("decode task targets: %w",err) }
		if err := json.Unmarshal(capabilities,&item.RequiredCapabilities); err != nil { taskRows.Close(); return result, fmt.Errorf("decode task capabilities: %w",err) }
		if err := json.Unmarshal(criteria,&item.CompletionCriteria); err != nil { taskRows.Close(); return result, fmt.Errorf("decode task completion criteria: %w",err) }
		if item.TargetRefs == nil { item.TargetRefs = []string{} }
		if item.RequiredCapabilities == nil { item.RequiredCapabilities = []string{} }
		if item.CompletionCriteria == nil { item.CompletionCriteria = []string{} }
		result.Tasks = append(result.Tasks,item)
	}
	if err := taskRows.Err(); err != nil { taskRows.Close(); return result, fmt.Errorf("iterate Runtime Run tasks: %w",err) }
	taskRows.Close()

	agentRows, err := r.pool.Query(ctx, `
		SELECT agent.id::text, agent.task_id::text, task.title, profile.name,
		       agent.status, COALESCE(agent.parent_agent_run_id::text,''),
		       COALESCE(agent.resumes_agent_run_id::text,''), agent.output_summary,
		       COALESCE(agent.error_code,''), COALESCE(agent.error_summary,''),
		       agent.started_at, agent.completed_at, agent.created_at,
		       checkpoint.id::text, checkpoint.checkpoint_number,
		       checkpoint.checkpoint_type, checkpoint.state_hash,
		       checkpoint.current_turn, checkpoint.current_step, checkpoint.created_at
		FROM agent_runs agent
		JOIN tasks task ON task.id=agent.task_id AND task.project_id=agent.project_id
		JOIN agent_profiles profile ON profile.id=agent.agent_profile_id
		LEFT JOIN LATERAL (
			SELECT id, checkpoint_number, checkpoint_type, state_hash,
			       current_turn, current_step, created_at
			FROM agent_checkpoints
			WHERE agent_run_id=agent.id AND project_id=agent.project_id
			  AND runtime_run_id=agent.runtime_run_id
			ORDER BY checkpoint_number DESC LIMIT 1
		) checkpoint ON TRUE
		WHERE agent.runtime_run_id=$1 AND agent.project_id=$2
		ORDER BY agent.created_at, agent.id
		LIMIT 500
	`, runID, projectID)
	if err != nil { return result, fmt.Errorf("list Runtime Run Agent executions: %w",err) }
	for agentRows.Next() {
		var item RuntimeAgentSnapshot
		var output []byte
		var checkpointID, checkpointType, checkpointHash *string
		var checkpointNumber *int64
		var checkpointTurn, checkpointStep *int
		var checkpointCreatedAt *time.Time
		if err := agentRows.Scan(&item.ID,&item.TaskID,&item.TaskTitle,&item.ProfileName,
			&item.Status,&item.ParentAgentRunID,&item.ResumesAgentRunID,&output,
			&item.ErrorCode,&item.ErrorSummary,&item.StartedAt,&item.CompletedAt,&item.CreatedAt,
			&checkpointID,&checkpointNumber,&checkpointType,&checkpointHash,
			&checkpointTurn,&checkpointStep,&checkpointCreatedAt); err != nil {
			agentRows.Close()
			return result, fmt.Errorf("scan Runtime Run Agent execution: %w",err)
		}
		if err := json.Unmarshal(output,&item.OutputSummary); err != nil { agentRows.Close(); return result, fmt.Errorf("decode Agent output summary: %w",err) }
		if item.OutputSummary == nil { item.OutputSummary = map[string]any{} }
		item.Steps = make([]RuntimeAgentStepSnapshot,0)
		stepRows, err := r.pool.Query(ctx, `
			SELECT step_number, step_type, status, COALESCE(tool_run_id::text,''),
			       COALESCE(model_invocation_id::text,''), COALESCE(error_code,''),
			       started_at, completed_at
			FROM agent_execution_steps
			WHERE agent_run_id=$1 AND project_id=$2
			ORDER BY step_number LIMIT 200
		`, item.ID, projectID)
		if err != nil { agentRows.Close(); return result, fmt.Errorf("list Agent execution steps: %w",err) }
		for stepRows.Next() {
			var step RuntimeAgentStepSnapshot
			if err := stepRows.Scan(&step.StepNumber,&step.StepType,&step.Status,
				&step.ToolRunID,&step.ModelInvocationID,&step.ErrorCode,
				&step.StartedAt,&step.CompletedAt); err != nil {
				stepRows.Close(); agentRows.Close()
				return result, fmt.Errorf("scan Agent execution step: %w",err)
			}
			item.Steps = append(item.Steps,step)
		}
		if err := stepRows.Err(); err != nil { stepRows.Close(); agentRows.Close(); return result, fmt.Errorf("iterate Agent execution steps: %w",err) }
		stepRows.Close()
		if checkpointID != nil && checkpointNumber != nil && checkpointType != nil &&
			checkpointHash != nil && checkpointTurn != nil && checkpointStep != nil && checkpointCreatedAt != nil {
			item.LatestCheckpoint = &RuntimeCheckpointSnapshot{
				ID: *checkpointID, CheckpointNumber: *checkpointNumber, CheckpointType: *checkpointType,
				StateHash: *checkpointHash, CurrentTurn: *checkpointTurn, CurrentStep: *checkpointStep,
				CreatedAt: *checkpointCreatedAt,
			}
		}
		result.Agents = append(result.Agents,item)
	}
	if err := agentRows.Err(); err != nil { agentRows.Close(); return result, fmt.Errorf("iterate Runtime Run Agent executions: %w",err) }
	agentRows.Close()

	delegationRows, err := r.pool.Query(ctx, `
		SELECT id::text, parent_agent_run_id::text, COALESCE(child_agent_run_id::text,''),
		       parent_task_id::text, COALESCE(child_task_id::text,''), child_role,
		       depth, status, objective, result_summary, created_at, completed_at
		FROM agent_delegations
		WHERE runtime_run_id=$1 AND project_id=$2
		ORDER BY created_at, id
		LIMIT 500
	`, runID, projectID)
	if err != nil { return result, fmt.Errorf("list Runtime Run Agent delegations: %w",err) }
	for delegationRows.Next() {
		var item RuntimeDelegationSnapshot
		var summary []byte
		if err := delegationRows.Scan(&item.ID,&item.ParentAgentRunID,&item.ChildAgentRunID,
			&item.ParentTaskID,&item.ChildTaskID,&item.ChildRole,&item.Depth,&item.Status,
			&item.Objective,&summary,&item.CreatedAt,&item.CompletedAt); err != nil {
			delegationRows.Close()
			return result, fmt.Errorf("scan Runtime Run Agent delegation: %w",err)
		}
		if err := json.Unmarshal(summary,&item.ResultSummary); err != nil { delegationRows.Close(); return result, fmt.Errorf("decode Agent delegation result: %w",err) }
		if item.ResultSummary == nil { item.ResultSummary = map[string]any{} }
		result.Delegations = append(result.Delegations,item)
	}
	if err := delegationRows.Err(); err != nil { delegationRows.Close(); return result, fmt.Errorf("iterate Runtime Run Agent delegations: %w",err) }
	delegationRows.Close()

	messageRows, err := r.pool.Query(ctx, `
		SELECT message.id::text, message.sender_agent_run_id::text, sender_profile.name,
		       message.receiver_agent_run_id::text, receiver_profile.name,
		       COALESCE(message.delegation_id::text,''), message.message_type,
		       message.correlation_id::text, message.content_schema, message.content,
		       message.trust_classification, message.status, message.attempts,
		       message.created_at, message.acknowledged_at,
		       COALESCE(message.last_error_code,''), COALESCE(message.last_error_summary,'')
		FROM agent_messages message
		JOIN agent_runs sender ON sender.id=message.sender_agent_run_id
		  AND sender.project_id=message.project_id AND sender.runtime_run_id=message.runtime_run_id
		JOIN agent_profiles sender_profile ON sender_profile.id=sender.agent_profile_id
		JOIN agent_runs receiver ON receiver.id=message.receiver_agent_run_id
		  AND receiver.project_id=message.project_id AND receiver.runtime_run_id=message.runtime_run_id
		JOIN agent_profiles receiver_profile ON receiver_profile.id=receiver.agent_profile_id
		WHERE message.runtime_run_id=$1 AND message.project_id=$2
		ORDER BY message.created_at, message.id
		LIMIT 500
	`, runID, projectID)
	if err != nil { return result, fmt.Errorf("list Runtime Run Agent messages: %w", err) }
	for messageRows.Next() {
		var item RuntimeAgentMessageSnapshot
		var content, trust []byte
		if err := messageRows.Scan(&item.ID, &item.SenderAgentRunID, &item.SenderProfileName,
			&item.ReceiverAgentRunID, &item.ReceiverProfileName, &item.DelegationID,
			&item.MessageType, &item.CorrelationID, &item.ContentSchema, &content,
			&trust, &item.Status, &item.Attempts, &item.CreatedAt, &item.AcknowledgedAt,
			&item.LastErrorCode, &item.LastErrorSummary); err != nil {
			messageRows.Close()
			return result, fmt.Errorf("scan Runtime Run Agent message: %w", err)
		}
		if err := json.Unmarshal(content, &item.Content); err != nil {
			messageRows.Close()
			return result, fmt.Errorf("decode Runtime Run Agent message content: %w", err)
		}
		if err := json.Unmarshal(trust, &item.TrustClassification); err != nil {
			messageRows.Close()
			return result, fmt.Errorf("decode Runtime Run Agent message trust classification: %w", err)
		}
		if item.Content == nil { item.Content = map[string]any{} }
		if item.TrustClassification == nil { item.TrustClassification = map[string]any{} }
		result.Messages = append(result.Messages, item)
	}
	if err := messageRows.Err(); err != nil {
		messageRows.Close()
		return result, fmt.Errorf("iterate Runtime Run Agent messages: %w", err)
	}
	messageRows.Close()

	return result,nil
}

