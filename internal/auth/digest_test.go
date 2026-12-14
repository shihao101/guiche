package auth

import (
	"bytes"
	"testing"
)

func TestFingerprintValueIsStableAndPurposeSeparated(t *testing.T) {
	t.Parallel()
	key := bytes.Repeat([]byte{0x5a}, 32)
	first, err := FingerprintValue(key, "username", "alice")
	if err != nil {
		t.Fatal(err)
	}
	repeated, err := FingerprintValue(key, "username", "alice")
	if err != nil {
		t.Fatal(err)
	}
	otherPurpose, err := FingerprintValue(key, "ip-address", "alice")
	if err != nil {
		t.Fatal(err)
	}
	if !ConstantTimeDigestEqual(first, repeated) {
		t.Fatal("same purpose and value should produce a stable fingerprint")
	}
	if ConstantTimeDigestEqual(first, otherPurpose) {
		t.Fatal("different purposes must produce unlinkable fingerprints")
	}
}

func TestFingerprintValueRejectsWeakKeysAndEmptyInputs(t *testing.T) {
	t.Parallel()
	if _, err := FingerprintValue([]byte("short"), "username", "alice"); err == nil {
		t.Fatal("weak HMAC key should be rejected")
	}
	key := bytes.Repeat([]byte{0x5a}, 32)
	for _, input := range [][2]string{{"", "alice"}, {"username", ""}, {" ", "alice"}} {
		if _, err := FingerprintValue(key, input[0], input[1]); err == nil {
			t.Fatalf("empty purpose/value should be rejected: %#v", input)
		}
	}
}

func TestConstantTimeDigestEqualRejectsInvalidLengths(t *testing.T) {
	t.Parallel()
	valid := bytes.Repeat([]byte{0x11}, 32)
	if !ConstantTimeDigestEqual(valid, append([]byte(nil), valid...)) {
		t.Fatal("equal SHA-256 digests should match")
	}
	if ConstantTimeDigestEqual(valid, []byte("short")) {
		t.Fatal("different-length digests must not match")
	}
	if ConstantTimeDigestEqual(valid, bytes.Repeat([]byte{0x22}, 32)) {
		t.Fatal("different SHA-256 digests must not match")
	}
}
