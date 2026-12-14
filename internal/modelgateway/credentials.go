package modelgateway

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
)

const EncryptionKeyVersion = "AES256GCM-v1"

type CredentialCipher struct {
	aead cipher.AEAD
}

func NewCredentialCipher(key []byte) (*CredentialCipher, error) {
	if len(key) != 32 {
		return nil, errors.New("model credential encryption key must contain exactly 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create AES-256 cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create AES-GCM: %w", err)
	}
	return &CredentialCipher{aead: aead}, nil
}

func (c *CredentialCipher) Encrypt(providerID, plaintext string) ([]byte, error) {
	if c == nil || c.aead == nil || providerID == "" || plaintext == "" {
		return nil, errors.New("credential cipher, provider ID and credential are required")
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate credential nonce: %w", err)
	}
	sealed := c.aead.Seal(nil, nonce, []byte(plaintext), []byte(providerID))
	return append(nonce, sealed...), nil
}

func (c *CredentialCipher) Decrypt(providerID string, ciphertext []byte) (string, error) {
	if c == nil || c.aead == nil || providerID == "" {
		return "", errors.New("credential cipher and provider ID are required")
	}
	if len(ciphertext) <= c.aead.NonceSize() {
		return "", errors.New("encrypted credential is truncated")
	}
	nonce := ciphertext[:c.aead.NonceSize()]
	sealed := ciphertext[c.aead.NonceSize():]
	plaintext, err := c.aead.Open(nil, nonce, sealed, []byte(providerID))
	if err != nil {
		return "", errors.New("encrypted provider credential could not be authenticated")
	}
	return string(plaintext), nil
}
