package config

import (
	"strings"
	"testing"
)

func TestLoadFromLookupParsesDedicatedModelEncryptionKey(t *testing.T) {
	t.Parallel()
	key := "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	cfg, err := LoadFromLookup(mapLookup(map[string]string{"GQ_MODEL_ENCRYPTION_KEY_HEX": key}))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.ModelEncryptionKey) != 32 || cfg.ModelEncryptionKey[0] != 0x00 || cfg.ModelEncryptionKey[31] != 0xff {
		t.Fatalf("decoded model encryption key has unexpected bytes or length: %d", len(cfg.ModelEncryptionKey))
	}
}

func TestLoadFromLookupRejectsMalformedModelEncryptionKey(t *testing.T) {
	t.Parallel()
	for _, value := range []string{"not-hex", "001122", strings.Repeat("ab", 31), strings.Repeat("ab", 33)} {
		_, err := LoadFromLookup(mapLookup(map[string]string{"GQ_MODEL_ENCRYPTION_KEY_HEX": value}))
		if err == nil || !strings.Contains(err.Error(), "GQ_MODEL_ENCRYPTION_KEY_HEX") {
			t.Errorf("key value of length %d accepted or wrong error: %v", len(value), err)
		}
	}
}
