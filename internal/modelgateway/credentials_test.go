package modelgateway

import (
	"bytes"
	"testing"
)

func TestCredentialCipherAuthenticatesProviderIdentity(t *testing.T) {
	t.Parallel()
	key := bytes.Repeat([]byte{0x7a}, 32)
	cipher, err := NewCredentialCipher(key)
	if err != nil {
		t.Fatal(err)
	}

	first, err := cipher.Encrypt("provider-a", "secret-api-key")
	if err != nil {
		t.Fatal(err)
	}
	second, err := cipher.Encrypt("provider-a", "secret-api-key")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(first, second) {
		t.Fatal("AES-GCM encryption must use a fresh random nonce")
	}

	plaintext, err := cipher.Decrypt("provider-a", first)
	if err != nil || plaintext != "secret-api-key" {
		t.Fatalf("decrypt result = %q, error = %v", plaintext, err)
	}
	if _, err := cipher.Decrypt("provider-b", first); err == nil {
		t.Fatal("ciphertext must not be transferable to a different provider identity")
	}
	tampered := append([]byte(nil), first...)
	tampered[len(tampered)-1] ^= 0x01
	if _, err := cipher.Decrypt("provider-a", tampered); err == nil {
		t.Fatal("tampered ciphertext must fail authentication")
	}
}

func TestCredentialCipherRejectsIncorrectKeyLength(t *testing.T) {
	t.Parallel()
	for _, size := range []int{0, 16, 24, 31, 33, 64} {
		if _, err := NewCredentialCipher(make([]byte, size)); err == nil {
			t.Errorf("key size %d unexpectedly accepted", size)
		}
	}
}
