package core

import (
	"regexp"
	"strings"
	"time"
)

var envKeyRegexp = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

type EnvVar struct {
	ID         string
	AppID      string
	Key        string
	ValuePlain string
	Ciphertext []byte
	Nonce      []byte
	IsSecret   bool
	KeyVersion int
	UpdatedAt  time.Time
}

func ValidateEnvKey(key string) error {
	k := strings.TrimSpace(key)
	if !envKeyRegexp.MatchString(k) {
		return NewValidationError("key", "must start with a letter or underscore and contain only letters, digits, and underscores (max 128 chars)")
	}
	return nil
}

type SystemSecret struct {
	ID         string
	Name       string
	Scope      string
	Ciphertext []byte
	Nonce      []byte
	KeyVersion int
	CreatedAt  time.Time
	UpdatedAt  time.Time
}
