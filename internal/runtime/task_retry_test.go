package runtime

import "testing"

func TestShouldRetryTaskFailurePreservesDelegationInboxMessages(t *testing.T) {
	cases := []struct {
		name string
		taskType string
		errorCode string
		want bool
	}{
		{name: "root model failure", taskType: "ROOT", errorCode: "AGENT_MODEL_UNAVAILABLE", want: true},
		{name: "child model failure is returned to parent", taskType: "AGENT_DELEGATION", errorCode: "AGENT_MODEL_UNAVAILABLE", want: false},
		{name: "child inbox race is retried", taskType: "AGENT_DELEGATION", errorCode: "AGENT_INBOX_PENDING", want: true},
		{name: "child policy rejection is terminal", taskType: "AGENT_DELEGATION", errorCode: "TOOL_POLICY_DENIED", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldRetryTaskFailure(tc.taskType, tc.errorCode); got != tc.want {
				t.Fatalf("shouldRetryTaskFailure(%q,%q)=%v, want %v", tc.taskType, tc.errorCode, got, tc.want)
			}
		})
	}
}

func TestRetryableTaskFailureCodeOnlyRetriesTransientModelFailures(t *testing.T) {
	t.Parallel()
	for _, code := range []string{"AGENT_MODEL_UNAVAILABLE", "AGENT_PLAN_MODEL_FAILED", "AGENT_ANALYSIS_MODEL_FAILED", "AGENT_DELEGATION_WAIT_FAILED", "AGENT_INBOX_PENDING"} {
		if !retryableTaskFailureCode(code) { t.Errorf("retryableTaskFailureCode(%q)=false, want true", code) }
	}
	for _, code := range []string{"AGENT_PLAN_INVALID_JSON", "AGENT_PLAN_REJECTED", "AGENT_OUTPUT_REJECTED", "AUTHORIZATION_SCOPE_INVALID", "TOOL_POLICY_DENIED", "AGENT_RESUME_DELEGATION_WAIT_FAILED", "AGENT_DELEGATION_WAIT_CANCELLED"} {
		if retryableTaskFailureCode(code) { t.Errorf("retryableTaskFailureCode(%q)=true, want false", code) }
	}
}
