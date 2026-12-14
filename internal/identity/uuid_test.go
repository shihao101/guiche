package identity

import (
	"regexp"
	"testing"
)

func TestNewUUID(t *testing.T) {
	t.Parallel()
	value, err := NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$").MatchString(value) {
		t.Fatalf("invalid UUID v4: %s", value)
	}
}

func TestNewOpaqueTokenAndHash(t *testing.T) {
	t.Parallel()
	token, err := NewOpaqueToken(32)
	if err != nil {
		t.Fatal(err)
	}
	if len(token) < 40 {
		t.Fatalf("token length unexpectedly short: %d", len(token))
	}
	if string(HashOpaqueToken(token)) == token {
		t.Fatal("stored token hash must not equal bearer token")
	}
	if _, err := NewOpaqueToken(8); err == nil {
		t.Fatal("token shorter than the minimum should be rejected")
	}
}
