package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const (
	minimumPasswordRunes = 8
	maximumPasswordRunes = 128
)

type Argon2Params struct {
	MemoryKiB   uint32
	Iterations  uint32
	Parallelism uint8
	SaltLength  uint32
	KeyLength   uint32
}

var DefaultArgon2Params = Argon2Params{
	MemoryKiB:   64 * 1024,
	Iterations:  3,
	Parallelism: 1,
	SaltLength:  16,
	KeyLength:   32,
}

// ValidatePassword enforces the user-approved minimum of eight characters.
// The upper bound limits resource consumption and accepts common Unicode text.
func ValidatePassword(password string) error {
	if !utf8.ValidString(password) {
		return errors.New("password must be valid UTF-8")
	}
	length := utf8.RuneCountInString(password)
	if length < minimumPasswordRunes {
		return fmt.Errorf("password must contain at least %d characters", minimumPasswordRunes)
	}
	if length > maximumPasswordRunes {
		return fmt.Errorf("password must not exceed %d characters", maximumPasswordRunes)
	}
	return nil
}

// HashPassword creates a salted Argon2id hash using the production parameters.
func HashPassword(password string) (string, error) {
	if err := ValidatePassword(password); err != nil {
		return "", err
	}
	return hashPasswordWithParams(password, DefaultArgon2Params)
}

func hashPasswordWithParams(password string, params Argon2Params) (string, error) {
	if err := validateArgon2Params(params); err != nil {
		return "", err
	}
	salt := make([]byte, params.SaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	key := argon2.IDKey(
		[]byte(password),
		salt,
		params.Iterations,
		params.MemoryKiB,
		params.Parallelism,
		params.KeyLength,
	)
	encoded := fmt.Sprintf(
		"$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		params.MemoryKiB,
		params.Iterations,
		params.Parallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	)
	return encoded, nil
}

// VerifyPassword validates a stored PHC-style Argon2id string. Encoded cost
// parameters are bounded before derivation to prevent malicious DB values
// from forcing unbounded CPU or memory usage.
func VerifyPassword(encoded, password string) bool {
	params, salt, expected, err := parsePasswordHash(encoded)
	if err != nil {
		return false
	}
	if err := validateArgon2Params(params); err != nil {
		return false
	}
	actual := argon2.IDKey(
		[]byte(password),
		salt,
		params.Iterations,
		params.MemoryKiB,
		params.Parallelism,
		uint32(len(expected)),
	)
	return subtle.ConstantTimeCompare(actual, expected) == 1
}

func parsePasswordHash(encoded string) (Argon2Params, []byte, []byte, error) {
	fields := strings.Split(encoded, "$")
	if len(fields) != 6 || fields[0] != "" || fields[1] != "argon2id" || fields[2] != "v=19" {
		return Argon2Params{}, nil, nil, errors.New("unsupported password hash format")
	}

	parameters := strings.Split(fields[3], ",")
	if len(parameters) != 3 {
		return Argon2Params{}, nil, nil, errors.New("invalid Argon2id parameters")
	}
	values := make([]uint64, 3)
	prefixes := []string{"m=", "t=", "p="}
	for i, prefix := range prefixes {
		if !strings.HasPrefix(parameters[i], prefix) {
			return Argon2Params{}, nil, nil, errors.New("invalid Argon2id parameters")
		}
		value, err := strconv.ParseUint(strings.TrimPrefix(parameters[i], prefix), 10, 32)
		if err != nil {
			return Argon2Params{}, nil, nil, errors.New("invalid Argon2id parameters")
		}
		values[i] = value
	}
	if values[2] > 255 {
		return Argon2Params{}, nil, nil, errors.New("invalid Argon2id parallelism")
	}
	memory, iterations, parallelism := uint32(values[0]), uint32(values[1]), uint8(values[2])

	salt, err := base64.RawStdEncoding.DecodeString(fields[4])
	if err != nil {
		return Argon2Params{}, nil, nil, errors.New("invalid password hash salt")
	}
	expected, err := base64.RawStdEncoding.DecodeString(fields[5])
	if err != nil {
		return Argon2Params{}, nil, nil, errors.New("invalid password hash key")
	}

	params := Argon2Params{
		MemoryKiB:   memory,
		Iterations:  iterations,
		Parallelism: uint8(parallelism),
		SaltLength:  uint32(len(salt)),
		KeyLength:   uint32(len(expected)),
	}
	return params, salt, expected, nil
}

func validateArgon2Params(params Argon2Params) error {
	if params.MemoryKiB < 8*1024 || params.MemoryKiB > 256*1024 {
		return errors.New("Argon2id memory parameter is outside the accepted range")
	}
	if params.Iterations < 1 || params.Iterations > 10 {
		return errors.New("Argon2id iteration parameter is outside the accepted range")
	}
	if params.Parallelism < 1 || params.Parallelism > 8 {
		return errors.New("Argon2id parallelism is outside the accepted range")
	}
	if params.SaltLength < 16 || params.SaltLength > 64 {
		return errors.New("Argon2id salt length is outside the accepted range")
	}
	if params.KeyLength < 16 || params.KeyLength > 64 {
		return errors.New("Argon2id key length is outside the accepted range")
	}
	return nil
}

// PasswordHashParameters returns the effective parameters without exposing
// password material. It is used for diagnostics and migration planning.
func PasswordHashParameters(encoded string) (Argon2Params, error) {
	params, _, _, err := parsePasswordHash(encoded)
	if err != nil {
		return Argon2Params{}, err
	}
	if err := validateArgon2Params(params); err != nil {
		return Argon2Params{}, err
	}
	return params, nil
}
