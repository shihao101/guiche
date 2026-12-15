package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/shihao101/guiche/internal/identity"
)

type agentDelegationRuntimeRepository interface {
	ProposeAgentDelegation(context.Context, AgentDelegationProposal) (AgentDelegation, error)
	AcceptAgentDelegation(context.Context, string, string, string) (AgentDelegation, error)
	RejectAgentDelegation(context.Context, string, string, string, string) error
	ListAgentDelegationsForParent(context.Context, string, string, string) ([]AgentDelegation, error)
}

type agentCheckpointRuntimeRepository interface {
	SaveAgentCheckpoint(context.Context, AgentCheckpointInput) (AgentCheckpoint, error)
}

func (w *AgentTaskWorker) createAgentDelegations(
	ctx context.Context,
	lease TaskLease,
	task AgentTaskContext,
	requests []agentDelegationCall,
) ([]string, []string) {
	repository, ok := w.repository.(agentDelegationRuntimeRepository)
	if !ok {
		return nil, []string{"Agent delegation repository is unavailable; the proposed specialist handoff was not executed."}
	}
	ids := make([]string, 0, len(requests))
	blocked := make([]string, 0)
	for _, request := range requests {
		proposal := AgentDelegationProposal{
			ProjectID: task.Run.ProjectID, RuntimeRunID: task.Run.ID,
			ParentAgentRunID: lease.AgentRunID, ParentTaskID: lease.TaskID,
			ChildRole: request.ChildRole, Objective: request.Objective,
			RequiredCapabilities: request.RequiredCapabilities, TargetRefs: request.TargetRefs,
			DependencyTaskIDs: request.DependencyTaskIDs, ContextReferences: request.ContextReferences,
			ExpectedOutput: request.ExpectedOutput, ProposedBudget: request.ProposedBudget,
			CompletionCriteria: request.CompletionCriteria,
		}
		delegation, err := repository.ProposeAgentDelegation(ctx, proposal)
		if err != nil {
			blocked = appendUnique(blocked, "Specialist delegation rejected: "+safeSummary(err.Error()))
			continue
		}
		delegation, err = repository.AcceptAgentDelegation(ctx, task.Run.ProjectID, task.Run.ID, delegation.ID)
		if err != nil {
			_ = repository.RejectAgentDelegation(ctx, task.Run.ProjectID, task.Run.ID, delegation.ID, safeSummary(err.Error()))
			blocked = appendUnique(blocked, "Specialist delegation could not be materialized: "+safeSummary(err.Error()))
			continue
		}
		ids = appendUnique(ids, delegation.ID)
	}
	return ids, blocked
}

func (w *AgentTaskWorker) waitForAgentDelegations(
	ctx context.Context,
	lease TaskLease,
	task AgentTaskContext,
	delegationIDs []string,
	toolResults *[]agentToolResult,
	blocked *[]string,
) error {
	repository, ok := w.repository.(agentDelegationRuntimeRepository)
	if !ok {
		return ErrAgentCollaborationInvalid
	}
	wanted := make(map[string]struct{}, len(delegationIDs))
	for _, id := range delegationIDs { wanted[id] = struct{}{} }
	for {
		items, err := repository.ListAgentDelegationsForParent(ctx, task.Run.ProjectID, task.Run.ID, lease.AgentRunID)
		if err != nil { return fmt.Errorf("read specialist delegation status: %w", err) }
		found := make(map[string]AgentDelegation, len(items))
		pending := false
		for _, item := range items {
			if _, ok := wanted[item.ID]; !ok { continue }
			found[item.ID] = item
			switch item.Status {
			case "COMPLETED", "FAILED", "BLOCKED", "CANCELLED", "REJECTED":
			default:
				pending = true
			}
		}
		if len(found) == len(wanted) && !pending {
			for _, id := range delegationIDs {
				item := found[id]
				output, _ := json.Marshal(item.ResultSummary)
				if item.Status == "COMPLETED" {
					*toolResults = append(*toolResults, agentToolResult{
						CapabilityKey: "AGENT_DELEGATION", TargetRefs: item.TargetRefs,
						Status: "COMPLETED", Output: output,
					})
				} else {
					reason := fmt.Sprintf("Delegated Agent %s finished with status %s.", item.ChildRole, item.Status)
					if item.ResultSummary != nil {
						if summary, ok := item.ResultSummary["summary"].(string); ok && summary != "" {
							reason += " " + safeSummary(summary)
						}
					}
					*blocked = appendUnique(*blocked, reason)
					*toolResults = append(*toolResults, agentToolResult{
						CapabilityKey: "AGENT_DELEGATION", TargetRefs: item.TargetRefs,
						Status: "BLOCKED", BlockedReason: reason, Output: output,
					})
				}
			}
			return nil
		}
		if err := ctx.Err(); err != nil { return err }

		// A worker may be running with a single Agent consumer. Process a queued
		// child inline when possible; otherwise yield briefly for another worker.
		worked, childErr := w.RunOnce(ctx)
		if childErr != nil && !errors.Is(childErr, context.Canceled) {
			w.logger.WarnContext(ctx, "delegated child execution returned an error",
				"parent_task_id", lease.TaskID, "error", childErr)
		}
		if worked { continue }
		timer := time.NewTimer(250 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (w *AgentTaskWorker) saveAgentCheckpoint(
	ctx context.Context,
	lease TaskLease,
	task AgentTaskContext,
	checkpointType string,
	decisionRound int,
	toolResults []agentToolResult,
	toolRunIDs, evidenceIDs, pendingDelegationIDs []string,
) error {
	repository, ok := w.repository.(agentCheckpointRuntimeRepository)
	if !ok { return nil }
	state := map[string]any{
		"decision_round": decisionRound,
		"tool_results": toolResults,
		"tool_run_ids": toolRunIDs,
		"evidence_ids": evidenceIDs,
		"pending_delegation_ids": pendingDelegationIDs,
		"agent_run_id": lease.AgentRunID,
		"task_id": lease.TaskID,
	}
	stateJSON, err := json.Marshal(state)
	if err != nil { return err }
	budgetJSON, err := json.Marshal(task.AgentBudget)
	if err != nil { return err }
	contextJSON, err := json.Marshal(map[string]any{
		"runtime_run_id": task.Run.ID,
		"project_id": task.Run.ProjectID,
		"task_id": task.Task.ID,
		"agent_profile_id": task.AgentProfileID,
		"target_refs": task.Task.TargetRefs,
	})
	if err != nil { return err }
	_, err = repository.SaveAgentCheckpoint(ctx, AgentCheckpointInput{
		ProjectID: task.Run.ProjectID, RuntimeRunID: task.Run.ID,
		TaskID: lease.TaskID, AgentRunID: lease.AgentRunID,
		CheckpointType: checkpointType, StateSnapshot: stateJSON,
		CurrentTurn: decisionRound, CurrentStep: len(toolResults),
		LastEventSequence: 0, PendingInvocationRefs: []string{},
		PendingMessageIDs: []string{}, BudgetSnapshot: budgetJSON,
		ContextReference: contextJSON,
	})
	if err != nil {
		return fmt.Errorf("save Agent checkpoint: %w", err)
	}
	return nil
}

func newAgentCorrelationID() (string, error) {
	return identity.NewUUID()
}
