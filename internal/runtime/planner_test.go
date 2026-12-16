package runtime

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBuildPlanningModelRequestIncludesExecutableCapabilityInventory(t *testing.T) {
	planning := PlanningContext{
		AvailableCapabilities: []PlanningCapabilityDefinition{{
			Key: "web.tcp_service_fingerprint",
			Name: "TCP service fingerprint",
			Description: "Collect bounded service metadata for an authorized host.",
			Version: "1.0.0",
			EffectClass: "CONTROLLED_ACTIVE",
			RiskClass: "R1",
			ToolKey: "builtin.kali.nmap_tcp_fingerprint",
			ToolCategory: "WEB",
			ToolVersion: "1.0.0",
		}},
	}
	request, err := buildPlanningModelRequest(planning, ModelReference{}, "planning-request")
	if err != nil {
		t.Fatalf("buildPlanningModelRequest: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(request.Messages[1].Content), &payload); err != nil {
		t.Fatalf("decode planning payload: %v", err)
	}
	items, ok := payload["available_capabilities"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("available capability inventory missing: %#v", payload["available_capabilities"])
	}
	item, ok := items[0].(map[string]any)
	if !ok {
		t.Fatalf("capability entry has unexpected type: %#v", items[0])
	}
	for key, want := range map[string]string{
		"key": "web.tcp_service_fingerprint",
		"tool_key": "builtin.kali.nmap_tcp_fingerprint",
		"tool_category": "WEB",
		"tool_version": "1.0.0",
	} {
		if item[key] != want {
			t.Errorf("capability %s = %#v, want %q", key, item[key], want)
		}
	}
	if !strings.Contains(request.Messages[0].Content, "registered Tool key") ||
		!strings.Contains(request.Messages[0].Content, "do not mix unrelated domain capabilities") {
		t.Fatal("Planner system guidance does not explain capability implementation inventory and domain selection")
	}
	if strings.Contains(request.Messages[0].Content, "Every task MUST include the domain's required passive review capability") {
		t.Fatal("Planner must not force a passive scan baseline into every Task")
	}
	constraints, ok := payload["constraints"].([]any)
	if !ok {
		t.Fatalf("planning constraints missing from model payload: %#v", payload["constraints"])
	}
	joinedConstraints := make([]string, 0, len(constraints))
	for _, item := range constraints {
		if value, ok := item.(string); ok {
			joinedConstraints = append(joinedConstraints, value)
		}
	}
	constraintText := strings.Join(joinedConstraints, "\n")
	if !strings.Contains(constraintText, "Passive review is optional") ||
		!strings.Contains(constraintText, "no fixed capability sequence") {
		t.Fatal("Planner payload must explicitly preserve AI-led capability selection without a fixed scan sequence")
	}
}
