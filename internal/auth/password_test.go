package auth

import (
	"strings"
	"testing"
)

func TestValidatePasswordMinimumEightCharacters(t *testing.T) {
	t.Parallel()
	if err := ValidatePassword("12345678"); err != nil {
		t.Fatalf("eight-character password should be accepted: %v", err)
	}
	if err := ValidatePassword("1234567"); err == nil {
		t.Fatal("seven-character password should be rejected")
	}
	if err := ValidatePassword("密码验证测试账号"); err != nil {
		t.Fatalf("eight-rune Unicode password should be accepted: %v", err)
	}
}

func TestValidatePasswordMaximumAndUTF8(t *testing.T) {
	t.Parallel()
	if err := ValidatePassword(strings.Repeat("a", 129)); err == nil {
		t.Fatal("password longer than 128 runes should be rejected")
	}
	if err := ValidatePassword(string([]byte{0xff, 0xfe})); err == nil {
		t.Fatal("invalid UTF-8 password should be rejected")
	}
}

func TestArgon2idHashAndVerify(t *testing.T) {
	t.Parallel()
	params := Argon2Params{
		MemoryKiB:   8 * 1024,
		Iterations:  1,
		Parallelism: 1,
		SaltLength:  16,
		KeyLength:   32,
	}
	hash, err := hashPasswordWithParams("my-strong-password", params)
	if err != nil {
		t.Fatalf("hashPasswordWithParams() error = %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$") {
		t.Fatalf("unexpected password hash format: %s", hash)
	}
	if !VerifyPassword(hash, "my-strong-password") {
		t.Fatal("correct password did not verify")
	}
	if VerifyPassword(hash, "incorrect-password") {
		t.Fatal("incorrect password unexpectedly verified")
	}
}

func TestArgon2idRejectsMalformedOrExcessiveHashParameters(t *testing.T) {
	t.Parallel()
	if VerifyPassword("not-an-argon2-hash", "password") {
		t.Fatal("malformed hash unexpectedly verified")
	}
	tooExpensive := "$argon2id$v=19$m=999999999,t=3,p=1$YWJjZGVmZ2hpamtsbW5vcA$YWJjZGVmZ2hpamtsbW5vcHFyc3R1dnd4"
	if VerifyPassword(tooExpensive, "password") {
		t.Fatal("excessive memory parameters must be rejected")
	}
}

func TestPasswordHashUsesUniqueSalts(t *testing.T) {
	t.Parallel()
	params := Argon2Params{
		MemoryKiB:   8 * 1024,
		Iterations:  1,
		Parallelism: 1,
		SaltLength:  16,
		KeyLength:   32,
	}
	first, err := hashPasswordWithParams("my-strong-password", params)
	if err != nil {
		t.Fatal(err)
	}
	second, err := hashPasswordWithParams("my-strong-password", params)
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("identical passwords must receive unique random salts")
	}
}
