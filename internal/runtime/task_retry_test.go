package runtime

import "testing"

func TestRetryableTaskFailureCodeOnlyRetriesTransientModelFailures(t *testing.T) {
	t.Parallel()
	for _, code := range []string{"AGENT_MODEL_UNAVAILABLE", "AGENT_PLAN_MODEL_FAILED", "AGENT_ANALYSIS_MODEL_FAILED", "AGENT_DELEGATION_WAIT_FAILED", "AGENT_INBOX_PENDING"} {
		if !retryableTaskFailureCode(code) { t.Errorf("retryableTaskFailureCode(%q)=false, want true", code) }
	}
	for _, code := range []string{"AGENT_PLAN_INVALID_JSON", "AGENT_PLAN_REJECTED", "AGENT_OUTPUT_REJECTED", "AUTHORIZATION_SCOPE_INVALID", "TOOL_POLICY_DENIED", "AGENT_RESUME_DELEGATION_WAIT_FAILED", "AGENT_DELEGATION_WAIT_CANCELLED"} {
		if retryableTaskFailureCode(code) { t.Errorf("retryableTaskFailureCode(%q)=true, want false", code) }
	}
}
