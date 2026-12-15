//go:build integration

package runtime

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type mockOllamaMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type mockOllamaRequest struct {
	Model    string               `json:"model"`
	Messages []mockOllamaMessage  `json:"messages"`
	Stream   bool                 `json:"stream"`
}

func newDeterministicOllamaServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/tags":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"models": []map[string]string{{"name": "guiche-integration:latest", "model": "guiche-integration:latest"}},
			})
			return
		case "/api/chat":
			var request mockOllamaRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				http.Error(w, "invalid Ollama request", http.StatusBadRequest)
				return
			}
			if len(request.Messages) < 2 || request.Stream {
				t.Logf("mock Ollama rejected chat envelope: messages=%d stream=%v", len(request.Messages), request.Stream)
				http.Error(w, "unexpected Ollama chat request", http.StatusBadRequest)
				return
			}
			system := request.Messages[0].Content
			user := request.Messages[len(request.Messages)-1].Content
			var response string
			switch {
			case strings.Contains(system, "You are the Guiche AI security assessment Planner."):
				response = `{
					"plan_title":"Authorized API schema assessment",
					"objective":"Review the exact authorized API schema fixture.",
					"reasoning_summary":"The plan is restricted to the exact included API endpoint and a read-only schema review capability.",
					"tasks":[{
						"temp_id":"api-schema-review",
						"title":"Review supplied OpenAPI schema",
						"description":"Parse the user-supplied OpenAPI JSON document and record observed operations and declared security requirements.",
						"domain":"API",
						"target_refs":["API_ENDPOINT:https://api.example.com/openapi.json"],
						"priority":"HIGH",
						"suggested_agent_role":"API_SECURITY_SPECIALIST",
						"dynamic_agent":{
							"proposed_role":"API Schema Assurance Specialist",
							"objective":"Review declared operations and security requirements in the supplied API schema.",
							"domain":"API",
							"input_requirements":["task","authorization_scopes","existing_evidence","coverage_test_cases"],
							"required_capabilities":["api.schema_review"],
							"model_profile":"default",
							"budget_defaults":{"max_model_calls":6,"max_tool_calls":8,"max_iterations":4,"max_duration_seconds":600,"max_output_bytes":524288}
						},
						"required_capabilities":["api.schema_review"],
						"dependencies":[],
						"completion_criteria":["Record declared operations and security requirements from the supplied schema.","Identify untested areas and limitations in the supplied schema."]
					}],
					"coverage_goals":["API"],
					"blocked_questions":[],
					"completion_conditions":["The supplied OpenAPI fixture has been parsed and all criteria have a recorded status."]
				}`
			case strings.Contains(system, "You are a Guiche specialist security Agent executing one bounded Task."):
				var payload struct {
					DecisionRound int `json:"decision_round"`
					ExistingEvidence []struct {
						EvidenceID string `json:"evidence_id"`
					} `json:"existing_evidence"`
					PriorToolResults []struct {
						Status string `json:"status"`
						EvidenceID string `json:"evidence_id"`
					} `json:"prior_tool_results"`
					Task struct {
						TargetRefs []string `json:"target_refs"`
						RequiredCapabilities []string `json:"required_capabilities"`
					} `json:"task"`
				}
				if err := json.Unmarshal([]byte(user), &payload); err != nil || len(payload.ExistingEvidence) == 0 || payload.DecisionRound < 1 {
					t.Logf("mock Ollama rejected Agent context: decode_error=%v existing_evidence=%d decision_round=%d", err, len(payload.ExistingEvidence), payload.DecisionRound)
					http.Error(w, "Agent plan context did not contain test Evidence or a decision round", http.StatusBadRequest)
					return
				}
				var responseJSON []byte
				hasCompletedEvidence := false
				for _, prior := range payload.PriorToolResults {
					if prior.Status == "COMPLETED" && prior.EvidenceID != "" {
						hasCompletedEvidence = true
						break
					}
				}
				if hasCompletedEvidence {
					responseJSON, _ = json.Marshal(map[string]any{
						"reasoning_summary": "The new Tool Evidence answers the assigned schema-review question; no additional approved Capability call is useful for this Task.",
						"capability_calls": []map[string]any{},
						"blocked_reasons": []string{},
					})
				} else {
					responseJSON, _ = json.Marshal(map[string]any{
						"reasoning_summary": "No completed Tool Evidence exists yet; continue with the approved API schema review despite unrelated blocked delegation context.",
						"capability_calls": []map[string]any{{
							"capability_key": "api.schema_review",
							"target_refs": payload.Task.TargetRefs,
							"evidence_ids": []string{payload.ExistingEvidence[0].EvidenceID},
							"parameters": map[string]any{},
						}},
						"blocked_reasons": []string{},
					})
				}
				response = string(responseJSON)
			case strings.Contains(system, "You are the independent Guiche V1.0 Finding Judge."):
				var payload struct {
					Candidates []struct {
						EvidenceIDs []string `json:"evidence_ids"`
					} `json:"candidate_findings"`
				} 
				if err := json.Unmarshal([]byte(user), &payload); err != nil || len(payload.Candidates) != 1 || len(payload.Candidates[0].EvidenceIDs) == 0 {
					t.Logf("mock Ollama rejected Finding Judge context: decode_error=%v candidates=%d first_evidence=%d", err, len(payload.Candidates), func() int { if len(payload.Candidates)>0{return len(payload.Candidates[0].EvidenceIDs)};return 0 }())
					http.Error(w, "Finding Judge context did not contain one candidate with Evidence", http.StatusBadRequest)
					return
				}
				responseJSON, _ := json.Marshal(map[string]any{
					"judgments": []map[string]any{{
						"candidate_index": 0,
						"decision": "NEEDS_REVIEW",
						"reasoning": "The supplied OpenAPI schema does not prove whether the running endpoint enforces authentication. A separately authorized runtime check is required before confirmation.",
						"severity": "LOW",
						"confidence": "HIGH",
						"evidence_ids": payload.Candidates[0].EvidenceIDs,
					}},
				})
				response = string(responseJSON)
			case strings.Contains(system, "You are the Guiche Evidence Analyst for one completed tool-evidence collection phase."):
				var payload struct {
					Task struct {
						ID     string `json:"id"`
						Domain string `json:"domain"`
					} `json:"task"`
					CoverageTestCases []struct {
						TestCaseKey string `json:"test_case_key"`
					} `json:"coverage_test_cases"`
					ToolResults []struct {
						EvidenceID string `json:"evidence_id"`
						Status     string `json:"status"`
					} `json:"tool_results"`
				}
				if err := json.Unmarshal([]byte(user), &payload); err != nil || payload.Task.ID == "" ||
					len(payload.ToolResults) == 0 || len(payload.CoverageTestCases) < 2 {
					t.Logf("mock Ollama rejected Evidence analysis envelope: decode_error=%v task_id=%q tool_results=%d coverage=%d", err, payload.Task.ID, len(payload.ToolResults), len(payload.CoverageTestCases))
					http.Error(w, "Agent analysis context did not contain Tool Evidence", http.StatusBadRequest)
					return
				}
				evidenceID := ""
				for _, result := range payload.ToolResults {
					if result.Status == "COMPLETED" && result.EvidenceID != "" {
						evidenceID = result.EvidenceID
						break
					}
				}
				if evidenceID == "" {
					t.Logf("mock Ollama rejected Evidence analysis results: no completed result with Evidence among %d Tool Results", len(payload.ToolResults))
					http.Error(w, "Agent analysis context did not contain completed Tool Evidence", http.StatusBadRequest)
					return
				}
				responseJSON, _ := json.Marshal(map[string]any{
					"status": "COMPLETED",
					"summary": "The supplied OpenAPI fixture was parsed. A candidate observation was recorded for independent review.",
					"facts": []map[string]any{{
						"statement": "The OpenAPI document declares a GET /profile operation but does not declare an operation or global security requirement.",
						"evidence_ids": []string{evidenceID},
						"confidence": "HIGH",
					}},
					"hypotheses": []any{},
					"candidate_findings": []map[string]any{{
						"title": "API operation has no declared security requirement",
						"domain": "API",
						"category": "AUTHENTICATION",
						"severity": "LOW",
						"confidence": "MEDIUM",
						"description": "The supplied API schema does not declare an authentication or authorization requirement for GET /profile.",
						"impact": "The schema alone cannot establish whether the running endpoint enforces authentication.",
						"remediation": "Verify the endpoint's runtime authentication controls and document the intended security requirement in the API schema.",
						"evidence_ids": []string{evidenceID},
					}},
					"evidence_ids": []string{evidenceID},
					"coverage_updates": []map[string]any{
						{"domain": "API", "test_case_key": payload.CoverageTestCases[0].TestCaseKey, "status": "CANDIDATE_FOUND", "reason": "The schema evidence supports a candidate requiring independent runtime review.", "evidence_id": evidenceID},
						{"domain": "API", "test_case_key": payload.CoverageTestCases[1].TestCaseKey, "status": "BLOCKED", "reason": "No authenticated runtime API test credentials were included in this synthetic fixture.", "evidence_id": ""},
					},
					"limitations": []string{"This test used a synthetic OpenAPI file; it did not contact an API endpoint."},
					"recommendations": []string{"Perform separately authorized runtime authentication testing in the local environment."},
				})
				response = string(responseJSON)
			default:
				t.Errorf("unexpected Ollama system prompt: %s", system)
				http.Error(w, "unexpected system prompt", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": request.Model,
				"message": map[string]string{"content": response},
				"done": true,
				"done_reason": "stop",
				"prompt_eval_count": 120,
				"eval_count": 180,
			})
		default:
			http.NotFound(w, r)
		}
	}))
}

func apiSchemaFixture() []byte {
	return []byte(fmt.Sprintf(`{
		"openapi":"3.0.3",
		"info":{"title":"Guiche Synthetic API","version":"1.0.0"},
		"paths":{
			"/profile":{
				"get":{
					"operationId":"getProfile",
					"responses":{"200":{"description":"Synthetic profile response"}}
				}
			}
		},
		"components":{"securitySchemes":{}}
	}`))
}
