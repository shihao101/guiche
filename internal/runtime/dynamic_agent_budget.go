package runtime

import "fmt"

// applyDynamicAgentBudgetOverrides keeps resource ceilings exclusively
// operator-controlled. Built-in Profile defaults and model-proposed values
// never create a ceiling; an omitted or zero Operator value means unlimited.
func applyDynamicAgentBudgetOverrides(baseDefaults, operatorDefaults, requested map[string]int64) (map[string]int64, error) {
	result := make(map[string]int64, len(baseDefaults)+len(operatorDefaults)+len(requested))
	for key := range baseDefaults {
		if isDynamicAgentProfileBudgetKey(key) {
			result[key] = 0
		}
	}
	for key, value := range operatorDefaults {
		if !isDynamicAgentProfileBudgetKey(key) || value < 0 {
			return nil, fmt.Errorf("unknown or negative operator resource budget %q", key)
		}
		result[key] = value
	}
	for key, value := range requested {
		if !isDynamicAgentProfileBudgetKey(key) || value < 0 {
			return nil, fmt.Errorf("unknown or negative resource budget %q", key)
		}
		ceiling := operatorDefaults[key]
		if ceiling <= 0 {
			result[key] = 0
			continue
		}
		if value > 0 && value > ceiling {
			return nil, fmt.Errorf("requested %s budget %d exceeds operator-configured ceiling %d", key, value, ceiling)
		}
		if value > 0 {
			result[key] = value
		} else {
			result[key] = ceiling
		}
	}
	return result, nil
}
