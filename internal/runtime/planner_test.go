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
}
