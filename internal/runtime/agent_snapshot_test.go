package runtime

import (
	"testing"
)

func TestDecodeDynamicAgentMetadataStructured(t *testing.T) {
	t.Parallel()
	snapshot := agentProfileSnapshot{
		ID: "profile-id",
		Name: "dyn-web-specialist",
		Version: "1.0.0-dynamic",
		IsDynamic: true,
		BaseDefinition: "WEB_SECURITY_SPECIALIST",
		DynamicInstructions: `{"proposed_role":"Cookie Scope Specialist","objective":"Review cookie scope and session boundaries","input_requirements":["task","existing_evidence","coverage_test_cases"]}`,
		RequiredCapabilities: []string{"web.passive_surface_review"},
		AllowedSkills: []string{"web-session-review"},
	}
	if err := decodeDynamicAgentMetadata(&snapshot); err != nil {
		t.Fatalf("decodeDynamicAgentMetadata: %v", err)
	}
	if snapshot.BaseDefinition != "WEB_SECURITY_SPECIALIST" ||
		snapshot.ProposedRole != "Cookie Scope Specialist" ||
		snapshot.Objective != "Review cookie scope and session boundaries" {
		t.Fatalf("unexpected dynamic Agent metadata: %+v", snapshot)
	}
	if len(snapshot.InputRequirements) != 3 {
		t.Fatalf("input requirements = %#v", snapshot.InputRequirements)
	}
}

func TestDecodeDynamicAgentMetadataLegacyAndStaticProfiles(t *testing.T) {
	t.Parallel()
	legacy := agentProfileSnapshot{
		Name: "legacy-dynamic", IsDynamic: true,
		DynamicInstructions: `["task","existing_evidence"]`,
	}
	if err := decodeDynamicAgentMetadata(&legacy); err != nil {
		t.Fatalf("decode legacy metadata: %v", err)
	}
	if len(legacy.InputRequirements) != 2 {
		t.Fatalf("legacy input requirements = %#v", legacy.InputRequirements)
	}

	static := agentProfileSnapshot{Name: "WEB_SECURITY_SPECIALIST", Description: "Base Web security role"}
	if err := decodeDynamicAgentMetadata(&static); err != nil {
		t.Fatalf("decode static metadata: %v", err)
	}
	if static.ProposedRole != static.Name || static.Objective != static.Description ||
		!agentProfileRequiresInput(AgentProfileSnapshot{InputRequirements: static.InputRequirements}, "coverage_test_cases") {
		t.Fatalf("static Agent default metadata was not populated: %+v", static)
	}
}

func TestDecodeDynamicAgentMetadataFailsClosedForMissingRequirements(t *testing.T) {
	t.Parallel()
	snapshot := agentProfileSnapshot{Name: "dynamic-without-inputs", IsDynamic: true}
	if err := decodeDynamicAgentMetadata(&snapshot); err == nil {
		t.Fatal("dynamic Agent without validated input requirements must be rejected")
	}
}

func TestEqualStringSetsIgnoresOrderAndRejectsDuplicates(t *testing.T) {
	t.Parallel()
	if !equalStringSets([]string{"web.passive_surface_review", "web.tcp_service_fingerprint"},
		[]string{"web.tcp_service_fingerprint", "web.passive_surface_review"}) {
		t.Fatal("set comparison must ignore order")
	}
	if equalStringSets([]string{"web.passive_surface_review", "web.passive_surface_review"},
		[]string{"web.passive_surface_review", "web.passive_surface_review"}) {
		t.Fatal("duplicated Capability entries must not be accepted as a set")
	}
}
