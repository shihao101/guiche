package agentconsole

import "testing"

func TestEffectiveControlTurnStatusUsesRuntimeLifecycle(t *testing.T) {
	tests := []struct {
		name          string
		turnStatus    string
		runtimeStatus string
		want          string
	}{
		{name: "queued run remains queued", turnStatus: "PLANNING", runtimeStatus: "QUEUED", want: "QUEUED"},
		{name: "created run remains queued", turnStatus: "PLANNING", runtimeStatus: "CREATED", want: "QUEUED"},
		{name: "initializing run is dispatching", turnStatus: "RUNNING", runtimeStatus: "INITIALIZING", want: "DISPATCHING"},
		{name: "planning run remains planning", turnStatus: "DISPATCHING", runtimeStatus: "PLANNING", want: "PLANNING"},
		{name: "running run is running", turnStatus: "PLANNING", runtimeStatus: "RUNNING", want: "RUNNING"},
		{name: "approval wait is visible", turnStatus: "RUNNING", runtimeStatus: "WAITING_APPROVAL", want: "WAITING_FOR_APPROVAL"},
		{name: "user wait is visible", turnStatus: "RUNNING", runtimeStatus: "WAITING_USER", want: "WAITING_FOR_USER"},
		{name: "paused run is visible", turnStatus: "RUNNING", runtimeStatus: "PAUSED", want: "PAUSED"},
		{name: "cancelling run remains active", turnStatus: "RUNNING", runtimeStatus: "CANCELLING", want: "CANCELLING"},
		{name: "successful run is terminal", turnStatus: "RUNNING", runtimeStatus: "SUCCEEDED", want: "COMPLETED"},
		{name: "failed run is terminal", turnStatus: "RUNNING", runtimeStatus: "FAILED", want: "FAILED"},
		{name: "budget exhausted run is terminal", turnStatus: "RUNNING", runtimeStatus: "BUDGET_EXHAUSTED", want: "FAILED"},
		{name: "cancelled run is terminal", turnStatus: "RUNNING", runtimeStatus: "CANCELLED", want: "CANCELLED"},
		{name: "unknown runtime state preserves control state", turnStatus: "WAITING_FOR_USER", runtimeStatus: "FUTURE_STATE", want: "WAITING_FOR_USER"},
		{name: "missing runtime preserves control state", turnStatus: "RECEIVED", runtimeStatus: "", want: "RECEIVED"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := effectiveControlTurnStatus(test.turnStatus, test.runtimeStatus); got != test.want {
				t.Fatalf("effectiveControlTurnStatus(%q, %q) = %q, want %q", test.turnStatus, test.runtimeStatus, got, test.want)
			}
		})
	}
}
