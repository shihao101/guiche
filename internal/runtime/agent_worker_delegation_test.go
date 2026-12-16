package runtime

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"reflect"
	"testing"
)

func TestMissingAgentDelegationIDsPreservesRequestedOrder(t *testing.T) {
	found := map[string]AgentDelegation{
		"delegation-2": {ID: "delegation-2", Status: "RUNNING"},
	}
	got := missingAgentDelegationIDs([]string{"delegation-1", "delegation-2", "delegation-1", ""}, found)
	want := []string{"delegation-1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("missingAgentDelegationIDs() = %#v, want %#v", got, want)
	}
}

func TestMissingAgentDelegationIDsReturnsEmptyWhenAllPresent(t *testing.T) {
	found := map[string]AgentDelegation{
		"delegation-1": {ID: "delegation-1", Status: "COMPLETED"},
		"delegation-2": {ID: "delegation-2", Status: "FAILED"},
	}
	if got := missingAgentDelegationIDs([]string{"delegation-1", "delegation-2"}, found); len(got) != 0 {
		t.Fatalf("missingAgentDelegationIDs() = %#v, want no missing IDs", got)
	}
}

func TestDelegationResultEvidenceIDs(t *testing.T) {
	got := delegationResultEvidenceIDs(map[string]any{
		"evidence_ids": []any{"evidence-1", "evidence-2", "evidence-1", 42, ""},
	})
	want := []string{"evidence-1", "evidence-2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("delegationResultEvidenceIDs() = %#v, want %#v", got, want)
	}
}

func TestDelegationResultEvidenceIDsRejectsUnexpectedShape(t *testing.T) {
	if got := delegationResultEvidenceIDs(map[string]any{"evidence_ids": "evidence-1"}); len(got) != 0 {
		t.Fatalf("delegationResultEvidenceIDs() = %#v, want no IDs", got)
	}
}


type recordingAgentDelegationCanceller struct {
	ids       []string
	lateItems []AgentDelegation
	listCalls int
}

func (r *recordingAgentDelegationCanceller) CancelAgentDelegation(ctx context.Context, projectID, runtimeRunID, delegationID, reason string) error {
	if _, ok := ctx.Deadline(); !ok {
		return context.DeadlineExceeded
	}
	if projectID != "project" || runtimeRunID != "run" || reason == "" {
		return ErrAgentCollaborationInvalid
	}
	r.ids = append(r.ids, delegationID)
	return nil
}

func (r *recordingAgentDelegationCanceller) ListAgentDelegationsForParent(ctx context.Context, projectID, runtimeRunID, parentAgentRunID string) ([]AgentDelegation, error) {
	if _, ok := ctx.Deadline(); !ok {
		return nil, context.DeadlineExceeded
	}
	if projectID != "project" || runtimeRunID != "run" || parentAgentRunID != "parent-agent-run" {
		return nil, ErrAgentCollaborationInvalid
	}
	r.listCalls++
	if r.listCalls == 1 {
		return r.lateItems, nil
	}
	return nil, nil
}

func TestCancelDelegatedAgentsAfterParentCancellationUsesBoundedCleanup(t *testing.T) {
	repository := &recordingAgentDelegationCanceller{}
	worker := &AgentTaskWorker{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	task := AgentTaskContext{AgentRunID: "parent-agent-run", Run: RuntimeRun{ProjectID: "project", ID: "run"}}
	worker.cancelDelegatedAgentsAfterParentCancellation(repository, task, []string{"delegation-1", "delegation-2"})
	want := []string{"delegation-1", "delegation-2"}
	if !reflect.DeepEqual(repository.ids, want) {
		t.Fatalf("cancelled delegation IDs = %#v, want %#v", repository.ids, want)
	}
}


func TestCancelDelegatedAgentsAfterParentCancellationSweepsLateDescendants(t *testing.T) {
	repository := &recordingAgentDelegationCanceller{
		lateItems: []AgentDelegation{{ID: "late-child", ParentDelegationID: "root", Status: "RUNNING"}},
	}
	worker := &AgentTaskWorker{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	task := AgentTaskContext{AgentRunID: "parent-agent-run", Run: RuntimeRun{ProjectID: "project", ID: "run"}}
	worker.cancelDelegatedAgentsAfterParentCancellation(repository, task, []string{"root"})
	want := []string{"root", "late-child"}
	if !reflect.DeepEqual(repository.ids, want) {
		t.Fatalf("cancelled delegation IDs = %#v, want late descendant sweep %#v", repository.ids, want)
	}
	if repository.listCalls != 2 {
		t.Fatalf("delegation tree resweep count = %d, want 2", repository.listCalls)
	}
}

func TestAgentMessageIdempotencyKeyIncludesDelegationScope(t *testing.T) {
	content := []byte(`{"finding":"same-observation"}`)
	trust := []byte(`{"claims":"UNVERIFIED"}`)
	first := agentMessageIdempotencyKey("parent", "child", "delegation-a", AgentMessageEvidenceReference, "agent_message_v1", content, trust)
	retry := agentMessageIdempotencyKey("parent", "child", "delegation-a", AgentMessageEvidenceReference, "agent_message_v1", content, trust)
	otherDelegation := agentMessageIdempotencyKey("parent", "child", "delegation-b", AgentMessageEvidenceReference, "agent_message_v1", content, trust)
	otherSchema := agentMessageIdempotencyKey("parent", "child", "delegation-a", AgentMessageEvidenceReference, "agent_message_v2", content, trust)
	otherTrust := agentMessageIdempotencyKey("parent", "child", "delegation-a", AgentMessageEvidenceReference, "agent_message_v1", content, []byte(`{"claims":"VERIFIED"}`))
	if first != retry {
		t.Fatal("same logical message must have a stable idempotency key")
	}
	if first == otherDelegation {
		t.Fatal("identical payloads in different delegations must not collide")
	}
	if first == otherSchema || first == otherTrust {
		t.Fatal("different message schemas or trust classifications must not collide")
	}
}

func TestExpandAgentDelegationTreeIncludesNestedSpecialists(t *testing.T) {
	items := []AgentDelegation{
		{ID: "grandchild", ParentDelegationID: "child"},
		{ID: "unrelated", ParentDelegationID: "other-root"},
		{ID: "child", ParentDelegationID: "root"},
	}
	got := expandAgentDelegationTree([]string{"root"}, items, 3)
	want := []string{"root", "child", "grandchild"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expandAgentDelegationTree() = %v, want %v", got, want)
	}
}

func TestHasAgentDelegationOutcomeRecognizesEveryTerminalSpecialist(t *testing.T) {
	results := []agentToolResult{
		{CapabilityKey: "AGENT_DELEGATION", DelegationID: "delegation-1", Status: "FAILED"},
	}
	if !hasAgentDelegationOutcome(results) {
		t.Fatal("a failed terminal specialist is still an outcome for AI replanning")
	}
	if hasUsableAgentDelegationResults(results) {
		t.Fatal("a failed specialist without Evidence is not a usable work result")
	}
}

func TestHasAgentDelegationResultsRecognizesCompletedAndPartialSpecialists(t *testing.T) {
	cases := []struct {
		name string
		results []agentToolResult
		want bool
	}{
		{name: "completed specialist", results: []agentToolResult{{CapabilityKey: "AGENT_DELEGATION", Status: "COMPLETED"}}, want: true},
		{name: "failed specialist with partial evidence", results: []agentToolResult{{CapabilityKey: "AGENT_DELEGATION", Status: "FAILED", EvidenceIDs: []string{"evidence-1"}}}, want: true},
		{name: "failed specialist without evidence", results: []agentToolResult{{CapabilityKey: "AGENT_DELEGATION", Status: "FAILED"}}, want: false},
		{name: "non-delegation capability", results: []agentToolResult{{CapabilityKey: "web.passive_review", Status: "COMPLETED", EvidenceIDs: []string{"evidence-1"}}}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasUsableAgentDelegationResults(tc.results); got != tc.want {
				t.Fatalf("hasAgentDelegationResults() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestAgentDecisionRoundLimitReservesDelegationReviewWhenBudgetAllows(t *testing.T) {
	if got := agentDecisionRoundLimit(map[string]int64{"max_iterations": 12, "max_model_calls": 4}); got != 2 {
		t.Fatalf("decision round limit with four model calls = %d, want 2", got)
	}
	if got := agentDecisionRoundLimit(map[string]int64{"max_iterations": 12, "max_model_calls": 2}); got != 1 {
		t.Fatalf("decision round limit with two model calls = %d, want 1", got)
	}
	if got := agentDecisionRoundLimit(map[string]int64{"max_iterations": 12}); got != 12 {
		t.Fatalf("decision round limit without explicit model-call cap = %d, want 12", got)
	}
	if got := agentDecisionRoundLimit(map[string]int64{"max_iterations": 99}); got != 99 {
		t.Fatalf("decision round limit must follow configured budget = %d, want 99", got)
	}
}

func TestAppendDelegationResultPreservesFailureStateAndPartialEvidence(t *testing.T) {
	results := make([]agentToolResult, 0)
	blocked := make([]string, 0)
	item := AgentDelegation{
		ID: "delegation-failed",
		ParentDelegationID: "parent-delegation",
		ParentAgentRunID: "parent-agent-run",
		ChildAgentRunID: "child-agent-run",
		ChildTaskID: "child-task",
		ChildRole: "web-specialist",
		Status: "FAILED",
		TargetRefs: []string{"target-1"},
		ResultSummary: map[string]any{
			"summary": "The specialist stopped after collecting partial evidence.",
			"evidence_ids": []any{"evidence-partial-1", "evidence-partial-2", "evidence-partial-1"},
		},
	}
	appendDelegationResult(&results, &blocked, item)
	if len(results) != 1 {
		t.Fatalf("delegation result count = %d, want 1", len(results))
	}
	if results[0].Status != "FAILED" {
		t.Fatalf("delegation status = %q, want FAILED", results[0].Status)
	}
	if results[0].ParentDelegationID != "parent-delegation" ||
		results[0].ParentAgentRunID != "parent-agent-run" ||
		results[0].ChildAgentRunID != "child-agent-run" ||
		results[0].ChildTaskID != "child-task" ||
		results[0].AgentRole != "web-specialist" {
		t.Fatalf("delegation result lost parent/child hierarchy: %+v", results[0])
	}
	wantEvidence := []string{"evidence-partial-1", "evidence-partial-2"}
	if !reflect.DeepEqual(results[0].EvidenceIDs, wantEvidence) {
		t.Fatalf("delegation Evidence IDs = %#v, want %#v", results[0].EvidenceIDs, wantEvidence)
	}
	if len(blocked) != 0 {
		t.Fatalf("parent-level blocked reason count = %d, want 0 so the parent AI can assess the child failure", len(blocked))
	}
	if results[0].BlockedReason == "" {
		t.Fatal("child failure reason must remain available in the structured delegation result")
	}
}
func TestAppendDelegationResultPreservesCompletedPartialTaskOutputStatus(t *testing.T) {
	results := make([]agentToolResult, 0)
	blocked := make([]string, 0)
	item := AgentDelegation{
		ID: "delegation-partial-output",
		ChildRole: "API Evidence Analyst",
		Status: "COMPLETED",
		ResultSummary: map[string]any{
			"status": "COMPLETED",
			"task_output_status": "PARTIAL",
			"summary": "The specialist execution ended with incomplete coverage.",
			"evidence_ids": []string{"evidence-partial"},
		},
	}
	appendDelegationResult(&results, &blocked, item)
	if len(results) != 1 || results[0].Status != "COMPLETED" {
		t.Fatalf("terminal delegation lifecycle status was not preserved: %+v", results)
	}
	var output map[string]any
	if err := json.Unmarshal(results[0].Output, &output); err != nil {
		t.Fatalf("decode delegated result summary: %v", err)
	}
	if output["task_output_status"] != "PARTIAL" {
		t.Fatalf("child Task output status = %v, want PARTIAL", output["task_output_status"])
	}
}


func TestExpandAgentDelegationTreeTreatsZeroDepthAsUnlimited(t *testing.T) {
	items := []AgentDelegation{
		{ID: "root", Depth: 1},
		{ID: "child", ParentDelegationID: "root", Depth: 2},
	}
	got := expandAgentDelegationTree([]string{"root"}, items, 0)
	want := []string{"root", "child"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("zero-depth traversal = %v; want all nested delegations %v", got, want)
	}
}

func TestExpandAgentDelegationTreeEnforcesMaximumDepthAndIgnoresCycles(t *testing.T) {
	items := []AgentDelegation{
		{ID: "root", Depth: 1},
		{ID: "child", ParentDelegationID: "root", Depth: 2},
		{ID: "grandchild", ParentDelegationID: "child", Depth: 3},
		{ID: "over-depth", ParentDelegationID: "grandchild", Depth: 4},
		{ID: "cycle-back", ParentDelegationID: "grandchild", Depth: 4},
		{ID: "cycle-root", ParentDelegationID: "cycle-back", Depth: 5},
	}
	got := expandAgentDelegationTree([]string{"root"}, items, 3)
	want := []string{"root", "child", "grandchild"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expandAgentDelegationTree() = %v, want bounded ancestry %v", got, want)
	}
}

func TestExpandAgentDelegationTreeRejectsInconsistentPersistedDepth(t *testing.T) {
	items := []AgentDelegation{
		{ID: "child", ParentDelegationID: "root", Depth: 3},
	}
	got := expandAgentDelegationTree([]string{"root"}, items, 3)
	if !reflect.DeepEqual(got, []string{"root"}) {
		t.Fatalf("expandAgentDelegationTree() = %v, want only root for inconsistent depth metadata", got)
	}
}

func TestDecodeAgentPlanPreservesAISelectedIndependentCapabilityBatch(t *testing.T) {
	raw := `{
		"reasoning_summary":"Three independent observations provide complementary information.",
		"capability_calls":[
			{"capability_key":"web.passive_surface_review","target_refs":["WEB_ENDPOINT:https://app.example.test"],"evidence_ids":[],"parameters":{}},
			{"capability_key":"api.safe_endpoint_probe","target_refs":["API_ENDPOINT:https://api.example.test/health"],"evidence_ids":[],"parameters":{"method":"HEAD"}},
			{"capability_key":"cloud.public_resource_probe","target_refs":["CLOUD_RESOURCE_ENDPOINT:https://storage.example.test/object"],"evidence_ids":[],"parameters":{"method":"HEAD"}}
		],
		"delegation_requests":[],
		"messages_to_send":[],
		"blocked_reasons":[]
	}`
	plan, err := decodeAgentPlan(raw)
	if err != nil { t.Fatalf("decodeAgentPlan: %v", err) }
	if len(plan.CapabilityCalls) != 3 {
		t.Fatalf("AI-selected independent capability batch was truncated to %d calls", len(plan.CapabilityCalls))
	}
	if plan.CapabilityCalls[1].Parameters["method"] != "HEAD" {
		t.Fatalf("AI-selected per-call parameters were not preserved: %#v", plan.CapabilityCalls[1])
	}
}

func TestAgentToolCallLimitUsesConfiguredBudgetWithoutCodeCeiling(t *testing.T) {
	if got := agentToolCallLimit(map[string]int64{"max_tool_calls": 75}); got != 75 {
		t.Fatalf("tool-call limit = %d, want configured value 75", got)
	}
}

func TestExpandAgentDelegationTreeHonorsConfiguredDepth(t *testing.T) {
	items := []AgentDelegation{
		{ID: "root", Depth: 1},
		{ID: "child", ParentDelegationID: "root", Depth: 2},
		{ID: "grandchild", ParentDelegationID: "child", Depth: 3},
	}
	got := expandAgentDelegationTree([]string{"root"}, items, 1)
	if !reflect.DeepEqual(got, []string{"root"}) {
		t.Fatalf("delegation tree = %v, want configured depth-one tree", got)
	}
}

func TestAgentDecisionAndToolLimitsRespectExplicitZeroBudgets(t *testing.T) {
	if got := agentDecisionRoundLimit(map[string]int64{"max_iterations": 0}); got != 0 {
		t.Fatalf("decision-round limit = %d, want zero", got)
	}
	if got := agentToolCallLimit(map[string]int64{"max_tool_calls": 0}); got != 0 {
		t.Fatalf("tool-call limit = %d, want zero", got)
	}
}

func TestAgentPostDelegationReviewRequiresRemainingModelBudget(t *testing.T) {
	cases := []struct {
		name string
		limits map[string]int64
		completedRounds int
		want bool
	}{
		{name:"two model calls leave no review slot",limits:map[string]int64{"max_model_calls":2},completedRounds:1,want:false},
		{name:"three model calls leave review and analysis",limits:map[string]int64{"max_model_calls":3},completedRounds:1,want:true},
		{name:"review after two rounds with four calls",limits:map[string]int64{"max_model_calls":4},completedRounds:2,want:true},
		{name:"no slot after two rounds with three calls",limits:map[string]int64{"max_model_calls":3},completedRounds:2,want:false},
	}
	for _, tc := range cases {
		t.Run(tc.name,func(t *testing.T){
			if got:=agentHasPostDelegationReviewBudget(tc.limits,tc.completedRounds);got!=tc.want{
				t.Fatalf("agentHasPostDelegationReviewBudget()=%v,want %v",got,tc.want)
			}
		})
	}
}

func TestAppendDelegationResultRefreshesCheckpointedOutcomeFromAuthoritativeState(t *testing.T) {
	results := []agentToolResult{{
		CapabilityKey: "AGENT_DELEGATION",
		DelegationID: "delegation-recovered",
		Status: "FAILED",
		BlockedReason: "stale failure from an earlier checkpoint",
		EvidenceIDs: []string{"evidence-old"},
	}}
	blocked := make([]string, 0)
	completed := AgentDelegation{
		ID: "delegation-recovered",
		ChildRole: "Cloud Evidence Analyst",
		Status: "COMPLETED",
		TargetRefs: []string{"target-cloud"},
		ResultSummary: map[string]any{
			"status": "COMPLETED",
			"summary": "The resumed specialist completed the requested review.",
			"evidence_ids": []any{"evidence-new", "evidence-new"},
		},
	}
	appendDelegationResult(&results, &blocked, completed)
	if len(results) != 1 {
		t.Fatalf("refreshed delegation result count = %d, want exactly one", len(results))
	}
	got := results[0]
	if got.Status != "COMPLETED" || got.BlockedReason != "" {
		t.Fatalf("stale failure state survived authoritative completion: %+v", got)
	}
	if !reflect.DeepEqual(got.EvidenceIDs, []string{"evidence-new"}) {
		t.Fatalf("refreshed Evidence IDs = %#v, want latest child Evidence", got.EvidenceIDs)
	}
	if !reflect.DeepEqual(got.TargetRefs, []string{"target-cloud"}) {
		t.Fatalf("refreshed target refs = %#v, want authoritative targets", got.TargetRefs)
	}
	// Replaying the same authoritative row must replace in place, not append.
	appendDelegationResult(&results, &blocked, completed)
	if len(results) != 1 {
		t.Fatalf("idempotent replay duplicated delegation result: %d", len(results))
	}
}

func TestAppendDelegationResultRefreshesPartialFailureEvidence(t *testing.T) {
	results := []agentToolResult{{
		CapabilityKey: "AGENT_DELEGATION", DelegationID: "delegation-partial",
		Status: "RUNNING",
	}}
	blocked := make([]string, 0)
	item := AgentDelegation{
		ID: "delegation-partial", ChildRole: "Web Evidence Analyst", Status: "FAILED",
		ResultSummary: map[string]any{"summary": "Stopped after partial collection.", "evidence_ids": []string{"evidence-partial"}},
	}
	appendDelegationResult(&results, &blocked, item)
	if len(results) != 1 || results[0].Status != "FAILED" {
		t.Fatalf("latest failed delegation state was not merged: %+v", results)
	}
	if !reflect.DeepEqual(results[0].EvidenceIDs, []string{"evidence-partial"}) {
		t.Fatalf("partial child Evidence was lost: %#v", results[0].EvidenceIDs)
	}
}

func TestDelegationResultEvidenceIDsCanonicalizesReferences(t *testing.T) {
	got := delegationResultEvidenceIDs(map[string]any{
		"evidence_ids": []string{" evidence-1 ", "", "evidence-2", "evidence-1"},
	})
	want := []string{"evidence-1", "evidence-2"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("delegationResultEvidenceIDs() = %#v, want canonical IDs %#v", got, want)
	}
}
