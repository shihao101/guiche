package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"strings"
)

const minimumFingerprintKeyLength = 32

// FingerprintValue returns a purpose-separated HMAC digest for an identifier.
// The raw value is never persisted and the same value cannot be correlated
// across different purposes.
func FingerprintValue(secret []byte, purpose, value string) ([]byte, error) {
	if len(secret) < minimumFingerprintKeyLength {
		return nil, errors.New("fingerprint HMAC key must contain at least 32 bytes")
	}
	if strings.TrimSpace(purpose) == "" || strings.TrimSpace(value) == "" {
		return nil, errors.New("fingerprint purpose and value are required")
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(purpose))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(value))
	return mac.Sum(nil), nil
}

// ConstantTimeDigestEqual compares keyed digests without data-dependent
// comparison timing. Authentication digests are fixed-length SHA-256 values.
func ConstantTimeDigestEqual(left, right []byte) bool {
	if len(left) != sha256.Size || len(right) != sha256.Size {
		return false
	}
	return hmac.Equal(left, right)
}
