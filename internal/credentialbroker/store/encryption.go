package store

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
)

const kekSize = 32

// LoadKEK loads a 32-byte key-encryption key from envValue or path. The value
// may be raw bytes, hex, or standard/raw-url base64.
func LoadKEK(envValue, path string) ([]byte, error) {
	raw := []byte(envValue)
	if len(raw) == 0 {
		if strings.TrimSpace(path) == "" {
			return nil, errors.New("KEK is required (set the KEK env var or file path)")
		}
		fileRaw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read KEK file: %w", err)
		}
		raw = fileRaw
	}
	key, err := decodeKEK(raw)
	if err != nil {
		// Mounted Secrets often end with a newline; retry the trimmed form only
		// after treating the original bytes as a raw key.
		if trimmed := bytes.TrimSpace(raw); len(trimmed) != len(raw) {
			if key, trimErr := decodeKEK(trimmed); trimErr == nil {
				return key, nil
			}
		}
		return nil, fmt.Errorf("decode KEK: %w", err)
	}
	return key, nil
}

func decodeKEK(raw []byte) ([]byte, error) {
	if len(raw) == kekSize {
		return append([]byte(nil), raw...), nil
	}
	if decoded, err := hex.DecodeString(string(raw)); err == nil && len(decoded) == kekSize {
		return decoded, nil
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if decoded, err := enc.DecodeString(string(raw)); err == nil && len(decoded) == kekSize {
			return decoded, nil
		}
	}
	return nil, fmt.Errorf("KEK must be %d raw bytes, hex, or base64; got %d bytes", kekSize, len(raw))
}

type cipherBox struct {
	aead cipher.AEAD
}

func newCipherBox(kek []byte) (*cipherBox, error) {
	if len(kek) != kekSize {
		return nil, fmt.Errorf("KEK must be exactly %d bytes, got %d", kekSize, len(kek))
	}
	block, err := aes.NewCipher(kek)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &cipherBox{aead: aead}, nil
}

func (c *cipherBox) encrypt(plaintext, aad []byte) ([]byte, error) {
	if len(aad) == 0 {
		return nil, errors.New("AES-GCM additional data is required")
	}
	if len(plaintext) == 0 {
		return nil, nil
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return c.aead.Seal(nonce, nonce, plaintext, aad), nil
}

func (c *cipherBox) decrypt(ciphertext, aad []byte) ([]byte, error) {
	if len(ciphertext) == 0 {
		return nil, nil
	}
	if len(aad) == 0 {
		return nil, errors.New("AES-GCM additional data is required")
	}
	nonceSize := c.aead.NonceSize()
	if len(ciphertext) < nonceSize {
		return nil, errors.New("ciphertext is shorter than the nonce")
	}
	nonce, payload := ciphertext[:nonceSize], ciphertext[nonceSize:]
	pt, err := c.aead.Open(nil, nonce, payload, aad)
	if err != nil {
		return nil, errors.New("authentication failed")
	}
	return pt, nil
}
