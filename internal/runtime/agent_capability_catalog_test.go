package runtime

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/shihao101/guiche/internal/toolgateway"
)

func TestBuildAgentCapabilityCatalogContextFiltersToImmutableAllowlist(t *testing.T) {
	items := []toolgateway.CapabilityCatalogItem{
		{CapabilityKey: "web.passive_surface_review", Name: "Web Passive", AgentGuidance: "single HTTPS GET"},
		{CapabilityKey: "api.safe_endpoint_probe", Name: "API Probe", AgentGuidance: "exact API endpoint", InputSchema: json.RawMessage(`{"type":"object","required":["endpoint"]}`), OutputSchema: json.RawMessage(`{"type":"object","required":["status_code"]}`)},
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
	if string(payload.Items[0].InputSchema) != `{"type":"object","required":["endpoint"]}` ||
		string(payload.Items[0].OutputSchema) != `{"type":"object","required":["status_code"]}` {
		t.Fatalf("JSON Schema contracts were not preserved for the AI: %#v", payload.Items[0])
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
	var payload map[string]any
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "cloud.configuration_review") {
		t.Fatalf("unapproved capability leaked into the Agent catalog: %s", encoded)
	}
	if !strings.Contains(string(encoded), "web.passive_surface_review") {
		t.Fatalf("approved capability missing from the Agent catalog: %s", encoded)
	}
}
