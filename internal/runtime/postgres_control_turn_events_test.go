package runtime

import "testing"

func TestControlTurnStatusForRunStatus(t *testing.T) {
	tests := []struct {
		name string
		run RunStatus
		want string
	}{
		{name: "created", run: RunCreated, want: "QUEUED"},
		{name: "queued", run: RunQueued, want: "QUEUED"},
		{name: "initializing", run: RunInitializing, want: "DISPATCHING"},
		{name: "planning", run: RunPlanning, want: "PLANNING"},
		{name: "running", run: RunRunning, want: "RUNNING"},
		{name: "waiting approval", run: RunWaitingApproval, want: "WAITING_FOR_APPROVAL"},
		{name: "waiting user", run: RunWaitingUser, want: "WAITING_FOR_USER"},
		{name: "paused", run: RunPaused, want: "PAUSED"},
		{name: "cancelling", run: RunCancelling, want: "CANCELLING"},
		{name: "succeeded is finalized separately", run: RunSucceeded, want: ""},
		{name: "failed is finalized separately", run: RunFailed, want: ""},
		{name: "cancelled is finalized separately", run: RunCancelled, want: ""},
		{name: "budget exhausted is finalized separately", run: RunBudgetExhausted, want: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := controlTurnStatusForRunStatus(test.run); got != test.want {
				t.Fatalf("controlTurnStatusForRunStatus(%q) = %q, want %q", test.run, got, test.want)
			}
		})
	}
}
