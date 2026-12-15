package runtime

import "testing"

func TestCoverageTestCaseKeyIsStableAcrossTaskRevisions(t *testing.T) {
	t.Parallel()
	first := coverageTestCaseKey("WEB", []string{"DOMAIN:example.test"}, "Check authentication boundary")
	second := coverageTestCaseKey(" web ", []string{"DOMAIN:example.test"}, "  Check   authentication boundary  ")
	if first != second {
		t.Fatalf("same coverage dimension produced different keys: %q != %q", first, second)
	}
	if len(first) != 36 || first[:4] != "COV:" {
		t.Fatalf("unexpected stable Coverage key format: %q", first)
	}
}

func TestCoverageTestCaseKeySeparatesDomainsAndTargets(t *testing.T) {
	t.Parallel()
	base := coverageTestCaseKey("WEB", []string{"DOMAIN:example.test"}, "Check authentication boundary")
	differentDomain := coverageTestCaseKey("API", []string{"DOMAIN:example.test"}, "Check authentication boundary")
	differentTarget := coverageTestCaseKey("WEB", []string{"DOMAIN:api.example.test"}, "Check authentication boundary")
	if base == differentDomain || base == differentTarget {
		t.Fatal("different domains or target scopes must not share a Coverage identity")
	}
}

func TestCoverageStateClassification(t *testing.T) {
	t.Parallel()
	for _, status := range []string{"TESTED_NO_ISSUE", "CANDIDATE_FOUND", "CONFIRMED", "NOT_APPLICABLE", "EXCLUDED"} {
		if !coverageStateIsTerminal(status) {
			t.Fatalf("%s should be terminal", status)
		}
		if coverageStateIsActionable(status) {
			t.Fatalf("%s must not be actionable", status)
		}
	}
	for _, status := range []string{"PLANNED", "NOT_TESTED", "NOT_ASSESSED"} {
		if !coverageStateIsActionable(status) {
			t.Fatalf("%s should be actionable", status)
		}
	}
	if !coverageStateIsActionable("BLOCKED") {
		t.Fatal("BLOCKED should be actionable after a fresh AI decision and new evidence")
	}
	if coverageStateIsActionable("IN_PROGRESS") {
		t.Fatal("IN_PROGRESS must not be classified as a replan-ready state")
	}
}
