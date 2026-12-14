package auth

import (
	"bytes"
	"image/png"
	"testing"
)

func TestGenerateCaptchaProducesReadablePNGEnvelope(t *testing.T) {
	t.Parallel()
	answer, encoded, err := GenerateCaptcha()
	if err != nil {
		t.Fatalf("GenerateCaptcha() error = %v", err)
	}
	if len(answer) != 5 {
		t.Fatalf("answer length = %d, want 5", len(answer))
	}
	image, err := png.Decode(bytes.NewReader(encoded))
	if err != nil {
		t.Fatalf("PNG decode failed: %v", err)
	}
	if image.Bounds().Dx() != 190 || image.Bounds().Dy() != 64 {
		t.Fatalf("unexpected image bounds: %v", image.Bounds())
	}
}

func TestCaptchaAnswerHashIsChallengeSpecific(t *testing.T) {
	t.Parallel()
	key := bytes.Repeat([]byte{0x42}, 32)
	first, err := HashCaptchaAnswer(key, "challenge-one", "a1b2c")
	if err != nil {
		t.Fatal(err)
	}
	if !VerifyCaptchaAnswer(key, "challenge-one", "A1B2C", first) {
		t.Fatal("normalized answer should verify")
	}
	if VerifyCaptchaAnswer(key, "challenge-two", "A1B2C", first) {
		t.Fatal("answer hash must be bound to challenge ID")
	}
	if VerifyCaptchaAnswer(key, "challenge-one", "wrong", first) {
		t.Fatal("wrong answer unexpectedly verified")
	}
}

func TestCaptchaHMACRequiresStrongKey(t *testing.T) {
	t.Parallel()
	if _, err := HashCaptchaAnswer([]byte("short"), "id", "A1B2C"); err == nil {
		t.Fatal("short HMAC key should be rejected")
	}
	if _, err := ClientBindingFingerprint([]byte("short"), "127.0.0.1|agent"); err == nil {
		t.Fatal("short HMAC key should be rejected")
	}
}
