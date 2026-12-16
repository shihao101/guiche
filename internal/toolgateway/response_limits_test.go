package toolgateway

import (
	"strings"
	"testing"
)

func TestReadToolResponseBodyUsesOnlyConfiguredLimit(t *testing.T) {
	full, truncated, err := readToolResponseBody(strings.NewReader("unbounded-response"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if truncated || string(full) != "unbounded-response" {
		t.Fatalf("unconfigured response was truncated: %q truncated=%v", full, truncated)
	}

	limited, truncated, err := readToolResponseBody(strings.NewReader("abcdef"), 3)
	if err != nil {
		t.Fatal(err)
	}
	if !truncated || string(limited) != "abc" {
		t.Fatalf("configured response limit not applied: %q truncated=%v", limited, truncated)
	}

	exact, truncated, err := readToolResponseBody(strings.NewReader("abc"), 3)
	if err != nil {
		t.Fatal(err)
	}
	if truncated || string(exact) != "abc" {
		t.Fatalf("exact configured response size was incorrectly marked truncated: %q truncated=%v", exact, truncated)
	}
}
