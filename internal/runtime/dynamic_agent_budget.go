package runtime

import "fmt"

// applyDynamicAgentBudgetOverrides applies model-proposed defaults without
// treating a base profile's defaults as hard ceilings. Explicit positive
// operator budgets remain authoritative; zero means no configured ceiling.
func applyDynamicAgentBudgetOverrides(baseDefaults, operatorDefaults, requested map[string]int64) (map[string]int64, error) {
	result := make(map[string]int64, len(baseDefaults)+len(requested))
	for key, value := range baseDefaults {
		result[key] = value
	}
	for key, value := range requested {
		if !isDynamicAgentProfileBudgetKey(key) || value < 0 {
			return nil, fmt.Errorf("unknown or negative resource budget %q", key)
		}
		if ceiling, configured := operatorDefaults[key]; configured && ceiling > 0 && value > ceiling {
			return nil, fmt.Errorf("requested %s budget %d exceeds operator-configured ceiling %d", key, value, ceiling)
		}
		result[key] = value
	}
	return result, nil
}
