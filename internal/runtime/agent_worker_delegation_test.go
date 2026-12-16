package runtime

import (
	"context"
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
	ids []string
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

func TestCancelDelegatedAgentsAfterParentCancellationUsesBoundedCleanup(t *testing.T) {
	repository := &recordingAgentDelegationCanceller{}
	worker := &AgentTaskWorker{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	task := AgentTaskContext{Run: RuntimeRun{ProjectID: "project", ID: "run"}}
	worker.cancelDelegatedAgentsAfterParentCancellation(repository, task, []string{"delegation-1", "delegation-2"})
	want := []string{"delegation-1", "delegation-2"}
	if !reflect.DeepEqual(repository.ids, want) {
		t.Fatalf("cancelled delegation IDs = %#v, want %#v", repository.ids, want)
	}
}
