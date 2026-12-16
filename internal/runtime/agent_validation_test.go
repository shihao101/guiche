package runtime

import (
	"encoding/json"
	"errors"
	"fmt"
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


func TestValidateAgentOutputAcceptsStableCoverageIdentityForDeclaredTaskCriterion(t *testing.T) {
	t.Parallel()
	task := AgentTaskContext{Task: PlannedTask{
		ID: "task-1",
		Domain: "WEB",
		TargetRefs: []string{"DOMAIN:example.test"},
		CompletionCriteria: []string{"Inspect response security headers"},
	}}
	output := TaskExecutionOutput{
		Status: "PARTIAL",
		Summary: "The runtime checks could not be completed because credentials were not supplied.",
		Coverage: []CoverageUpdate{{
			Domain: "WEB",
			TestCaseKey: coverageTestCaseKey("WEB", []string{"DOMAIN:example.test"}, "Inspect response security headers"),
			Status: "BLOCKED",
			Reason: "No authorized test credentials were provided.",
		}},
	}
	if err := validateAgentOutput(task, map[string]struct{}{}, output); err != nil {
		t.Fatalf("valid stable Coverage identity should be accepted: %v", err)
	}
}

func TestValidateAgentOutputRejectsCoverageIdentityForAnotherTask(t *testing.T) {
	t.Parallel()
	task := AgentTaskContext{Task: PlannedTask{
		ID: "task-1",
		Domain: "WEB",
		TargetRefs: []string{"DOMAIN:example.test"},
		CompletionCriteria: []string{"Inspect response security headers"},
	}}
	output := TaskExecutionOutput{
		Status: "PARTIAL",
		Summary: "A different task's coverage item must not be updated.",
		Coverage: []CoverageUpdate{{
			Domain: "WEB",
			TestCaseKey: coverageTestCaseKey("WEB", []string{"DOMAIN:other.example.test"}, "Inspect response security headers"),
			Status: "BLOCKED",
			Reason: "Foreign target.",
		}},
	}
	if err := validateAgentOutput(task, map[string]struct{}{}, output); err == nil {
		t.Fatal("Coverage identity for a different Task target was accepted")
	}
}

func TestValidateAgentOutputRejectsCoverageDomainMismatchAndDuplicate(t *testing.T) {
	t.Parallel()
	task := AgentTaskContext{Task: PlannedTask{
		ID: "task-1",
		Domain: "WEB",
		TargetRefs: []string{"DOMAIN:example.test"},
		CompletionCriteria: []string{"Inspect response security headers"},
	}}
	key := coverageTestCaseKey("WEB", task.Task.TargetRefs, task.Task.CompletionCriteria[0])
	base := CoverageUpdate{
		Domain: "WEB",
		TestCaseKey: key,
		Status: "BLOCKED",
		Reason: "Blocked by missing test prerequisites.",
	}
	wrongDomain := TaskExecutionOutput{
		Status: "PARTIAL", Summary: "Wrong domain.",
		Coverage: []CoverageUpdate{{Domain:"API", TestCaseKey:key, Status:"BLOCKED", Reason:"Wrong domain."}},
	}
	if err := validateAgentOutput(task, map[string]struct{}{}, wrongDomain); err == nil {
		t.Fatal("Coverage update with a different domain was accepted")
	}
	duplicate := TaskExecutionOutput{
		Status: "PARTIAL", Summary: "Duplicate coverage updates.",
		Coverage: []CoverageUpdate{base, base},
	}
	if err := validateAgentOutput(task, map[string]struct{}{}, duplicate); err == nil {
		t.Fatal("duplicate Coverage update for one stable test-case identity was accepted")
	}
}

func TestDelegatedChildTaskCannotUpdateEngagementCoverage(t *testing.T) {
	t.Parallel()
	task := AgentTaskContext{Task: PlannedTask{
		ID: "child-task", ParentTaskID: "parent-task", Domain: "API",
		TargetRefs: []string{"DOMAIN:api.example.test"},
		CompletionCriteria: []string{"Review API schema security requirements"},
	}}
	output := TaskExecutionOutput{
		Status: "PARTIAL", Summary: "Delegated specialist review completed.",
		Coverage: []CoverageUpdate{{
			Domain: "API",
			TestCaseKey: coverageTestCaseKey("API", task.Task.TargetRefs, task.Task.CompletionCriteria[0]),
			Status: "BLOCKED", Reason: "Parent task owns this coverage item.",
		}},
	}
	if err := validateAgentOutput(task, map[string]struct{}{}, output); err == nil {
		t.Fatal("delegated child Task was allowed to update Engagement Coverage")
	}
}

func TestDelegatedChildAnalysisReceivesNoCoverageOwnership(t *testing.T) {
	t.Parallel()
	task := AgentTaskContext{
		Run: RuntimeRun{ID:"run-1",ProjectID:"project-1",Objective:"Review API evidence"},
		AgentRunID:"agent-child",
		AgentProfileSnapshot:AgentProfileSnapshot{InputRequirements:[]string{"coverage_test_cases"}},
		Task:PlannedTask{
			ID:"child-task",ParentTaskID:"parent-task",Title:"API evidence review",
			Domain:"API",TargetRefs:[]string{"DOMAIN:api.example.test"},
			CompletionCriteria:[]string{"Review API schema security requirements"},
		},
	}
	request,err:=buildAgentAnalysisRequest(task,ModelReference{ProviderID:"provider-1",ModelID:"model-1"},"request-child",nil,nil,nil,nil,nil)
	if err!=nil { t.Fatalf("buildAgentAnalysisRequest: %v",err) }
	var payload map[string]any
	if err:=json.Unmarshal([]byte(request.Messages[1].Content),&payload);err!=nil { t.Fatal(err) }
	taskPayload,ok:=payload["task"].(map[string]any)
	if !ok || taskPayload["parent_task_id"]!="parent-task" { t.Fatalf("parent Task lineage missing: %#v",payload["task"]) }
	coverage,ok:=payload["coverage_test_cases"].([]any)
	if !ok || len(coverage)!=0 { t.Fatalf("delegated child received parent Coverage ownership: %#v",payload["coverage_test_cases"]) }
	if !strings.Contains(request.Messages[0].Content,"Delegated child Tasks must not emit coverage_updates") {
		t.Fatal("child analysis prompt does not define parent-owned Coverage boundary")
	}
}

func TestParentAnalysisRetainsCoverageOwnership(t *testing.T) {
	t.Parallel()
	task := AgentTaskContext{
		Run: RuntimeRun{ID:"run-1",ProjectID:"project-1"},
		AgentProfileSnapshot:AgentProfileSnapshot{InputRequirements:[]string{"coverage_test_cases"}},
		Task:PlannedTask{
			ID:"parent-task",Domain:"API",TargetRefs:[]string{"DOMAIN:api.example.test"},
			CompletionCriteria:[]string{"Review API schema security requirements"},
		},
	}
	request,err:=buildAgentAnalysisRequest(task,ModelReference{ProviderID:"provider-1",ModelID:"model-1"},"request-parent",nil,nil,nil,nil,nil)
	if err!=nil { t.Fatalf("buildAgentAnalysisRequest: %v",err) }
	var payload map[string]any
	if err:=json.Unmarshal([]byte(request.Messages[1].Content),&payload);err!=nil { t.Fatal(err) }
	coverage,ok:=payload["coverage_test_cases"].([]any)
	if !ok || len(coverage)!=1 { t.Fatalf("parent Task lost its Coverage ownership: %#v",payload["coverage_test_cases"]) }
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

	planRequest, err := buildAgentPlanRequest(task, model, "request-plan", nil, nil, nil, 1, nil, skill)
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

func TestValidateAgentPlanAcceptsBoundedDelegationAndRelatedMessages(t *testing.T) {
	t.Parallel()
	task := AgentTaskContext{
		Run: RuntimeRun{ID: "run-1", ProjectID: "project-1"},
		AgentRunID: "agent-parent",
		AgentAllowedCapabilities: []string{"api.schema_review", "evidence.read"},
		Task: PlannedTask{
			ID: "task-parent", Domain: "API",
			TargetRefs: []string{"API_ENDPOINT:https://api.example.test/openapi.json"},
		},
		AvailableAgentRoles: []AgentDelegationProfile{{
			Name: "API Evidence Analyst", Domain: "API",
			RequiredCapabilities: []string{"api.schema_review"},
		}},
		RelatedAgentRuns: []AgentRelatedRun{{
			AgentRunID: "agent-peer", Role: "API Evidence Analyst", Status: "RUNNING",
		}},
	}
	plan := agentPlan{
		DelegationRequests: []agentDelegationCall{{
			ChildRole: "API Evidence Analyst",
			Objective: "Review API authorization evidence independently.",
			RequiredCapabilities: []string{"api.schema_review"},
			TargetRefs: []string{"API_ENDPOINT:https://api.example.test/openapi.json"},
			DependencyTaskIDs: []string{},
			ContextReferences: []map[string]any{},
			ExpectedOutput: map[string]any{"schema":"agent_result_v1"},
			ProposedBudget: map[string]int64{
				"max_duration_seconds":60,"max_iterations":1,"max_tool_calls":1,
				"max_model_calls":1,"max_retries":0,"max_concurrency":1,"max_output_bytes":4096,
				"max_cpu_millis":10000,"max_memory_bytes":16777216,"max_disk_bytes":8388608,
			},
			CompletionCriteria: []string{"Return evidence-linked observations."},
		}},
		MessagesToSend: []agentMessageCall{{
			ReceiverAgentRunID: "agent-peer",
			MessageType: AgentMessageProgressUpdate,
			ContentSchema: "agent_message_v1",
			Content: map[string]any{"summary":"A schema parsing limitation was observed."},
			TrustClassification: map[string]any{"claims":"UNVERIFIED","evidence_references":"REFERENCE_ONLY"},
		}},
	}
	if err := validateAgentPlan(task, nil, plan); err != nil {
		t.Fatalf("bounded delegation and related Agent message rejected: %v", err)
	}
}

func TestValidateAgentPlanRejectsDelegationAndMessageEscalation(t *testing.T) {
	t.Parallel()
	task := AgentTaskContext{
		Run: RuntimeRun{ID:"run-1",ProjectID:"project-1"},
		AgentRunID:"agent-parent",
		AgentAllowedCapabilities:[]string{"api.schema_review"},
		Task:PlannedTask{ID:"task-parent",Domain:"API",TargetRefs:[]string{"API_ENDPOINT:https://api.example.test/openapi.json"}},
		AvailableAgentRoles:[]AgentDelegationProfile{{Name:"API Evidence Analyst",Domain:"API",RequiredCapabilities:[]string{"api.schema_review"}}},
		RelatedAgentRuns:[]AgentRelatedRun{{AgentRunID:"agent-peer",Role:"API Evidence Analyst",Status:"RUNNING"}},
	}
	valid := agentDelegationCall{
		ChildRole:"API Evidence Analyst",Objective:"Review API authorization evidence independently.",
		RequiredCapabilities:[]string{"api.schema_review"},
		TargetRefs:[]string{"API_ENDPOINT:https://api.example.test/openapi.json"},
		DependencyTaskIDs:[]string{},ContextReferences:[]map[string]any{},
		ExpectedOutput:map[string]any{"schema":"agent_result_v1"},
		ProposedBudget:map[string]int64{"max_duration_seconds":60,"max_iterations":1,"max_tool_calls":1,"max_model_calls":1,"max_retries":0,"max_concurrency":1,"max_output_bytes":4096,"max_cpu_millis":10000,"max_memory_bytes":16777216,"max_disk_bytes":8388608},
		CompletionCriteria:[]string{"Return evidence-linked observations."},
	}
	cloneValid := func() agentDelegationCall {
		v := valid
		v.ProposedBudget = map[string]int64{}
		for key, value := range valid.ProposedBudget { v.ProposedBudget[key] = value }
		return v
	}
	cases := []struct{name string; plan agentPlan}{
		{name:"unknown role",plan:agentPlan{DelegationRequests:[]agentDelegationCall{{ChildRole:"Unknown Specialist"}}}},
		{name:"capability escalation",plan:agentPlan{DelegationRequests:[]agentDelegationCall{func() agentDelegationCall { v:=cloneValid(); v.RequiredCapabilities=[]string{"builtin.shell"}; return v }()}}},
		{name:"target escalation",plan:agentPlan{DelegationRequests:[]agentDelegationCall{func() agentDelegationCall { v:=cloneValid(); v.TargetRefs=[]string{"DOMAIN:outside.example"}; return v }()}}},
		{name:"negative budget",plan:agentPlan{DelegationRequests:[]agentDelegationCall{func() agentDelegationCall { v:=cloneValid(); v.ProposedBudget["max_tool_calls"]=-1; return v }()}}},
		{name:"unrelated message recipient",plan:agentPlan{MessagesToSend:[]agentMessageCall{{ReceiverAgentRunID:"agent-unrelated",MessageType:AgentMessageProgressUpdate,ContentSchema:"agent_message_v1",Content:map[string]any{"summary":"claim"}}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name,func(t *testing.T){
			if tc.name=="unknown role" { tc.plan.DelegationRequests[0]=cloneValid(); tc.plan.DelegationRequests[0].ChildRole="Unknown Specialist" }
			if err:=validateAgentPlan(task,nil,tc.plan);err==nil { t.Fatal("out-of-scope collaboration request was accepted") }
		})
	}
}

func TestAgentPlanPreservesAllDelegationOutcomesForDynamicReplanning(t *testing.T) {
	t.Parallel()
	results := make([]agentToolResult, 0, 15)
	for index := 0; index < 14; index++ {
		status := "COMPLETED"
		if index == 0 { status = "FAILED" }
		results = append(results, agentToolResult{
			CapabilityKey: "AGENT_DELEGATION",
			DelegationID: fmt.Sprintf("delegation-%02d", index),
			ParentDelegationID: "parent-delegation",
			ChildAgentRunID: fmt.Sprintf("child-agent-%02d", index),
			Status: status,
			EvidenceIDs: []string{fmt.Sprintf("evidence-%02d", index)},
			Output: json.RawMessage(`{"summary":"specialist result"}`),
		})
	}
	results = append(results, agentToolResult{CapabilityKey: "api.schema_review", Status: "COMPLETED"})
	task := AgentTaskContext{
		Run: RuntimeRun{ID: "run-1", ProjectID: "project-1", Objective: "Review authorized API evidence"},
		AgentRunID: "parent-agent",
		Task: PlannedTask{ID: "task-1", Title: "API review", Domain: "API", TargetRefs: []string{"API_ENDPOINT:https://api.example.test/openapi.json"}},
	}
	request, err := buildAgentPlanRequest(task, ModelReference{ProviderID: "provider-1", ModelID: "model-1"},
		"request-replan", nil, nil, nil, 2, results)
	if err != nil { t.Fatalf("buildAgentPlanRequest: %v", err) }
	var payload map[string]any
	if err := json.Unmarshal([]byte(request.Messages[1].Content), &payload); err != nil { t.Fatal(err) }
	constraints, ok := payload["constraints"].([]any)
	if !ok { t.Fatalf("Planner constraints are missing: %#v", payload["constraints"]) }
	constraintText := strings.Join(func() []string {
		values := make([]string, 0, len(constraints))
		for _, value := range constraints { if text, ok := value.(string); ok { values = append(values, text) } }
		return values
	}(), "\n")
	if !strings.Contains(constraintText, "Review delegation_outcomes for every specialist terminal status") ||
		!strings.Contains(constraintText, "do not apply a fixed per-round fanout ceiling") {
		t.Fatal("Planner constraints do not explain complete specialist outcomes and per-round fanout")
	}
	outcomes, ok := payload["delegation_outcomes"].([]any)
	if !ok || len(outcomes) != 14 {
		t.Fatalf("delegation outcome count = %d, want all 14 outcomes", len(outcomes))
	}
	first, ok := outcomes[0].(map[string]any)
	if !ok || first["status"] != "FAILED" || first["delegation_id"] != "delegation-00" {
		t.Fatalf("earliest failed specialist outcome was lost: %#v", outcomes[0])
	}
	evidenceIDs, ok := first["evidence_ids"].([]any)
	if !ok || len(evidenceIDs) != 1 || evidenceIDs[0] != "evidence-00" {
		t.Fatalf("partial Evidence reference missing from dedicated delegation outcomes: %#v", first["evidence_ids"])
	}
	prior, ok := payload["prior_tool_results"].([]any)
	if !ok || len(prior) != 15 {
		t.Fatalf("unconfigured general prior_tool_results count = %d, want all 15 results", len(prior))
	}
}

func TestValidateAgentPlanBoundsSpecialistFanoutByConfiguredAgentBudget(t *testing.T) {
	t.Parallel()
	plan := agentPlan{DelegationRequests: make([]agentDelegationCall, 3)}
	task := AgentTaskContext{Run: RuntimeRun{BudgetPolicy: map[string]int64{"AGENT_COUNT": 2}}}
	if err := validateAgentPlan(task, nil, plan); !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("plan exceeding configured Agent count budget = %v, want ErrBudgetExhausted", err)
	}
}
