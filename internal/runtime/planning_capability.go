package runtime

import "strings"

// supportedPlanningCapability mirrors the Policy Engine's supported risk
// envelope. R0/R1/R2 capabilities may be planned when their effect class
// matches the registered risk tier; the Policy Engine still decides whether
// an individual operation is allowed, requires approval, or must be denied.
// R3, unknown and mismatched classifications are never executable in V1.0.
func supportedPlanningCapability(effectClass, riskClass string) bool {
	effect := strings.ToUpper(strings.TrimSpace(effectClass))
	risk := strings.ToUpper(strings.TrimSpace(riskClass))
	switch {
	case effect == "READ_ONLY" && risk == "R0":
		return true
	case effect == "CONTROLLED_ACTIVE" && risk == "R1":
		return true
	case effect == "STATE_CHANGE" && risk == "R2":
		return true
	default:
		return false
	}
}
