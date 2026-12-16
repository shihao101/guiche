package runtime

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
)

var errInvalidAgentCreationProposal = errors.New("dynamic Agent creation proposal is invalid")

func validateAgentCreationProposal(planning PlanningContext, task TaskProposal) error {
	proposal := task.DynamicAgent
	if proposal == nil {
		return nil
	}
	if len(proposal.ProposedRole) < 3 ||
		len(proposal.Objective) < 8 ||
		len(proposal.InputRequirements) == 0 ||
		len(proposal.RequiredCapabilities) == 0 {
		return errInvalidAgentCreationProposal
	}
	if strings.TrimSpace(proposal.ProposedRole) != proposal.ProposedRole ||
		strings.TrimSpace(proposal.Objective) != proposal.Objective ||
		strings.TrimSpace(proposal.Domain) != strings.ToUpper(strings.TrimSpace(task.Domain)) {
		return errInvalidAgentCreationProposal
	}
	switch strings.ToLower(strings.TrimSpace(proposal.ModelProfile)) {
	case "", "default":
	default:
		return fmt.Errorf("%w: unsupported model profile", errInvalidAgentCreationProposal)
	}

	var base *AgentProfileDefinition
	for index := range planning.AvailableAgentProfiles {
		candidate := &planning.AvailableAgentProfiles[index]
		if candidate.Name == task.SuggestedAgentRole {
			base = candidate
			break
		}
	}
	if base == nil || base.IsDynamic {
		return fmt.Errorf("%w: a dynamic profile must inherit from an enabled base Definition", errInvalidAgentCreationProposal)
	}
	domain := strings.ToUpper(strings.TrimSpace(task.Domain))
	if base.Domain != "GENERAL" && base.Domain != domain {
		return fmt.Errorf("%w: base Definition does not support the Task domain", errInvalidAgentCreationProposal)
	}

	baseCapabilities := stringSet(base.RequestedCapabilities)
	taskCapabilities := stringSet(task.RequiredCapabilities)
	profileCapabilities := stringSet(proposal.RequiredCapabilities)
	if len(profileCapabilities) != len(proposal.RequiredCapabilities) ||
		len(taskCapabilities) != len(task.RequiredCapabilities) ||
		len(profileCapabilities) != len(taskCapabilities) {
		return fmt.Errorf("%w: Capability lists must be unique and cover exactly the Task requirements", errInvalidAgentCreationProposal)
	}
	for capability := range taskCapabilities {
		if _, allowed := profileCapabilities[capability]; !allowed {
			return fmt.Errorf("%w: dynamic profile omitted a required Task Capability", errInvalidAgentCreationProposal)
		}
		if _, allowed := baseCapabilities[capability]; !allowed {
			return fmt.Errorf("%w: dynamic profile cannot exceed its base Definition capabilities", errInvalidAgentCreationProposal)
		}
	}

	seenInputs := make(map[string]struct{}, len(proposal.InputRequirements))
	for _, requirement := range proposal.InputRequirements {
		value := strings.TrimSpace(requirement)
		if value == "" || value != requirement {
			return errInvalidAgentCreationProposal
		}
		if _, duplicate := seenInputs[value]; duplicate {
			return fmt.Errorf("%w: duplicate input requirement", errInvalidAgentCreationProposal)
		}
		seenInputs[value] = struct{}{}
	}

	for key, requested := range proposal.BudgetDefaults {
		if !isDynamicAgentProfileBudgetKey(key) || requested < 0 {
			return fmt.Errorf("%w: dynamic profile contains an unknown or negative resource budget", errInvalidAgentCreationProposal)
		}
	}
	for _, r := range []rune(proposal.ProposedRole) {
		if unicode.IsControl(r) {
			return errInvalidAgentCreationProposal
		}
	}
	return nil
}


func isDynamicAgentProfileBudgetKey(key string) bool {
	switch key {
	case "max_duration_seconds", "max_iterations", "max_tool_calls", "max_model_calls",
		"max_retries", "max_concurrency", "max_output_bytes", "max_cpu_millis",
		"max_memory_bytes", "max_disk_bytes", "max_model_tokens_per_call",
		"max_plan_output_tokens", "max_analysis_output_tokens":
		return true
	default:
		return false
	}
}

func dynamicAgentProfileIdentity(runID, taskID string, proposal AgentCreationProposal) (name, creationKey string, err error) {
	payload := struct {
		RunID      string                `json:"run_id"`
		TaskID     string                `json:"task_id"`
		Proposal   AgentCreationProposal `json:"proposal"`
	}{RunID: runID, TaskID: taskID, Proposal: proposal}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", "", fmt.Errorf("encode dynamic Agent profile identity: %w", err)
	}
	hash := sha256.Sum256(encoded)
	creationKey = fmt.Sprintf("%x", hash[:])
	slug := roleSlug(proposal.ProposedRole)
	if len(slug) > 32 {
		slug = slug[:32]
	}
	name = "DYN_" + slug + "_" + creationKey[:12]
	return name, creationKey, nil
}

func roleSlug(value string) string {
	var builder strings.Builder
	separator := false
	for _, r := range strings.ToUpper(value) {
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			builder.WriteRune(r)
			separator = false
			continue
		}
		if !separator && builder.Len() > 0 {
			builder.WriteByte('_')
			separator = true
		}
	}
	return strings.Trim(builder.String(), "_")
}

func stringSet(values []string) map[string]struct{} {
	result := make(map[string]struct{}, len(values))
	for _, value := range values {
		normalized := strings.TrimSpace(value)
		if normalized != "" {
			result[normalized] = struct{}{}
		}
	}
	return result
}

func dynamicProfileCapabilities(proposal AgentCreationProposal) []string {
	result := append([]string(nil), proposal.RequiredCapabilities...)
	sort.Strings(result)
	return result
}
