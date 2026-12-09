package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"fmt"
	"io"
)

const CurrentKeyVersion = 1

// Manager encrypts and decrypts secrets using AES-256-GCM backed by an OS-protected master key.
type Manager struct {
	aead cipher.AEAD
}

func NewManager(dataDir string) (*Manager, error) {
	key, err := loadOrCreateMasterKey(dataDir)
	if err != nil {
		return nil, err
	}
	return NewManagerFromKey(key)
}

func NewManagerFromKey(key []byte) (*Manager, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("master key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm cipher: %w", err)
	}
	return &Manager{aead: aead}, nil
}

func (m *Manager) Encrypt(plaintext string) (ciphertext, nonce []byte, keyVersion int, err error) {
	nonce = make([]byte, m.aead.NonceSize())
	if _, err = io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, nil, 0, fmt.Errorf("generate nonce: %w", err)
	}
	ciphertext = m.aead.Seal(nil, nonce, []byte(plaintext), nil)
	return ciphertext, nonce, CurrentKeyVersion, nil
}

func (m *Manager) Decrypt(ciphertext, nonce []byte) (string, error) {
	if len(nonce) != m.aead.NonceSize() {
		return "", fmt.Errorf("invalid nonce size: got %d, want %d", len(nonce), m.aead.NonceSize())
	}
	plain, err := m.aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt secret: %w", err)
	}
	return string(plain), nil
}

func generateRandomMasterKey() ([]byte, error) {
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("generate master key: %w", err)
	}
	return key, nil
}
