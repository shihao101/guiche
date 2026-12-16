package toolgateway

import (
	"testing"
	"time"
)

func TestTargetScopesOverlapAcrossEquivalentAuthorizationTypes(t *testing.T) {
	cases := []struct {
		name string
		left TargetScope
		right TargetScope
		want bool
	}{
		{
			name: "domain exclusion contains API endpoint",
			left: TargetScope{TargetType: "API_ENDPOINT", NormalizedValue: "https://api.example.test/v1/profile"},
			right: TargetScope{TargetType: "DOMAIN", NormalizedValue: "example.test"},
			want: true,
		},
		{
			name: "API endpoint exclusion contains URL scope",
			left: TargetScope{TargetType: "URL", NormalizedValue: "https://api.example.test/v1"},
			right: TargetScope{TargetType: "API_ENDPOINT", NormalizedValue: "https://api.example.test/v1/admin"},
			want: true,
		},
		{
			name: "different URL paths do not overlap",
			left: TargetScope{TargetType: "URL", NormalizedValue: "https://api.example.test/v1"},
			right: TargetScope{TargetType: "API_ENDPOINT", NormalizedValue: "https://api.example.test/v2"},
			want: false,
		},
		{
			name: "CIDR exclusion contains exact IP",
			left: TargetScope{TargetType: "CIDR", NormalizedValue: "10.20.0.0/24"},
			right: TargetScope{TargetType: "IP", NormalizedValue: "10.20.0.8"},
			want: true,
		},
		{
			name: "exact IP exclusion overlaps CIDR",
			left: TargetScope{TargetType: "IP", NormalizedValue: "10.20.0.8"},
			right: TargetScope{TargetType: "CIDR", NormalizedValue: "10.20.0.0/24"},
			want: true,
		},
		{
			name: "unrelated domain and IP do not overlap",
			left: TargetScope{TargetType: "DOMAIN", NormalizedValue: "example.test"},
			right: TargetScope{TargetType: "IP", NormalizedValue: "10.20.0.8"},
			want: false,
		},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			if got := targetScopesOverlap(item.left, item.right); got != item.want {
				t.Fatalf("targetScopesOverlap() = %v, want %v", got, item.want)
			}
		})
	}
}

func TestFilteredAuthorizedRefsRemovesAPIEndpointInsideExcludedDomain(t *testing.T) {
	included := []TargetScope{{
		TargetType: "API_ENDPOINT",
		NormalizedValue: "https://api.example.test/v1/profile",
	}}
	excluded := []TargetScope{{
		TargetType: "DOMAIN",
		NormalizedValue: "example.test",
	}}
	if refs := filteredAuthorizedRefs(included, excluded); len(refs) != 0 {
		t.Fatalf("excluded API endpoint remained authorized: %#v", refs)
	}
}

func TestToolDurationBudgetConversionHasNoHiddenCeilingOrOverflow(t *testing.T) {
	if got := durationFromSeconds(0); got != 0 {
		t.Fatalf("zero duration budget = %v, want unlimited zero", got)
	}
	if got := durationFromSeconds(3600); got != time.Hour {
		t.Fatalf("one-hour duration budget = %v", got)
	}
	maxSeconds := int64((1<<63 - 1) / int64(time.Second))
	if got := durationFromSeconds(maxSeconds + 1); got != time.Duration(1<<63-1) {
		t.Fatalf("large configured duration overflowed: %v", got)
	}
}
