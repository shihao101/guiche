package runtime

import (
	"encoding/json"
	"testing"

	"github.com/shihao101/guiche/internal/toolgateway"
)

func TestBuildAgentCapabilityCatalogContextFiltersToImmutableAllowlist(t *testing.T) {
	items := []toolgateway.CapabilityCatalogItem{
		{CapabilityKey: "web.passive_surface_review", Name: "Web Passive", AgentGuidance: "single HTTPS GET"},
		{CapabilityKey: "api.safe_endpoint_probe", Name: "API Probe", AgentGuidance: "exact API endpoint"},
		{CapabilityKey: "cloud.configuration_review", Name: "Cloud Review", AgentGuidance: "static evidence only"},
	}
	encoded, err := buildAgentCapabilityCatalogContext(items, []string{
		"api.safe_endpoint_probe",
		"cloud.configuration_review",
		"missing.capability",
	})
	if err != nil {
		t.Fatalf("buildAgentCapabilityCatalogContext: %v", err)
	}
	var payload struct {
		Items []toolgateway.CapabilityCatalogItem `json:"items"`
		Missing []string `json:"missing_capabilities"`
	}
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatalf("decode capability context: %v", err)
	}
	if len(payload.Items) != 2 {
		t.Fatalf("catalog contains %d entries, want only 2 allowlisted entries", len(payload.Items))
	}
	if payload.Items[0].CapabilityKey != "api.safe_endpoint_probe" ||
		payload.Items[1].CapabilityKey != "cloud.configuration_review" {
		t.Fatalf("catalog order or filtering is incorrect: %#v", payload.Items)
	}
	if len(payload.Missing) != 1 || payload.Missing[0] != "missing.capability" {
		t.Fatalf("missing allowlisted capabilities were not surfaced: %#v", payload.Missing)
	}
}

func TestBuildAgentCapabilityCatalogContextDoesNotLeakUnapprovedCapabilities(t *testing.T) {
	encoded, err := buildAgentCapabilityCatalogContext([]toolgateway.CapabilityCatalogItem{
		{CapabilityKey: "web.passive_surface_review", Name: "Allowed"},
		{CapabilityKey: "cloud.configuration_review", Name: "Not allowed"},
	}, []string{"web.passive_surface_review"})
	if err != nil {
		t.Fatal(err)
	}
	if string(encoded) == "" || contains := false; contains {
		t.Fatal("unreachable")
	}
	var payload map[string]any
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatal(err)
	}
	serialized, _ := json.Marshal(payload["items"])
	if string(serialized) == "" || string(serialized) == "null" {
		t.Fatalf("expected a non-empty allowed capability list: %s", serialized)
	}
	if string(serialized) != `[{"capability_key":"web.passive_surface_review","name":"Allowed","description":"","version":"","effect_class":"","risk_class":"","enabled":false,"input_schema":null,"output_schema":null,"handler_available":false,"execution_mode":"","agent_guidance":""}]` {
		t.Fatalf("catalog included unexpected capabilities or data: %s", serialized)
	}
}
