package agentconsole

import "testing"

func TestNormalizeAgentConsoleListLimit(t *testing.T) {
	tests := []struct {
		name string
		limit int
		fallback int
		maximum int
		want int
	}{
		{name: "default for non-positive limit", limit: 0, fallback: 40, maximum: 100, want: 40},
		{name: "negative uses default", limit: -3, fallback: 80, maximum: 200, want: 80},
		{name: "preserve requested limit", limit: 25, fallback: 40, maximum: 100, want: 25},
		{name: "cap requested limit", limit: 500, fallback: 40, maximum: 100, want: 100},
		{name: "maximum cannot be below fallback", limit: 500, fallback: 40, maximum: 10, want: 40},
		{name: "fallback defaults when invalid", limit: 0, fallback: 0, maximum: 0, want: 40},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := normalizeAgentConsoleListLimit(test.limit, test.fallback, test.maximum); got != test.want {
				t.Fatalf("normalizeAgentConsoleListLimit(%d, %d, %d) = %d, want %d",
					test.limit, test.fallback, test.maximum, got, test.want)
			}
		})
	}
}
