package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"strings"
)

const minimumCaptchaHMACKeyLength = 32

// HashCaptchaAnswer binds a normalized answer to a particular challenge ID.
func HashCaptchaAnswer(secret []byte, challengeID, answer string) ([]byte, error) {
	if len(secret) < minimumCaptchaHMACKeyLength {
		return nil, errors.New("CAPTCHA HMAC key must contain at least 32 bytes")
	}
	if strings.TrimSpace(challengeID) == "" || len(answer) != 5 {
		return nil, errors.New("invalid CAPTCHA challenge input")
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(challengeID))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(strings.ToUpper(answer)))
	return mac.Sum(nil), nil
}

// VerifyCaptchaAnswer compares a stored keyed digest without timing leaks.
func VerifyCaptchaAnswer(secret []byte, challengeID, answer string, stored []byte) bool {
	expected, err := HashCaptchaAnswer(secret, challengeID, answer)
	if err != nil || len(stored) != len(expected) {
		return false
	}
	return hmac.Equal(expected, stored)
}

// ClientBindingFingerprint binds a challenge to the browser connection context.
// Callers should provide a normalized IP address and the request User-Agent.
func ClientBindingFingerprint(secret []byte, clientBinding string) ([]byte, error) {
	if len(secret) < minimumCaptchaHMACKeyLength {
		return nil, errors.New("CAPTCHA HMAC key must contain at least 32 bytes")
	}
	if strings.TrimSpace(clientBinding) == "" {
		return nil, errors.New("client binding is required")
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(clientBinding))
	return mac.Sum(nil), nil
}
