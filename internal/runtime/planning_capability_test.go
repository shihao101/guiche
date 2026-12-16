package runtime

import "testing"

func TestSupportedPlanningCapability(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		effect string
		risk   string
		want   bool
	}{
		{name: "passive R0", effect: "READ_ONLY", risk: "R0", want: true},
		{name: "controlled active R1", effect: "CONTROLLED_ACTIVE", risk: "R1", want: true},
		{name: "state change R2", effect: "STATE_CHANGE", risk: "R2", want: true},
		{name: "destructive R3", effect: "DESTRUCTIVE", risk: "R3", want: false},
		{name: "read only mislabeled R1", effect: "READ_ONLY", risk: "R1", want: false},
		{name: "controlled active mislabeled R2", effect: "CONTROLLED_ACTIVE", risk: "R2", want: false},,
		{name: "active mislabeled R0", effect: "CONTROLLED_ACTIVE", risk: "R0", want: false},
		{name: "unknown", effect: "UNKNOWN", risk: "UNKNOWN", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := supportedPlanningCapability(tc.effect, tc.risk); got != tc.want {
				t.Fatalf("supportedPlanningCapability(%q,%q) = %v, want %v", tc.effect, tc.risk, got, tc.want)
			}
		})
	}
}
