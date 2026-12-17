package toolgateway

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type CapabilityCatalogItem struct {
	CapabilityKey    string          `json:"capability_key"`
	Name             string          `json:"name"`
	Description      string          `json:"description"`
	Version          string          `json:"version"`
	EffectClass      string          `json:"effect_class"`
	RiskClass        string          `json:"risk_class"`
	Enabled          bool            `json:"enabled"`
	InputSchema      json.RawMessage `json:"input_schema"`
	OutputSchema     json.RawMessage `json:"output_schema"`
	ToolKey          string          `json:"tool_key,omitempty"`
	ToolName         string          `json:"tool_name,omitempty"`
	ToolCategory     string          `json:"tool_category,omitempty"`
	ToolVersion      string          `json:"tool_version,omitempty"`
	HandlerAvailable bool            `json:"handler_available"`
	ExecutionMode    string          `json:"execution_mode"`
	AgentGuidance    string          `json:"agent_guidance"`
}

// ListCapabilityCatalog returns the persisted capability-to-tool contract and
// reports whether this API process has a matching executable handler registered.
func (s *Service) ListCapabilityCatalog(ctx context.Context) ([]CapabilityCatalogItem, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT capability.capability_key,capability.name,capability.description,capability.version,
		       capability.effect_class,capability.risk_class,capability.enabled,
		       capability.input_schema,capability.output_schema,
		       COALESCE(tool.tool_key,''),COALESCE(tool.name,''),COALESCE(tool.category,''),COALESCE(implementation.version,'')
		FROM capabilities capability
		LEFT JOIN LATERAL (
			SELECT version.tool_id,version.version
			FROM capability_tools mapping
			JOIN tool_versions version ON version.id=mapping.tool_version_id AND version.status='ACTIVE'
			JOIN tools candidate ON candidate.id=version.tool_id AND candidate.enabled=TRUE
			WHERE mapping.capability_id=capability.id
			ORDER BY version.created_at DESC,candidate.tool_key
			LIMIT 1
		) implementation ON TRUE
		LEFT JOIN tools tool ON tool.id=implementation.tool_id
		ORDER BY capability.name,capability.capability_key
	`)
	if err != nil {
		return nil, fmt.Errorf("list capability catalog: %w", err)
	}
	defer rows.Close()

	items := make([]CapabilityCatalogItem, 0)
	for rows.Next() {
		var item CapabilityCatalogItem
		if err := rows.Scan(
			&item.CapabilityKey, &item.Name, &item.Description, &item.Version,
			&item.EffectClass, &item.RiskClass, &item.Enabled, &item.InputSchema, &item.OutputSchema, &item.ToolKey,
			&item.ToolName, &item.ToolCategory, &item.ToolVersion,
		); err != nil {
			return nil, fmt.Errorf("scan capability catalog: %w", err)
		}
		if item.ToolKey != "" {
			_, item.HandlerAvailable = s.registry.Get(item.ToolKey)
		}
		item.ExecutionMode = capabilityExecutionMode(item.CapabilityKey)
		item.AgentGuidance = buildAgentGuidance(item)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate capability catalog: %w", err)
	}
	return items, nil
}

// buildAgentGuidance exposes the registered capability as decision support for
// the LLM. It deliberately does not prescribe an assessment sequence: the AI
// chooses whether and when to use a capability based on the target and evidence.
func buildAgentGuidance(item CapabilityCatalogItem) string {
	var parts []string
	if description := strings.TrimSpace(item.Description); description != "" {
		parts = append(parts, "Purpose: "+description)
	}
	if item.ToolKey != "" {
		parts = append(parts, fmt.Sprintf("Implementation: %s (%s), version %s.", item.ToolName, item.ToolKey, item.ToolVersion))
	} else {
		parts = append(parts, "Implementation: no active tool version is mapped.")
	}
	parts = append(parts, fmt.Sprintf("Effect class: %s; risk class: %s.", item.EffectClass, item.RiskClass))
	if item.ExecutionMode != "" && item.ExecutionMode != "UNSPECIFIED" {
		parts = append(parts, "Execution mode: "+item.ExecutionMode+".")
	}
	if item.CapabilityKey == "llm.interaction_probe" {
		parts = append(parts, "Runtime guidance: use only synthetic test prompts and data deliberately created for this assessment. Do not place real user secrets, unrelated conversation history or production personal data in the prompt. Inspect the actual model response as evidence and decide whether further targeted tests are justified; the Tool never makes the vulnerability verdict.")
	}
	if item.ExecutionMode == "STATIC_EVIDENCE_REVIEW" {
		parts = append(parts, "This capability reviews evidence already attached to this project. It does not contact a live target, cloud control plane, mobile device, mini-program runtime or LLM endpoint; do not report runtime testing as performed.")
	}
	if !item.Enabled {
		parts = append(parts, "Availability: capability is disabled; do not request execution.")
	} else if item.ToolKey == "" {
		parts = append(parts, "Availability: no active tool implementation is mapped; do not claim this capability was executed.")
	} else if !item.HandlerAvailable {
		parts = append(parts, "Availability: this API process has no executable handler registered; do not request execution on this worker.")
	} else {
		parts = append(parts, "Availability: executable handler is registered; normal authorization, policy, scope and budget checks still apply at execution time.")
	}
	parts = append(parts,
		"Decision guidance: independently decide whether this capability is relevant to the current target and unanswered assessment questions. Do not follow a fixed scan sequence or invoke it merely because it is listed.",
		"Before requesting execution, derive parameters from the current task, authorized target scope and available evidence. After execution, inspect the returned evidence and decide the next action; tool output alone is not a vulnerability verdict.",
	)
	return strings.Join(parts, " ")
}

// capabilityExecutionMode describes what the registered handler actually does.
// Unknown capabilities remain explicitly unspecified rather than being advertised
// as live testing based on their domain label alone.
func capabilityExecutionMode(capabilityKey string) string {
	switch capabilityKey {
	case "web.passive_surface_review", "web.well_known_resource_review":
		return "PASSIVE_LIVE_READ_ONLY"
	case "web.safe_endpoint_probe":
		return "CONTROLLED_ACTIVE_READ_ONLY"
	case "web.tcp_service_fingerprint", "web.udp_service_fingerprint":
		return "CONTROLLED_ACTIVE_READ_ONLY"
	case "api.safe_endpoint_probe", "api.openapi_document_review", "cloud.public_resource_probe",
		"cloud.api_endpoint_probe", "mobile.backend_endpoint_probe",
		"mini_program.backend_endpoint_probe", "llm.safe_endpoint_probe", "llm.interaction_probe":
		return "CONTROLLED_ACTIVE_READ_ONLY"
	case "api.schema_review", "cloud.configuration_review", "mobile.app_structure_review",
		"mini_program.surface_review", "llm.application_surface_review":
		return "STATIC_EVIDENCE_REVIEW"
	default:
		return "UNSPECIFIED"
	}
}
