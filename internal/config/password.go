package config

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	// MinWebPasswordLength enforces a minimum length for VPS web console passwords.
	MinWebPasswordLength = 10

	passwordHashPrefix     = "pbkdf2-sha256"
	passwordHashIterations = 600000
	passwordSaltBytes      = 16
	passwordKeyBytes       = 32
	minVerifyIterations    = 100000
	maxVerifyIterations    = 5000000
)

// HashPassword hashes a plaintext password with PBKDF2-HMAC-SHA256 (600,000 iterations)
// and a 128-bit cryptographically random salt.
func HashPassword(password string) (string, error) {
	if len(password) < MinWebPasswordLength {
		return "", fmt.Errorf("password must be at least %d characters long", MinWebPasswordLength)
	}
	if len(password) > 1024 {
		return "", errors.New("password exceeds maximum length (1024 characters)")
	}
	salt := make([]byte, passwordSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	derived, err := pbkdf2.Key(sha256.New, password, salt, passwordHashIterations, passwordKeyBytes)
	if err != nil {
		return "", fmt.Errorf("derive password hash: %w", err)
	}
	return fmt.Sprintf(
		"%s$%d$%s$%s",
		passwordHashPrefix,
		passwordHashIterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(derived),
	), nil
}

// VerifyPassword checks password against an encoded PBKDF2-HMAC-SHA256 hash using
// constant-time comparison.
func VerifyPassword(encodedHash, password string) bool {
	iters, salt, expected, ok := parsePasswordHash(encodedHash)
	if !ok || password == "" || len(password) > 1024 {
		return false
	}
	derived, err := pbkdf2.Key(sha256.New, password, salt, iters, len(expected))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(derived, expected) == 1
}

// IsValidPasswordHash reports whether encodedHash has a valid supported format.
func IsValidPasswordHash(encodedHash string) bool {
	_, _, _, ok := parsePasswordHash(encodedHash)
	return ok
}

func parsePasswordHash(encodedHash string) (int, []byte, []byte, bool) {
	parts := strings.Split(strings.TrimSpace(encodedHash), "$")
	if len(parts) != 4 || parts[0] != passwordHashPrefix {
		return 0, nil, nil, false
	}
	iters, err := strconv.Atoi(parts[1])
	if err != nil || iters < minVerifyIterations || iters > maxVerifyIterations {
		return 0, nil, nil, false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil || len(salt) < 8 {
		return 0, nil, nil, false
	}
	expected, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(expected) < 16 {
		return 0, nil, nil, false
	}
	return iters, salt, expected, true
}
