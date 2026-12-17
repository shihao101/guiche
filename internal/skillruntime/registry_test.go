package skillruntime

import (
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
)


func TestRegistryResourceBudgetsAreOperatorConfigurable(t *testing.T) {
	source := fstest.MapFS{}
	allowed := make([]string, 0, 9)
	capabilities := make([]string, 0, 9)
	for i := 0; i < 9; i++ {
		name := fmt.Sprintf("test-skill-%d", i)
		capability := fmt.Sprintf("web.test_capability_%d", i)
		allowed = append(allowed, name)
		capabilities = append(capabilities, capability)
		raw := fmt.Sprintf("---\nname: %s\ndescription: Test Skill\ndomain: WEB\ncapability: %s\nversion: 1.0.0\n---\nGuidance %d.\n", name, capability, i)
		source["builtin/"+name+"/SKILL.md"] = &fstest.MapFile{Data: []byte(raw)}
	}
	unlimited, err := NewRegistryWithLimits(source, RegistryLimits{})
	if err != nil { t.Fatalf("unlimited registry: %v", err) }
	guidance, err := unlimited.LoadForAgent(allowed, "WEB", capabilities)
	if err != nil || !strings.Contains(guidance, "Guidance 8") {
		t.Fatalf("unlimited Skill count was rejected: err=%v", err)
	}
	countLimited, err := NewRegistryWithLimits(source, RegistryLimits{MaxSkillsPerAgent: 1})
	if err != nil { t.Fatal(err) }
	if _, err := countLimited.LoadForAgent(allowed, "WEB", capabilities); err == nil {
		t.Fatal("configured Skill count budget was not enforced")
	}
	fileLimited, err := NewRegistryWithLimits(source, RegistryLimits{MaxSkillFileBytes: 1})
	if err == nil || fileLimited != nil {
		t.Fatal("configured Skill file budget was not enforced")
	}
	contextLimited, err := NewRegistryWithLimits(source, RegistryLimits{MaxSkillContextBytes: 1})
	if err != nil { t.Fatal(err) }
	if _, err := contextLimited.LoadForAgent(allowed[:1], "WEB", capabilities[:1]); err == nil {
		t.Fatal("configured Skill context budget was not enforced")
	}
}

func TestRegistryLimitsFromEnvironmentPreservesUnlimitedZero(t *testing.T) {
	t.Setenv("GQ_SKILL_MAX_FILE_BYTES", "0")
	t.Setenv("GQ_SKILL_MAX_CONTEXT_BYTES", "0")
	t.Setenv("GQ_SKILL_MAX_PER_AGENT", "0")
	t.Setenv("GQ_SKILL_MAX_ARCHIVE_BYTES", "0")
	t.Setenv("GQ_SKILL_MAX_UNPACKED_BYTES", "0")
	t.Setenv("GQ_SKILL_MAX_FILES", "0")
	t.Setenv("GQ_SKILL_MAX_PATH_DEPTH", "0")
	limits, err := RegistryLimitsFromEnvironment()
	if err != nil { t.Fatal(err) }
	if limits != (RegistryLimits{}) { t.Fatalf("zero Skill budgets were not preserved: %#v", limits) }
}

func TestBuiltinRegistryLoadsDomainSkills(t *testing.T) {
	registry, err := NewBuiltinRegistry()
	if err != nil {
		t.Fatalf("NewBuiltinRegistry: %v", err)
	}
	if len(registry.Names()) != 15 {
		t.Fatalf("loaded %d Skills, want 15: %#v", len(registry.Names()), registry.Names())
	}
	context, err := registry.LoadForAgent(
		[]string{"web-passive-surface-review", "evidence-analysis"},
		"WEB",
		[]string{"web.passive_surface_review", "evidence.analysis"},
	)
	if err != nil {
		t.Fatalf("LoadForAgent: %v", err)
	}
	for _, phrase := range []string{"Web Passive Surface Review", "Evidence Analysis", "not authorization"} {
		if !strings.Contains(strings.ToLower(context), strings.ToLower(phrase)) {
			t.Errorf("Skill context missing %q", phrase)
		}
	}
	if strings.Contains(context, "API Schema Review") {
		t.Fatal("Skill Registry leaked a Skill outside the Agent allowlist")
	}
}

func TestWebWellKnownResourceSkillIsBoundToItsCapability(t *testing.T) {
	registry,err:=NewBuiltinRegistry()
	if err!=nil{t.Fatal(err)}
	guidance,err:=registry.LoadForAgent(
		[]string{"web-well-known-resource-review"},
		"WEB",
		[]string{"web.well_known_resource_review"},
	)
	if err!=nil{t.Fatalf("LoadForAgent: %v",err)}
	for _,phrase:=range []string{"security.txt","robots.txt","sitemap.xml","one HTTPS GET to one fixed path per invocation","No redirects","raw resource content"}{
		if !strings.Contains(strings.ToLower(guidance),strings.ToLower(phrase)){
			t.Errorf("well-known resource Skill missing %q",phrase)
		}
	}
	withoutCapability,err:=registry.LoadForAgent(
		[]string{"web-well-known-resource-review"},"WEB",[]string{"web.passive_surface_review"},
	)
	if err!=nil{t.Fatal(err)}
	if withoutCapability!=""{t.Fatal("well-known resource Skill loaded without its exact capability")}
}

func TestAPISafeEndpointProbeSkillDefinesAISelectedReadOnlyMethods(t *testing.T) {
	registry, err := NewBuiltinRegistry()
	if err != nil { t.Fatal(err) }
	guidance, err := registry.LoadForAgent(
		[]string{"api-safe-endpoint-probe"},
		"API",
		[]string{"api.safe_endpoint_probe"},
	)
	if err != nil { t.Fatalf("LoadForAgent: %v",err) }
	for _, phrase := range []string{"One HTTPS GET, HEAD or OPTIONS request only","No credentials","redirect following","route discovery","exact API_ENDPOINT"} {
		if !strings.Contains(strings.ToLower(guidance),strings.ToLower(phrase)) {
			t.Errorf("API probe Skill missing %q",phrase)
		}
	}
	withoutCapability, err := registry.LoadForAgent(
		[]string{"api-safe-endpoint-probe"},"API",[]string{"api.schema_review"},
	)
	if err != nil { t.Fatal(err) }
	if withoutCapability != "" { t.Fatal("API probe Skill must not load without its capability") }
}


func TestLLMSafeEndpointProbeSkillDefinesAISelectedReadOnlyMethods(t *testing.T) {
	registry, err := NewBuiltinRegistry()
	if err != nil { t.Fatal(err) }
	guidance, err := registry.LoadForAgent(
		[]string{"llm-safe-endpoint-probe"},
		"LLM",
		[]string{"llm.safe_endpoint_probe"},
	)
	if err != nil { t.Fatalf("LoadForAgent: %v", err) }
	for _, phrase := range []string{"GET, HEAD or OPTIONS", "LLM_ENDPOINT", "No credentials", "does not send prompts", "not a mandatory workflow"} {
		if !strings.Contains(strings.ToLower(guidance), strings.ToLower(phrase)) {
			t.Errorf("LLM endpoint probe Skill missing %q", phrase)
		}
	}
	withoutCapability, err := registry.LoadForAgent(
		[]string{"llm-safe-endpoint-probe"}, "LLM", []string{"llm.application_surface_review"},
	)
	if err != nil { t.Fatal(err) }
	if withoutCapability != "" { t.Fatal("LLM probe Skill must not load without its exact capability") }
}

func TestWebTCPFingerprintSkillProvidesAISelectedParameterGuidance(t *testing.T) {
	registry, err := NewBuiltinRegistry()
	if err != nil { t.Fatal(err) }
	guidance, err := registry.LoadForAgent(
		[]string{"web-tcp-service-fingerprint"},
		"WEB",
		[]string{"web.tcp_service_fingerprint"},
	)
	if err != nil { t.Fatalf("LoadForAgent: %v", err) }
	for _, phrase := range []string{"ports", "service_detection", "timing_template", "No UDP", "cannot grant authorization"} {
		if !strings.Contains(strings.ToLower(guidance), strings.ToLower(phrase)) {
			t.Errorf("TCP fingerprint Skill guidance missing %q", phrase)
		}
	}
	withoutCapability, err := registry.LoadForAgent(
		[]string{"web-tcp-service-fingerprint"}, "WEB", []string{"web.passive_surface_review"},
	)
	if err != nil { t.Fatal(err) }
	if withoutCapability != "" { t.Fatal("TCP Skill must not be injected when its Capability is not allowed") }
	if strings.Contains(guidance, "tcp-top100") || strings.Contains(guidance, "tcp-top1000") {
		t.Fatal("TCP Skill must not prescribe fixed scan profiles")
	}
}

func TestSkillRegistryRejectsUnknownOrMismatchedAllowlist(t *testing.T) {
	registry, err := NewBuiltinRegistry()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, domain string
		allowed []string
		capabilities []string
	}{
		{name: "unknown skill", domain: "WEB", allowed: []string{"custom-shell"}},
		{name: "wrong domain", domain: "WEB", allowed: []string{"api-schema-review"}, capabilities: []string{"api.schema_review"}},
		{name: "capability not declared", domain: "WEB", allowed: []string{"web-passive-surface-review"}},
		{name: "duplicate", domain: "WEB", allowed: []string{"evidence-analysis", "evidence-analysis"}, capabilities: []string{"evidence.analysis"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := registry.LoadForAgent(test.allowed, test.domain, test.capabilities)
			if test.name == "capability not declared" {
				if err != nil {
					t.Fatalf("allowlisted but unused Skill should be omitted, not treated as invalid: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("invalid Skill allowlist was accepted")
			}
		})
	}
}

func TestParseSkillRejectsUnsafeOrMalformedFrontMatter(t *testing.T) {
	tests := []struct {
		name string
		raw string
	}{
		{name: "missing front matter", raw: "# no metadata"},
		{name: "unknown field", raw: "---\nname: test\ndescription: demo\ndomain: WEB\ncapability: web.review\nexec: true\n---\nbody"},
		{name: "duplicate field", raw: "---\nname: test\nname: other\ndescription: demo\ndomain: WEB\ncapability: web.review\n---\nbody"},
		{name: "unsupported domain", raw: "---\nname: test\ndescription: demo\ndomain: UNKNOWN\ncapability: web.review\n---\nbody"},
		{name: "empty body", raw: "---\nname: test\ndescription: demo\ndomain: WEB\ncapability: web.review\n---\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := parseSkill("test/SKILL.md", []byte(test.raw), 0); err == nil {
				t.Fatal("invalid Skill document was accepted")
			}
		})
	}
}

func TestSkillContextRequiresMatchingCapabilityAndDomain(t *testing.T) {
	source := fstest.MapFS{
		"builtin/web/SKILL.md": {
			Data: []byte("---\nname: web-safe-review\ndescription: Bounded Web review guidance.\ndomain: WEB\ncapability: web.passive_surface_review\n---\nReview only authorized evidence."),
		},
	}
	registry, err := NewRegistry(source)
	if err != nil {
		t.Fatalf("NewRegistry: %v", err)
	}
	if _, err := registry.LoadForAgent([]string{"web-safe-review"}, "API", []string{"web.passive_surface_review"}); err == nil {
		t.Fatal("cross-domain Skill use must be rejected")
	}
	context, err := registry.LoadForAgent([]string{"web-safe-review"}, "WEB", []string{"api.schema_review"})
	if err != nil {
		t.Fatalf("an allowlisted but unused Skill should be omitted: %v", err)
	}
	if context != "" {
		t.Fatalf("Skill without its declared Capability must not be injected: %q", context)
	}
}


func TestAPIOpenAPILiveReviewSkillIsBoundToItsCapability(t *testing.T) {
	registry, err := NewBuiltinRegistry()
	if err != nil { t.Fatal(err) }
	guidance, err := registry.LoadForAgent(
		[]string{"api-openapi-live-review"},
		"API",
		[]string{"api.openapi_document_review"},
	)
	if err != nil { t.Fatalf("LoadForAgent: %v", err) }
	for _, phrase := range []string{"unauthenticated HTTPS GET", "No redirects", "Documented paths", "not a vulnerability verdict"} {
		if !strings.Contains(strings.ToLower(guidance), strings.ToLower(phrase)) {
			t.Errorf("live OpenAPI Skill missing %q", phrase)
		}
	}
	withoutCapability, err := registry.LoadForAgent(
		[]string{"api-openapi-live-review"}, "API", []string{"api.safe_endpoint_probe"},
	)
	if err != nil { t.Fatal(err) }
	if withoutCapability != "" {
		t.Fatal("live OpenAPI Skill must not load without its exact capability")
	}
}

func TestCloudPublicResourceSkillIsBoundToItsCapability(t *testing.T) {
	registry, err := NewBuiltinRegistry()
	if err != nil { t.Fatal(err) }
	guidance, err := registry.LoadForAgent(
		[]string{"cloud-public-resource-probe"},
		"CLOUD",
		[]string{"cloud.public_resource_probe"},
	)
	if err != nil { t.Fatalf("LoadForAgent: %v", err) }
	for _, phrase := range []string{"CLOUD_RESOURCE_ENDPOINT", "Range: bytes=0-0", "No credentials", "does not establish that an entire bucket/container is public"} {
		if !strings.Contains(strings.ToLower(guidance), strings.ToLower(phrase)) {
			t.Errorf("Cloud Skill missing %q", phrase)
		}
	}
	withoutCapability, err := registry.LoadForAgent(
		[]string{"cloud-public-resource-probe"}, "CLOUD", []string{"cloud.configuration_review"},
	)
	if err != nil { t.Fatal(err) }
	if withoutCapability != "" { t.Fatal("Cloud live Skill loaded without its exact capability") }
}

func TestWebSafeEndpointProbeSkillIsBoundToItsCapability(t *testing.T) {
	registry, err := NewBuiltinRegistry()
	if err != nil { t.Fatal(err) }
	guidance, err := registry.LoadForAgent(
		[]string{"web-safe-endpoint-probe"}, "WEB", []string{"web.safe_endpoint_probe"},
	)
	if err != nil { t.Fatalf("LoadForAgent: %v", err) }
	for _, phrase := range []string{"GET, HEAD or OPTIONS", "one exact HTTPS WEB_ENDPOINT", "No credentials", "No redirects", "not as a vulnerability verdict"} {
		if !strings.Contains(strings.ToLower(guidance), strings.ToLower(phrase)) {
			t.Errorf("Web endpoint Skill missing %q", phrase)
		}
	}
	withoutCapability, err := registry.LoadForAgent(
		[]string{"web-safe-endpoint-probe"}, "WEB", []string{"web.passive_surface_review"},
	)
	if err != nil { t.Fatal(err) }
	if withoutCapability != "" { t.Fatal("Web endpoint Skill must not load without its exact capability") }
}


func TestLLMAuthenticatedInteractionSkillIsOptionalAndCapabilityBound(t *testing.T) {
	registry,err:=NewBuiltinRegistry()
	if err!=nil { t.Fatalf("NewBuiltinRegistry: %v",err) }
	guidance,err:=registry.LoadForAgent(
		[]string{"llm-authenticated-interaction-probe"},
		"LLM",
		[]string{"llm.interaction_probe"},
	)
	if err!=nil { t.Fatalf("LoadForAgent: %v",err) }
	for _,phrase:=range []string{"synthetic prompts","Test Identity","tool-call requests","never executed","not a required stage"} {
		if !strings.Contains(strings.ToLower(guidance),strings.ToLower(phrase)) {
			t.Errorf("LLM interaction Skill missing %q",phrase)
		}
	}
	withoutCapability,err:=registry.LoadForAgent(
		[]string{"llm-authenticated-interaction-probe"},
		"LLM",
		[]string{"llm.safe_endpoint_probe"},
	)
	if err!=nil { t.Fatal(err) }
	if withoutCapability!="" { t.Fatal("LLM interaction Skill loaded without its exact capability") }
}
