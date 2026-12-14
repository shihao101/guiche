package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
)

// coverageTestCaseKey identifies the same assessment dimension across plan
// revisions. It is independent of Task UUIDs, so re-planning reuses the
// existing Coverage item instead of resetting completed work.
func coverageTestCaseKey(domain string, targetRefs []string, criterion string) string {
	normalizedTargets := append([]string(nil), targetRefs...)
	for index := range normalizedTargets {
		normalizedTargets[index] = strings.TrimSpace(normalizedTargets[index])
	}
	sort.Strings(normalizedTargets)
	normalized := strings.Join([]string{
		strings.ToUpper(strings.TrimSpace(domain)),
		strings.Join(normalizedTargets, ","),
		strings.ToLower(strings.Join(strings.Fields(criterion), " ")),
	}, "|")
	sum := sha256.Sum256([]byte(normalized))
	return "COV:" + hex.EncodeToString(sum[:16])
}

// coverageStateIsTerminal describes states that a re-planned Task must not
// reopen. BLOCKED and NOT_TESTED are intentionally retryable after a fresh
// AI decision and new evidence, subject to the Runtime re-plan budget.
func coverageStateIsTerminal(status string) bool {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "TESTED_NO_ISSUE", "CANDIDATE_FOUND", "CONFIRMED", "NOT_APPLICABLE", "EXCLUDED":
		return true
	default:
		return false
	}
}

func coverageStateIsActionable(status string) bool {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "IN_PROGRESS", "PLANNED", "NOT_TESTED", "NOT_ASSESSED":
		return true
	default:
		return false
	}
}
