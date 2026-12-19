// Package platform owns key protection for at-rest application secrets.
//
// Provider API keys are stored in the local SQLite `secrets` table. Writing
// them as plain text contradicts the "no secrets at rest in the database"
// rule, so this file provides the single owner of the sealing key: a
// machine-local key file outside the database, used for AES-256-GCM.
package platform

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Secret envelope versions stored alongside the sealed value.
const (
	// SecretVersionPlaintext marks rows written before at-rest encryption
	// existed. They are returned verbatim and are re-sealed on the next write.
	SecretVersionPlaintext = 1
	// SecretVersionAESGCM is the current envelope: AES-256-GCM with a random
	// 12-byte nonce prefixed to the ciphertext, base64 encoded.
	SecretVersionAESGCM = 2
	// SecretVersionCurrent is the version written by Seal.
	SecretVersionCurrent = SecretVersionAESGCM
)

const secretKeySize = 32

// ErrSecretBoxUnavailable means no sealing key could be loaded or created, so
// a credential must not be written in the clear.
var ErrSecretBoxUnavailable = errors.New("secret box unavailable")

// SecretBox seals and opens application secrets with one machine-local key.
type SecretBox struct {
	gcm cipher.AEAD
}

// DefaultSecretKeyPath returns the OS user-config location of the sealing key.
// An empty string means the platform has no writable user config directory.
func DefaultSecretKeyPath() string {
	if root := os.Getenv("MPACK_DEV_ROOT"); filepath.IsAbs(root) {
		return filepath.Join(root, "config", "secretbox.key")
	}
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "mPackStation", "secretbox.key")
}

// NewSecretBox loads the sealing key from keyPath, creating it on first use
// with owner-only permissions. An empty path yields an error: callers must
// refuse to persist a credential rather than fall back to plain text.
func NewSecretBox(keyPath string) (*SecretBox, error) {
	if keyPath == "" {
		return nil, fmt.Errorf("%w: no secret key path", ErrSecretBoxUnavailable)
	}
	key, err := loadOrCreateKey(keyPath)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSecretBoxUnavailable, err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSecretBoxUnavailable, err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrSecretBoxUnavailable, err)
	}
	return &SecretBox{gcm: gcm}, nil
}

func loadOrCreateKey(path string) ([]byte, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create secret key directory: %w", err)
	}
	existing, err := os.ReadFile(path)
	if err == nil {
		if len(existing) != secretKeySize {
			return nil, fmt.Errorf("secret key %s has %d bytes, want %d", path, len(existing), secretKeySize)
		}
		return existing, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read secret key: %w", err)
	}
	key := make([]byte, secretKeySize)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("generate secret key: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, key, 0o600); err != nil {
		return nil, fmt.Errorf("write secret key: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return nil, fmt.Errorf("install secret key: %w", err)
	}
	return key, nil
}

// Seal encrypts a credential for storage.
func (b *SecretBox) Seal(plain string) (string, error) {
	if b == nil || b.gcm == nil {
		return "", ErrSecretBoxUnavailable
	}
	nonce := make([]byte, b.gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := b.gcm.Seal(nonce, nonce, []byte(plain), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Open decrypts a stored credential. Version 1 rows are pre-encryption plain
// text and are returned as-is so existing installations keep working; they are
// re-sealed by the next PutSecret.
func (b *SecretBox) Open(stored string, version int) (string, error) {
	if version == SecretVersionPlaintext {
		return stored, nil
	}
	if version != SecretVersionAESGCM {
		return "", fmt.Errorf("unsupported secret version %d", version)
	}
	if b == nil || b.gcm == nil {
		return "", ErrSecretBoxUnavailable
	}
	// Strict decoding refuses rows whose trailing base64 padding bits are
	// non-zero. Non-strict decoding silently maps such a row onto a different
	// byte string, so an envelope that was edited in the database could be
	// accepted as "well formed" instead of being reported as damaged.
	raw, err := base64.StdEncoding.Strict().DecodeString(stored)
	if err != nil {
		return "", fmt.Errorf("decode sealed secret: %w", err)
	}
	if len(raw) < b.gcm.NonceSize() {
		return "", errors.New("sealed secret is truncated")
	}
	nonce, sealed := raw[:b.gcm.NonceSize()], raw[b.gcm.NonceSize():]
	plain, err := b.gcm.Open(nil, nonce, sealed, nil)
	if err != nil {
		return "", fmt.Errorf("open sealed secret: %w", err)
	}
	return string(plain), nil
}
