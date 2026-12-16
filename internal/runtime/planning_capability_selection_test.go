package runtime

import (
	"fmt"
	"testing"
)

func TestAISelectedCapabilitiesDoNotRequireDomainPassiveBaseline(t *testing.T) {
	for _, capabilities := range [][]string{
		{"web.tcp_service_fingerprint"},
		{"api.authz_logic_probe", "evidence.analysis"},
		{"cloud.identity_relationship_review"},
		{"mobile.deep_link_analysis"},
		{"mini_program.client_api_mapping"},
		{"llm.prompt_boundary_assessment"},
	} {
		if err := validateAISelectedCapabilities(capabilities); err != nil {
			t.Errorf("AI-selected capability set %v was rejected: %v", capabilities, err)
		}
	}
}

func TestAISelectedCapabilitiesHaveNoFixedCountCeiling(t *testing.T) {
	capabilities := make([]string, 40)
	for i := range capabilities {
		capabilities[i] = fmt.Sprintf("general.capability_%d", i)
	}
	if err := validateAISelectedCapabilities(capabilities); err != nil {
		t.Fatalf("large AI-selected capability set was rejected: %v", err)
	}
}

func TestAISelectedCapabilitiesRejectMalformedOrDuplicateKeys(t *testing.T) {
	for _, capabilities := range [][]string{
		{""},
		{" web.valid"},
		{"web.valid", "web.valid"},
	} {
		if err := validateAISelectedCapabilities(capabilities); err == nil {
			t.Errorf("invalid capability set %v was accepted", capabilities)
		}
	}
}
