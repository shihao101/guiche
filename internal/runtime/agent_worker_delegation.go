package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shihao101/guiche/internal/identity"
)

type agentDelegationCancellationRepository interface {
	CancelAgentDelegation(context.Context, string, string, string, string) error
	ListAgentDelegationsForParent(context.Context, string, string, string) ([]AgentDelegation, error)
}

type agentDelegationRuntimeRepository interface {
	ProposeAgentDelegation(context.Context, AgentDelegationProposal) (AgentDelegation, error)
	AcceptAgentDelegation(context.Context, string, string, string) (AgentDelegation, error)
	RejectAgentDelegation(context.Context, string, string, string, string) error
	CancelAgentDelegation(context.Context, string, string, string, string) error
	ListAgentDelegationsForParent(context.Context, string, string, string) ([]AgentDelegation, error)
	ListRelatedAgentRuns(context.Context, string, string, string) ([]AgentRelatedRun, error)
	ListAgentRunResumeLineage(context.Context, string, string, string) ([]string, error)
	SendAgentMessage(context.Context, AgentMessageInput) (AgentMessage, error)
	ReceiveAgentMessages(context.Context, string, string, string, string, int) ([]AgentMessage, error)
	AcknowledgeAgentMessage(context.Context, string, string, string, string, string, int64) error
	ExtendAgentMessageLease(context.Context, string, string, string, string, string, int64) error
	NackAgentMessage(context.Context, string, string, string, string, string, int64, string, string) error
}

type agentCheckpointState struct {
	DecisionRound int `json:"decision_round"`
	ToolResults []agentToolResult `json:"tool_results"`
	ToolRunIDs []string `json:"tool_run_ids"`
	EvidenceIDs []string `json:"evidence_ids"`
	PendingDelegationIDs []string `json:"pending_delegation_ids"`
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
	maxDepth := int(task.Run.BudgetPolicy["AGENT_DEPTH"])
	// A zero configured depth budget intentionally disables nested delegation traversal.
	orderedWanted := expandAgentDelegationTree(delegationIDs, nil, maxDepth)
	for {
		items, err := repository.ListAgentDelegationsForParent(ctx, task.Run.ProjectID, task.Run.ID, lease.AgentRunID)
		if err != nil {
			return fmt.Errorf("read specialist delegation status: %w", err)
		}
		orderedWanted = expandAgentDelegationTree(orderedWanted, items, maxDepth)
		wanted := make(map[string]struct{}, len(orderedWanted))
		for _, id := range orderedWanted {
			wanted[id] = struct{}{}
		}
		found := make(map[string]AgentDelegation, len(items))
		pending := false
		for _, item := range items {
			if _, ok := wanted[item.ID]; !ok {
				continue
			}
			found[item.ID] = item
			switch item.Status {
			case "COMPLETED", "FAILED", "BLOCKED", "CANCELLED", "REJECTED":
			default:
				pending = true
			}
		}
		// A requested delegation must remain visible under its parent Agent.
		// Waiting for an ID that no longer exists cannot make progress and would
		// otherwise occupy a worker until the Task timeout.
		if missing := missingAgentDelegationIDs(orderedWanted, found); len(missing) > 0 {
			return fmt.Errorf("requested Agent delegations are missing from parent state: %s", strings.Join(missing, ","))
		}
		if len(found) == len(wanted) && !pending {
			for _, id := range orderedWanted {
				appendDelegationResult(toolResults, blocked, found[id])
			}
			return nil
		}
		if err := ctx.Err(); err != nil {
			w.cancelDelegatedAgentsAfterParentCancellation(repository, task, delegationIDs)
			return err
		}

		// A worker may be running with a single Agent consumer. Process a queued
		// child inline when possible; otherwise yield briefly for another worker.
		worked, childErr := w.RunOnce(ctx)
		if childErr != nil && !errors.Is(childErr, context.Canceled) {
			w.logger.WarnContext(ctx, "delegated child execution returned an error",
				"parent_task_id", lease.TaskID, "error", childErr)
		}
		if worked {
			continue
		}
		timer := time.NewTimer(250 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			w.cancelDelegatedAgentsAfterParentCancellation(repository, task, delegationIDs)
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (w *AgentTaskWorker) cancelDelegatedAgentsAfterParentCancellation(
	repository agentDelegationCancellationRepository,
	task AgentTaskContext,
	delegationIDs []string,
) {
	// The task context is already cancelled; use one independent deadline for
	// the complete fan-out so shutdown latency stays bounded regardless of the
	// number of delegated specialists.
	cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cleanupCancel()
	cancelReason := "Parent Agent execution was cancelled before delegated work completed."
	cancelOne := func(delegationID string) {
		if err := cleanupCtx.Err(); err != nil {
			return
		}
		if cancelErr := repository.CancelAgentDelegation(cleanupCtx, task.Run.ProjectID, task.Run.ID, delegationID, cancelReason);
			cancelErr != nil && !errors.Is(cancelErr, ErrAgentMessageUnavailable) {
			w.logger.Error("failed to cancel delegated Agent after parent cancellation",
				"delegation_id", delegationID, "error", cancelErr)
		}
	}
	for _, delegationID := range appendUnique(nil, delegationIDs...) {
		cancelOne(delegationID)
	}
	// A nested proposal may have been committing while the first cancellation
	// sweep was collecting descendants. Re-read the authoritative recursive
	// tree after the parent Agent is stopped and cancel any late descendants.
	maxDepth := int(task.Run.BudgetPolicy["AGENT_DEPTH"])
	// A zero configured depth budget intentionally disables nested delegation traversal.
	for sweep := 0; sweep <= maxDepth; sweep++ {
		if err := cleanupCtx.Err(); err != nil {
			w.logger.Warn("stopped delegated Agent cancellation after cleanup deadline",
				"sweep", sweep, "error", err)
			return
		}
		items, err := repository.ListAgentDelegationsForParent(cleanupCtx, task.Run.ProjectID, task.Run.ID, task.AgentRunID)
		if err != nil {
			w.logger.Error("failed to re-read delegated Agent tree after cancellation",
				"parent_agent_run_id", task.AgentRunID, "error", err)
			return
		}
		activeIDs := make([]string, 0)
		for _, item := range items {
			switch item.Status {
			case "COMPLETED", "FAILED", "BLOCKED", "CANCELLED", "REJECTED":
			default:
				activeIDs = appendUnique(activeIDs, item.ID)
			}
		}
		if len(activeIDs) == 0 {
			return
		}
		for _, delegationID := range activeIDs {
			cancelOne(delegationID)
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
		WorkerID: lease.WorkerID, LeaseToken: lease.Token, LeaseGeneration: lease.Generation,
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

func (w *AgentTaskWorker) receiveAgentMessages(ctx context.Context, lease TaskLease, task AgentTaskContext) ([]AgentMessage, error) {
	repository, ok := w.repository.(agentDelegationRuntimeRepository)
	if !ok { return nil, nil }
	lineage, err := repository.ListAgentRunResumeLineage(ctx, task.Run.ProjectID, task.Run.ID, lease.AgentRunID)
	if err != nil { return nil, err }
	messages := make([]AgentMessage,0)
	seen := make(map[string]struct{})
	for _, receiverAgentRunID := range lineage {
		items, receiveErr := repository.ReceiveAgentMessages(ctx, task.Run.ProjectID, task.Run.ID, receiverAgentRunID, lease.WorkerID, 20)
		if receiveErr != nil {
			// Earlier lineage inboxes may already have been leased. Release those
			// claims before returning so a partial read does not delay redelivery.
			w.nackAgentMessagesWithTimeout(lease, task, messages, "AGENT_INBOX_PARTIAL_READ_FAILED", receiveErr.Error())
			return messages, receiveErr
		}
		for _, message := range items {
			if _, exists := seen[message.ID]; exists { continue }
			seen[message.ID]=struct{}{}
			messages=append(messages,message)
		}
	}
	return messages,nil
}

func (w *AgentTaskWorker) startAgentMessageLeaseRenewal(ctx context.Context, lease TaskLease, task AgentTaskContext, messages []AgentMessage) context.CancelFunc {
	if len(messages) == 0 {
		return func() {}
	}
	renewalCtx, cancel := context.WithCancel(ctx)
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-renewalCtx.Done():
				return
			case <-ticker.C:
				repository, ok := w.repository.(agentDelegationRuntimeRepository)
				if !ok {
					return
				}
				for _, message := range messages {
					if err := repository.ExtendAgentMessageLease(renewalCtx, task.Run.ProjectID, task.Run.ID,
						message.ReceiverAgentRunID, message.ID, lease.WorkerID, message.LeaseGeneration); err != nil &&
						!errors.Is(err, ErrAgentMessageUnavailable) && renewalCtx.Err() == nil {
						w.logger.WarnContext(renewalCtx, "failed to renew Agent inbox message lease",
							"message_id", message.ID, "error", err)
					}
				}
			}
		}
	}()
	return cancel
}

func (w *AgentTaskWorker) nackAgentMessagesWithTimeout(lease TaskLease, task AgentTaskContext, messages []AgentMessage, code, summary string) {
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	w.nackAgentMessages(cleanupCtx, lease, task, messages, code, summary)
}

func (w *AgentTaskWorker) nackAgentMessages(ctx context.Context, lease TaskLease, task AgentTaskContext, messages []AgentMessage, code, summary string) {
	repository, ok := w.repository.(agentDelegationRuntimeRepository)
	if !ok { return }
	for _, message := range messages {
		if err := repository.NackAgentMessage(ctx, task.Run.ProjectID, task.Run.ID, message.ReceiverAgentRunID, message.ID, lease.WorkerID, message.LeaseGeneration, code, safeSummary(summary)); err != nil &&
			!errors.Is(err, ErrAgentMessageUnavailable) {
			w.logger.WarnContext(ctx, "failed to schedule Agent message retry", "message_id", message.ID, "error", err)
		}
	}
}

func (w *AgentTaskWorker) acknowledgeAgentMessages(ctx context.Context, lease TaskLease, task AgentTaskContext, messages []AgentMessage) []string {
	repository, ok := w.repository.(agentDelegationRuntimeRepository)
	if !ok { return nil }
	blocked := make([]string,0)
	for _, message := range messages {
		if err := repository.AcknowledgeAgentMessage(ctx, task.Run.ProjectID, task.Run.ID,
			message.ReceiverAgentRunID, message.ID, lease.WorkerID, message.LeaseGeneration); err != nil {
			blocked = appendUnique(blocked, "An incoming Agent message could not be acknowledged; it may be redelivered: "+safeSummary(err.Error()))
		}
	}
	return blocked
}

func (w *AgentTaskWorker) sendAgentMessages(ctx context.Context, lease TaskLease, task AgentTaskContext, calls []agentMessageCall) []string {
	repository, ok := w.repository.(agentDelegationRuntimeRepository)
	if !ok && len(calls) > 0 {
		return []string{"Agent messaging repository is unavailable; proposed messages were not sent."}
	}
	if len(calls) == 0 { return nil }
	blocked := make([]string,0)
	allowed := make(map[string]struct{},len(task.RelatedAgentRuns))
	for _, related := range task.RelatedAgentRuns { allowed[related.AgentRunID]=struct{}{} }
	for _, call := range calls {
		if _, ok := allowed[call.ReceiverAgentRunID]; !ok {
			blocked = appendUnique(blocked,"Agent message recipient is not a related Agent Execution.")
			continue
		}
		content, err := json.Marshal(call.Content)
		if err != nil {
			blocked = appendUnique(blocked,"Agent message content could not be encoded.")
			continue
		}
		trust := call.TrustClassification
		if trust == nil {
			trust = map[string]any{"claims":"UNVERIFIED","evidence_references":"REFERENCE_ONLY"}
		}
		trustJSON, err := json.Marshal(trust)
		if err != nil {
			blocked = appendUnique(blocked,"Agent message trust classification could not be encoded.")
			continue
		}
		correlationID := call.CorrelationID
		if !validAgentUUID(correlationID) {
			correlationID, err = identity.NewUUID()
			if err != nil { blocked = appendUnique(blocked,"Agent message correlation ID could not be created."); continue }
		}
		if call.DelegationID != "" && !validAgentUUID(call.DelegationID) {
			blocked = appendUnique(blocked,"Agent message delegation reference is not a valid identifier.")
			continue
		}
		contentSchema := call.ContentSchema
		if contentSchema == "" { contentSchema = "agent_message_v1" }
		idempotencyKey := call.IdempotencyKey
		if idempotencyKey == "" {
			idempotencyKey = agentMessageIdempotencyKey(
				lease.AgentRunID, call.ReceiverAgentRunID, call.DelegationID,
				call.MessageType, contentSchema, content, trustJSON,
			)
		}
		input := AgentMessageInput{
			ProjectID: task.Run.ProjectID, RuntimeRunID: task.Run.ID,
			SenderAgentRunID: lease.AgentRunID, ReceiverAgentRunID: call.ReceiverAgentRunID,
			DelegationID: call.DelegationID, MessageType: call.MessageType,
			CorrelationID: correlationID, ContentSchema: contentSchema,
			Content: content, TrustClassification: trustJSON,
			IdempotencyKey: idempotencyKey, ExpiresInSeconds: call.ExpiresInSeconds,
		}
		if err := validateAgentMessageInput(input); err != nil {
			blocked = appendUnique(blocked,"Agent message was rejected by the message contract: "+safeSummary(err.Error()))
			continue
		}
		if _, err := repository.SendAgentMessage(ctx,input); err != nil {
			blocked = appendUnique(blocked,"Agent message could not be persisted: "+safeSummary(err.Error()))
		}
	}
	return blocked
}


func agentMessageIdempotencyKey(senderAgentRunID, receiverAgentRunID, delegationID string, messageType AgentMessageType, contentSchema string, content, trustClassification []byte) string {
	// Match the persisted same-payload contract. Identical message bodies with
	// a different delegation, schema or trust classification are distinct.
	sum := sha256.Sum256([]byte(strings.Join([]string{
		senderAgentRunID, receiverAgentRunID, delegationID, string(messageType),
		contentSchema, string(content), string(trustClassification),
	}, "\x00")))
	return "agent-msg-" + hex.EncodeToString(sum[:])
}

func validAgentUUID(value string) bool {
	if len(value) != 36 || value[8] != '-' || value[13] != '-' || value[18] != '-' || value[23] != '-' {
		return false
	}
	_, err := hex.DecodeString(strings.ReplaceAll(value, "-", ""))
	return err == nil
}

func expandAgentDelegationTree(rootIDs []string, items []AgentDelegation, maxDepth int) []string {
	ordered := appendUnique(nil, rootIDs...)
	depthByID := make(map[string]int, len(ordered)+len(items))
	wanted := make(map[string]struct{}, len(ordered)+len(items))
	itemByID := make(map[string]AgentDelegation, len(items))
	for _, item := range items {
		if item.ID != "" {
			itemByID[item.ID] = item
		}
	}
	for _, id := range ordered {
		wanted[id] = struct{}{}
		// Root IDs normally identify the first-level delegation. When the
		// persisted row is available, retain its authoritative depth so a
		// resumed subtree cannot exceed the global nesting limit.
		depth := 1
		if item, ok := itemByID[id]; ok && item.Depth > 0 {
			depth = item.Depth
		}
		depthByID[id] = depth
	}
	for {
		changed := false
		for _, item := range items {
			if item.ID == "" || item.ParentDelegationID == "" {
				continue
			}
			parentDepth, parentIncluded := depthByID[item.ParentDelegationID]
			if !parentIncluded || parentDepth >= maxDepth {
				continue
			}
			if _, included := wanted[item.ID]; included {
				continue
			}
			depth := parentDepth + 1
			if item.Depth > 0 && item.Depth != depth {
				// Do not follow inconsistent ancestry metadata from a stale or
				// corrupt row; the persisted depth must agree with the parent.
				continue
			}
			wanted[item.ID] = struct{}{}
			depthByID[item.ID] = depth
			ordered = append(ordered, item.ID)
			changed = true
		}
		if !changed {
			return ordered
		}
	}
}

func hasAgentDelegationOutcome(results []agentToolResult) bool {
	for _, result := range results {
		if result.CapabilityKey == "AGENT_DELEGATION" && result.DelegationID != "" {
			return true
		}
	}
	return false
}

func hasUsableAgentDelegationResults(results []agentToolResult) bool {
	for _, result := range results {
		if result.CapabilityKey == "AGENT_DELEGATION" &&
			(result.Status == "COMPLETED" || len(result.EvidenceIDs) > 0) {
			return true
		}
	}
	return false
}

func appendDelegationResult(toolResults *[]agentToolResult, blocked *[]string, item AgentDelegation) {
	for _, existing := range *toolResults {
		if existing.DelegationID == item.ID { return }
	}
	output, _ := json.Marshal(item.ResultSummary)
	if item.Status == "COMPLETED" {
		*toolResults = append(*toolResults, agentToolResult{
			CapabilityKey: "AGENT_DELEGATION", DelegationID: item.ID,
			ParentDelegationID: item.ParentDelegationID,
			ParentAgentRunID: item.ParentAgentRunID,
			ChildAgentRunID: item.ChildAgentRunID,
			ChildTaskID: item.ChildTaskID,
			AgentRole: item.ChildRole,
			TargetRefs: item.TargetRefs, Status: "COMPLETED", Output: output,
			EvidenceIDs: delegationResultEvidenceIDs(item.ResultSummary),
		})
		return
	}
	reason := fmt.Sprintf("Delegated Agent %s finished with status %s.", item.ChildRole, item.Status)
	if item.ResultSummary != nil {
		if summary, ok := item.ResultSummary["summary"].(string); ok && summary != "" {
			reason += " " + safeSummary(summary)
		}
	}
	// Preserve the specialist's failure reason in its structured result, but
	// let the parent AI decide whether the remaining Evidence still satisfies
	// the Task instead of forcing every non-success child to make it PARTIAL.
	*toolResults = append(*toolResults, agentToolResult{
		CapabilityKey: "AGENT_DELEGATION", DelegationID: item.ID,
			ParentDelegationID: item.ParentDelegationID,
			ParentAgentRunID: item.ParentAgentRunID,
			ChildAgentRunID: item.ChildAgentRunID,
			ChildTaskID: item.ChildTaskID,
			AgentRole: item.ChildRole,
		TargetRefs: item.TargetRefs, Status: item.Status, BlockedReason: reason, Output: output,
		EvidenceIDs: delegationResultEvidenceIDs(item.ResultSummary),
	})
}


// missingAgentDelegationIDs returns requested IDs absent from the authoritative
// parent delegation listing. The returned order follows the request for stable
// diagnostics and deterministic tests.
func missingAgentDelegationIDs(requested []string, found map[string]AgentDelegation) []string {
	missing := make([]string, 0)
	seen := make(map[string]struct{}, len(requested))
	for _, id := range requested {
		if id == "" {
			continue
		}
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		if _, exists := found[id]; !exists {
			missing = append(missing, id)
		}
	}
	return missing
}


// delegationResultEvidenceIDs extracts persisted child Evidence references.
// It never trusts or copies Evidence content from the delegation summary.
func delegationResultEvidenceIDs(summary map[string]any) []string {
	raw, ok := summary["evidence_ids"]
	if !ok {
		return nil
	}
	values, ok := raw.([]any)
	if !ok {
		if strings, ok := raw.([]string); ok {
			return appendUnique(nil, strings...)
		}
		return nil
	}
	ids := make([]string, 0, len(values))
	for _, value := range values {
		if id, ok := value.(string); ok && id != "" {
			ids = appendUnique(ids, id)
		}
	}
	return ids
}
