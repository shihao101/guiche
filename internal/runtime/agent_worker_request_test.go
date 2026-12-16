package runtime

import (
	"encoding/json"
	"testing"
)

func TestBuildAgentPlanRequestIncludesExecutingProfileIdentity(t *testing.T) {
	task := AgentTaskContext{
		Run: RuntimeRun{ID: "run-1", ProjectID: "project-1", Objective: "Review authorized API evidence."},
		Task: PlannedTask{
			ID: "task-1", Title: "Review API evidence", Domain: "API",
			TargetRefs: []string{"API_ENDPOINT:https://api.example.test/openapi.json"},
			CompletionCriteria: []string{"Review declared API security requirements."},
		},
		AgentRunID: "agent-run-1",
		AgentProfileName: "API_EVIDENCE_REVIEWER",
		AgentProfileSnapshot: AgentProfileSnapshot{
			ProposedRole: "API_SECURITY_SPECIALIST",
			BaseDefinition: "Independently review API schema evidence.",
		},
		AgentAllowedCapabilities: []string{"api.schema_review"},
	}
	request, err := buildAgentPlanRequest(task, ModelReference{}, "request-1", nil, nil, nil, 1, nil)
	if err != nil {
		t.Fatalf("build Agent plan request: %v", err)
	}
	if len(request.Messages) < 2 {
		t.Fatalf("Agent plan request messages=%d, want system and user messages", len(request.Messages))
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(request.Messages[len(request.Messages)-1].Content), &payload); err != nil {
		t.Fatalf("decode Agent plan payload: %v", err)
	}
	if got := payload["agent_profile_name"]; got != "API_EVIDENCE_REVIEWER" {
		t.Fatalf("agent_profile_name=%v, want actual executing profile name", got)
	}

	analysisRequest, err := buildAgentAnalysisRequest(task, ModelReference{}, "analysis-1", nil, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("build Agent Evidence analysis request: %v", err)
	}
	var analysisPayload map[string]any
	if err := json.Unmarshal([]byte(analysisRequest.Messages[len(analysisRequest.Messages)-1].Content), &analysisPayload); err != nil {
		t.Fatalf("decode Agent Evidence analysis payload: %v", err)
	}
	if got := analysisPayload["agent_profile_name"]; got != "API_EVIDENCE_REVIEWER" {
		t.Fatalf("Evidence analysis agent_profile_name=%v, want actual executing profile name", got)
	}
}
