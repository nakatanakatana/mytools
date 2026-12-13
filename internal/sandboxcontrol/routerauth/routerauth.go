// Package routerauth mints sandbox-router scoped tokens (v2 Ed25519).
package routerauth

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"time"

	"sigs.k8s.io/agent-sandbox/sandbox-router/authz"
)

var keyIDRe = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

// Minter signs sandbox-router scoped tokens with an Ed25519 private key.
type Minter struct {
	key   ed25519.PrivateKey
	keyID string
	ttl   time.Duration
}

// NewMinter validates key, keyID, and ttl and returns a token minter.
func NewMinter(key ed25519.PrivateKey, keyID string, ttl time.Duration) (*Minter, error) {
	if len(key) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("routerauth: private key must be %d bytes, got %d", ed25519.PrivateKeySize, len(key))
	}
	if !keyIDRe.MatchString(keyID) {
		return nil, fmt.Errorf("routerauth: invalid key ID %q", keyID)
	}
	if ttl < time.Second {
		return nil, fmt.Errorf("routerauth: ttl must be at least 1s, got %s", ttl)
	}
	return &Minter{key: append(ed25519.PrivateKey(nil), key...), keyID: keyID, ttl: ttl}, nil
}

// MintScopedToken returns a v2 scoped token binding namespace, sandbox name and UID,
// port, HTTP method, and path.
func (m *Minter) MintScopedToken(namespace, sandboxName, sandboxUID string, port int, method, path string) (string, error) {
	if m == nil {
		return "", errors.New("routerauth: minter is nil")
	}
	if sandboxUID == "" {
		return "", errors.New("routerauth: sandbox UID is required")
	}
	return authz.MintScopedTokenV2(m.key, m.keyID, authz.AuthorizationTarget{
		Namespace:   namespace,
		SandboxName: sandboxName,
		SandboxUID:  sandboxUID,
		Port:        port,
		Method:      method,
		Path:        path,
	}, m.ttl)
}

// LoadSigningKey loads an Ed25519 private key from path. Supported encodings:
//   - PKCS#8 PEM (-----BEGIN PRIVATE KEY-----)
//   - raw 32-byte seed
//   - raw 64-byte private key
//   - base64 (standard or raw URL) of either raw form
func LoadSigningKey(path string) (ed25519.PrivateKey, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read signing key: %w", err)
	}
	key, err := parseSigningKey(raw)
	if err != nil {
		return nil, fmt.Errorf("parse signing key %q: %w", path, err)
	}
	return key, nil
}

func parseSigningKey(raw []byte) (ed25519.PrivateKey, error) {
	if block, _ := pem.Decode(raw); block != nil {
		parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parse PKCS#8 private key: %w", err)
		}
		key, ok := parsed.(ed25519.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("PKCS#8 key is %T, want ed25519.PrivateKey", parsed)
		}
		return key, nil
	}

	trimmed := bytes.TrimSpace(raw)
	candidates := [][]byte{raw, trimmed}
	if decoded, err := base64.StdEncoding.DecodeString(string(trimmed)); err == nil {
		candidates = append(candidates, decoded)
	}
	if decoded, err := base64.RawURLEncoding.DecodeString(string(trimmed)); err == nil {
		candidates = append(candidates, decoded)
	}
	for _, candidate := range candidates {
		switch len(candidate) {
		case ed25519.SeedSize:
			return ed25519.NewKeyFromSeed(candidate), nil
		case ed25519.PrivateKeySize:
			return ed25519.PrivateKey(append([]byte(nil), candidate...)), nil
		}
	}
	return nil, fmt.Errorf("key must be a PKCS#8 PEM, %d-byte seed, or %d-byte private key", ed25519.SeedSize, ed25519.PrivateKeySize)
}

// VerificationKeysJSON renders the router's verification-key JSON document.
func VerificationKeysJSON(keys map[string]ed25519.PublicKey) ([]byte, error) {
	type entry struct {
		KeyID     string `json:"kid"`
		PublicKey string `json:"publicKey"`
	}
	type document struct {
		Keys []entry `json:"keys"`
	}
	if len(keys) == 0 {
		return nil, errors.New("routerauth: at least one verification key is required")
	}
	ids := make([]string, 0, len(keys))
	for id := range keys {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	doc := document{Keys: make([]entry, 0, len(ids))}
	for _, id := range ids {
		if !keyIDRe.MatchString(id) {
			return nil, fmt.Errorf("routerauth: invalid key ID %q", id)
		}
		key := keys[id]
		if len(key) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("routerauth: public key %q must be %d bytes, got %d", id, ed25519.PublicKeySize, len(key))
		}
		doc.Keys = append(doc.Keys, entry{
			KeyID:     id,
			PublicKey: base64.RawURLEncoding.EncodeToString(key),
		})
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("routerauth: marshal verification keys: %w", err)
	}
	return raw, nil
}
