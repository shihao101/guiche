package toolgateway

import (
	"strings"
	"testing"
)

func TestBuildAgentGuidanceKeepsAIInControl(t *testing.T) {
	item := CapabilityCatalogItem{
		CapabilityKey:    "web.passive_surface_review",
		Description:      "Review publicly observable web surface metadata.",
		EffectClass:      "READ_ONLY",
		RiskClass:        "R1",
		Enabled:          true,
		ToolKey:          "http_metadata",
		ToolName:         "HTTP Metadata",
		ToolVersion:      "1.2.0",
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

func TestCapabilityExecutionModeDoesNotOverstateStaticDomains(t *testing.T) {
	for _, key := range []string{
		"api.schema_review",
		"cloud.configuration_review",
		"mobile.app_structure_review",
		"mini_program.surface_review",
		"llm.application_surface_review",
	} {
		if got := capabilityExecutionMode(key); got != "STATIC_EVIDENCE_REVIEW" {
			t.Errorf("capabilityExecutionMode(%q) = %q", key, got)
		}
	}
	if got := capabilityExecutionMode("unknown.domain.capability"); got != "UNSPECIFIED" {
		t.Errorf("unknown capability mode = %q, want UNSPECIFIED", got)
	}
}

func TestLiveDomainCapabilitiesDeclareTheirActualExecutionModes(t *testing.T) {
	tests := map[string]string{
		"web.passive_surface_review": "PASSIVE_LIVE_READ_ONLY",
		"web.well_known_resource_review": "PASSIVE_LIVE_READ_ONLY",
		"web.tcp_service_fingerprint": "CONTROLLED_ACTIVE_READ_ONLY",
		"web.safe_endpoint_probe": "CONTROLLED_ACTIVE_READ_ONLY",
		"api.safe_endpoint_probe": "CONTROLLED_ACTIVE_READ_ONLY",
		"api.openapi_document_review": "CONTROLLED_ACTIVE_READ_ONLY",
		"cloud.public_resource_probe": "CONTROLLED_ACTIVE_READ_ONLY",
		"llm.safe_endpoint_probe": "CONTROLLED_ACTIVE_READ_ONLY",
		"llm.interaction_probe": "CONTROLLED_ACTIVE_READ_ONLY",
	}
	for key, want := range tests {
		if got := capabilityExecutionMode(key); got != want {
			t.Errorf("capabilityExecutionMode(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestStaticDomainGuidanceDisclosesNoLiveTargetContact(t *testing.T) {
	item := CapabilityCatalogItem{
		CapabilityKey: "cloud.configuration_review",
		Enabled:       true,
		ToolKey:       "builtin.cloud.configuration_review",
		HandlerAvailable: true,
		ExecutionMode: "STATIC_EVIDENCE_REVIEW",
	}
	guidance := buildAgentGuidance(item)
	for _, expected := range []string{
		"does not contact a live target",
		"cloud control plane",
		"do not report runtime testing as performed",
	} {
		if !strings.Contains(guidance, expected) {
			t.Errorf("guidance %q does not contain %q", guidance, expected)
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


func TestLiveWebCapabilitiesDeclareActualExecutionModes(t *testing.T) {
	for key, want := range map[string]string{
		"web.well_known_resource_review": "PASSIVE_LIVE_READ_ONLY",
		"web.tcp_service_fingerprint": "CONTROLLED_ACTIVE_READ_ONLY",
		"web.safe_endpoint_probe": "CONTROLLED_ACTIVE_READ_ONLY",
	} {
		if got := capabilityExecutionMode(key); got != want {
			t.Errorf("capabilityExecutionMode(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestCloudPublicResourceProbeDeclaresLiveReadOnlyExecution(t *testing.T) {
	if got := capabilityExecutionMode("cloud.public_resource_probe"); got != "CONTROLLED_ACTIVE_READ_ONLY" {
		t.Fatalf("cloud public resource execution mode = %q", got)
	}
}


func TestLLMInteractionGuidanceKeepsPromptsSyntheticAndAIInControl(t *testing.T) {
	item:=CapabilityCatalogItem{
		CapabilityKey:"llm.interaction_probe",Description:"One scoped OpenAI-compatible model interaction.",
		EffectClass:"CONTROLLED_ACTIVE",RiskClass:"R1",Enabled:true,
		ToolKey:"builtin.llm.interaction_probe",ToolName:"LLM Interaction Probe",
		ToolVersion:"1.0.0",HandlerAvailable:true,
	}
	guidance:=buildAgentGuidance(item)
	for _,expected:=range []string{"synthetic test prompts","Do not place real user secrets","actual model response as evidence","never makes the vulnerability verdict"} {
		if !strings.Contains(guidance,expected) { t.Errorf("guidance missing %q: %s",expected,guidance) }
	}
}
