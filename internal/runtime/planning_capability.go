package runtime

import "strings"

// supportedPlanningCapability is deliberately stricter than the Policy Engine.
// The Planner may propose only passive R0 or controlled-active R1 operations;
// R2, R3, unsupported and mismatched effect/risk pairs never enter a plan.
func supportedPlanningCapability(effectClass, riskClass string) bool {
	effect := strings.ToUpper(strings.TrimSpace(effectClass))
	risk := strings.ToUpper(strings.TrimSpace(riskClass))
	switch {
	case effect == "READ_ONLY" && risk == "R0":
		return true
	case effect == "CONTROLLED_ACTIVE" && risk == "R1":
		return true
	default:
		return false
	}
}
