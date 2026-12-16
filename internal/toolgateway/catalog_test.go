package toolgateway

import (
	"strings"
	"testing"
)

func TestBuildAgentGuidanceKeepsAIInControl(t *testing.T) {
	item := CapabilityCatalogItem{
		CapabilityKey: "web.passive_surface_review",
		Description: "Review publicly observable web surface metadata.",
		EffectClass: "READ_ONLY",
		RiskClass: "R1",
		Enabled: true,
		ToolKey: "http_metadata",
		ToolName: "HTTP Metadata",
		ToolVersion: "1.2.0",
		HandlerAvailable: true,
	}
	guidance := buildAgentGuidance(item)
	for _, expected := range []string{
		"Review publicly observable web surface metadata.",
		"http_metadata",
		"authorization, policy, scope and budget checks",
		"Do not follow a fixed scan sequence",
		"tool output alone is not a vulnerability verdict",
	} {
		if !strings.Contains(guidance, expected) {
			t.Fatalf("guidance %q does not contain %q", guidance, expected)
		}
	}
}

func TestBuildAgentGuidanceMarksUnavailableImplementations(t *testing.T) {
	tests := []struct {
		name string
		item CapabilityCatalogItem
		want string
	}{
		{"disabled", CapabilityCatalogItem{Enabled: false}, "capability is disabled"},
		{"unmapped", CapabilityCatalogItem{Enabled: true}, "no active tool implementation"},
		{"handler missing", CapabilityCatalogItem{Enabled: true, ToolKey: "missing", HandlerAvailable: false}, "no executable handler registered"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := buildAgentGuidance(tt.item); !strings.Contains(got, tt.want) {
				t.Fatalf("guidance %q does not contain %q", got, tt.want)
			}
		})
	}
}
