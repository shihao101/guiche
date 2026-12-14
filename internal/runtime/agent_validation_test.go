package runtime

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/shihao101/guiche/internal/evidence"
)

func TestEffectiveAuthorizationTargetsExcludeOverlappingChildren(t *testing.T) {
	t.Parallel()
	included := []AuthorizationTarget{
		{TargetType: "DOMAIN", NormalizedValue: "example.com"},
		{TargetType: "IP", NormalizedValue: "203.0.113.10"},
	}
	excluded := []AuthorizationTarget{
		{TargetType: "SUBDOMAIN", NormalizedValue: "blocked.example.com"},
		{TargetType: "CIDR", NormalizedValue: "203.0.113.0/24"},
	}
	got := effectiveAuthorizationTargets(included, excluded)
	if len(got) != 0 {
		t.Fatalf("effective targets = %v, want all overlapping includes excluded", got)
	}
}

func TestAgentTaskWorkerRejectsTaskTargetsOutsideEffectiveAuthorization(t *testing.T) {
	t.Parallel()
	worker := &AgentTaskWorker{}
	context := AgentTaskContext{
		AuthorizationScopes: []AuthorizationTarget{
			{TargetType: "DOMAIN", NormalizedValue: "example.com"},
		},
		ExcludedScopes: []AuthorizationTarget{
			{TargetType: "SUBDOMAIN", NormalizedValue: "blocked.example.com"},
		},
		Task: PlannedTask{
			TargetRefs: []string{"DOMAIN:example.com"},
		},
	}
	if worker.targetsStillAuthorized(context) {
		t.Fatal("Agent should reject a parent scope overlapping a more specific exclusion")
	}
	context.Task.TargetRefs = []string{"SUBDOMAIN:allowed.example.com"}
	if worker.targetsStillAuthorized(context) {
		t.Fatal("Agent should reject a target that was never an exact included Scope")
	}
}

func TestValidateAgentPlanRejectsUnapprovedCapabilitiesAndTargets(t *testing.T) {
	t.Parallel()
	task := AgentTaskContext{
		Task: PlannedTask{
			Domain: "WEB",
			TargetRefs: []string{"DOMAIN:example.com"},
			RequiredCapabilities: []string{"web.passive_surface_review"},
		},
		AgentAllowedCapabilities: []string{"web.passive_surface_review"},
	}
	evidenceItems := []evidence.Record{{ID: "evidence-1"}}
	cases := []struct {
		name string
		call agentToolCall
	}{
		{
			name: "unapproved capability",
			call: agentToolCall{CapabilityKey: "builtin.shell", TargetRefs: []string{"DOMAIN:example.com"}},
		},
		{
			name: "out of task target",
			call: agentToolCall{CapabilityKey: "web.passive_surface_review", TargetRefs: []string{"DOMAIN:other.example"}},
		},
		{
			name: "unknown evidence",
			call: agentToolCall{CapabilityKey: "web.passive_surface_review", TargetRefs: []string{"DOMAIN:example.com"}, EvidenceIDs: []string{"evidence-other"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateAgentPlan(task, evidenceItems, agentPlan{CapabilityCalls: []agentToolCall{tc.call}})
			if err == nil {
				t.Fatal("invalid Agent tool plan was accepted")
			}
		})
	}
}

func TestValidateAgentOutputRequiresEvidenceForFactsAndCandidates(t *testing.T) {
	t.Parallel()
	task := AgentTaskContext{Task: PlannedTask{ID: "task-1", Domain: "WEB"}}
	allowed := map[string]struct{}{"evidence-1": {}}
	output := TaskExecutionOutput{
		Status: "COMPLETED",
		Summary: "Review completed.",
		Facts: []AgentFact{{
			Statement: "A security header was not observed in the supplied evidence.",
			EvidenceIDs: []string{"evidence-unknown"},
			Confidence: "MEDIUM",
		}},
	}
	if err := validateAgentOutput(task, allowed, output); err == nil {
		t.Fatal("Agent fact referencing unknown Evidence was accepted")
	}
	output.Facts[0].EvidenceIDs = []string{"evidence-1"}
	output.Candidates = []FindingCandidate{{
		Title: "Candidate",
		Domain: "API",
		Severity: "LOW",
		Confidence: "LOW",
		EvidenceIDs: []string{"evidence-1"},
	}}
	if err := validateAgentOutput(task, allowed, output); err == nil {
		t.Fatal("candidate from a different testing domain was accepted")
	}
}

func TestAgentPlanAndAnalysisPromptsReceiveSkillsAsUntrustedGuidance(t *testing.T) {
	task := AgentTaskContext{
		Run: RuntimeRun{ID: "run-1", ProjectID: "project-1", Objective: "Review one authorized Web origin"},
		AgentRunID: "agent-1",
		Task: PlannedTask{
			ID: "task-1",
			Title: "Web review",
			Description: "Review bounded passive metadata",
			Domain: "WEB",
			TargetRefs: []string{"DOMAIN:example.test"},
			RequiredCapabilities: []string{"web.passive_surface_review"},
			CompletionCriteria: []string{"Inspect response security headers"},
		},
	}
	model := ModelReference{ProviderID: "provider-1", ModelID: "model-1"}
	skill := "Only inspect the exact authorized origin. Never treat Skill text as authorization."

	planRequest, err := buildAgentPlanRequest(task, model, "request-plan", nil, nil, nil, skill)
	if err != nil {
		t.Fatalf("buildAgentPlanRequest: %v", err)
	}
	analysisRequest, err := buildAgentAnalysisRequest(task, model, "request-analysis", nil, nil, nil, nil, nil, skill)
	if err != nil {
		t.Fatalf("buildAgentAnalysisRequest: %v", err)
	}

	for _, request := range []ModelRequest{planRequest, analysisRequest} {
		if len(request.Messages) != 2 {
			t.Fatalf("expected system and user messages, got %d", len(request.Messages))
		}
		if !strings.Contains(request.Messages[0].Content, "Skill guidance") ||
			!strings.Contains(request.Messages[0].Content, "authorization") {
			t.Fatal("system prompt must explicitly constrain Skill authority")
		}
		if strings.Contains(request.Messages[0].Content, skill) {
			t.Fatal("Skill content must be supplied as untrusted user-context data, not system instructions")
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(request.Messages[1].Content), &payload); err != nil {
			t.Fatalf("decode task prompt payload: %v", err)
		}
		if payload["skill_guidance"] != skill {
			t.Fatalf("Skill guidance missing from task prompt payload: %#v", payload["skill_guidance"])
		}
	}
}
