package runtime

import (
	"encoding/json"
	"errors"
	"strings"
)

// decodeDynamicAgentMetadata accepts the current structured metadata and the
// previous JSON-array representation. Profile text remains descriptive data;
// only validated capability/skill fields are used for permissions.
func decodeDynamicAgentMetadata(snapshot *agentProfileSnapshot) error {
	if snapshot == nil {
		return errors.New("Agent Profile snapshot is nil")
	}
	if snapshot.BaseDefinition == "" {
		snapshot.BaseDefinition = snapshot.Name
	}
	raw := strings.TrimSpace(snapshot.DynamicInstructions)
	if raw != "" {
		var metadata struct {
			ProposedRole      string   `json:"proposed_role"`
			Objective         string   `json:"objective"`
			InputRequirements []string `json:"input_requirements"`
		}
		if err := json.Unmarshal([]byte(raw), &metadata); err == nil && len(metadata.InputRequirements) > 0 {
			snapshot.ProposedRole = metadata.ProposedRole
			snapshot.Objective = metadata.Objective
			snapshot.InputRequirements = metadata.InputRequirements
		}
		if len(snapshot.InputRequirements) == 0 {
			var legacy []string
			if err := json.Unmarshal([]byte(raw), &legacy); err == nil {
				snapshot.InputRequirements = legacy
			}
		}
	}
	if !snapshot.IsDynamic {
		if snapshot.ProposedRole == "" {
			snapshot.ProposedRole = snapshot.Name
		}
		if snapshot.Objective == "" {
			snapshot.Objective = snapshot.Description
		}
		if len(snapshot.InputRequirements) == 0 {
			snapshot.InputRequirements = []string{
				"task", "authorization_scopes", "existing_evidence",
				"knowledge_references", "memory_context", "coverage_test_cases",
			}
		}
		return nil
	}
	if snapshot.ProposedRole == "" {
		snapshot.ProposedRole = snapshot.Name
	}
	if snapshot.Objective == "" {
		snapshot.Objective = snapshot.Description
	}
	if len(snapshot.InputRequirements) == 0 {
		return errors.New("dynamic Agent Profile has no validated input requirements")
	}
	return nil
}

func decodeCapabilitySet(raw []byte) ([]string, error) {
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil, err
	}
	if len(values) == 0 {
		return nil, errors.New("Agent Capability snapshot is empty")
	}
	return values, nil
}

func equalStringSets(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	seen := make(map[string]struct{}, len(left))
	for _, value := range left {
		if _, duplicate := seen[value]; duplicate {
			return false
		}
		seen[value] = struct{}{}
	}
	for _, value := range right {
		if _, ok := seen[value]; !ok {
			return false
		}
	}
	return true
}

func agentProfileRequiresInput(snapshot AgentProfileSnapshot, requirement string) bool {
	for _, item := range snapshot.InputRequirements {
		if item == requirement {
			return true
		}
	}
	return false
}
