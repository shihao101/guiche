package modelgateway

import (
	"strings"
	"testing"
)

func TestProviderErrorSummaryRedactsCredentials(t *testing.T) {
	raw := []byte(`{"error":"upstream denied; Bearer abc.def; api_key=sk-secret-value"}`)
	got := providerErrorSummary(raw)
	if !strings.Contains(got, "upstream denied") {
		t.Fatalf("provider error summary=%q, want provider message", got)
	}
	for _, secret := range []string{"abc.def", "sk-secret-value"} {
		if strings.Contains(got, secret) {
			t.Fatalf("provider error summary leaked credential %q: %s", secret, got)
		}
	}
	if !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("provider error summary=%q, want redaction marker", got)
	}
}

func TestProviderErrorSummaryBoundsUnstructuredBody(t *testing.T) {
	got := providerErrorSummary([]byte(strings.Repeat("x", 600)))
	if len([]rune(got)) > 513 {
		t.Fatalf("provider error summary rune length=%d, want at most 513", len([]rune(got)))
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("provider error summary=%q, want truncation marker", got)
	}
}

func TestProviderHTTPErrorIncludesSanitizedSummary(t *testing.T) {
	got := (&ProviderHTTPError{StatusCode: 500, Category: "PROVIDER_UNAVAILABLE", Summary: "mock provider detail"}).Error()
	if !strings.Contains(got, "HTTP 500") || !strings.Contains(got, "mock provider detail") {
		t.Fatalf("provider HTTP error=%q, want status and sanitized detail", got)
	}
}
