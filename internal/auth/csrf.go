package auth

import (
	"crypto/hmac"
	"crypto/sha256"
)

func constantTimeTokenEqual(left, right string) bool {
	return hmac.Equal([]byte(left), []byte(right))
}

func constantTimeCSRFMatch(storedHash []byte, token string) bool {
	digest := sha256.Sum256([]byte(token))
	return hmac.Equal(storedHash, digest[:])
}
