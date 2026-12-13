package routerauth

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sigs.k8s.io/agent-sandbox/sandbox-router/authz"
)

const testKeyID = "control-test"

func TestMinter_ProducesTokensVerifiableByRouterAuthz(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	m, err := NewMinter(priv, testKeyID, time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	token, err := m.MintScopedToken("sandbox", "dev-1", "uid-1", 4096, http.MethodGet, "/assets/app.js")
	if err != nil {
		t.Fatalf("mint: %v", err)
	}

	authorizer, err := authz.NewScopedTokenAuthorizer(authz.ScopedTokenOptions{
		VerificationKeys: map[string]ed25519.PublicKey{testKeyID: pub},
	})
	if err != nil {
		t.Fatalf("new authorizer: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	target := authz.AuthorizationTarget{
		Namespace:   "sandbox",
		SandboxName: "dev-1",
		SandboxUID:  "uid-1",
		Port:        4096,
		Method:      http.MethodGet,
		Path:        "/assets/app.js",
	}
	if err := authorizer.Authorize(req.Context(), req, target); err != nil {
		t.Fatalf("router rejected minted token: %v", err)
	}

	for _, mismatch := range []struct {
		name   string
		target authz.AuthorizationTarget
	}{
		{name: "sandbox name", target: authz.AuthorizationTarget{Namespace: "sandbox", SandboxName: "dev-2", SandboxUID: "uid-1", Port: 4096, Method: http.MethodGet, Path: "/assets/app.js"}},
		{name: "sandbox uid", target: authz.AuthorizationTarget{Namespace: "sandbox", SandboxName: "dev-1", SandboxUID: "uid-2", Port: 4096, Method: http.MethodGet, Path: "/assets/app.js"}},
		{name: "port", target: authz.AuthorizationTarget{Namespace: "sandbox", SandboxName: "dev-1", SandboxUID: "uid-1", Port: 4097, Method: http.MethodGet, Path: "/assets/app.js"}},
		{name: "path", target: authz.AuthorizationTarget{Namespace: "sandbox", SandboxName: "dev-1", SandboxUID: "uid-1", Port: 4096, Method: http.MethodGet, Path: "/other"}},
		{name: "method", target: authz.AuthorizationTarget{Namespace: "sandbox", SandboxName: "dev-1", SandboxUID: "uid-1", Port: 4096, Method: http.MethodPost, Path: "/assets/app.js"}},
	} {
		t.Run("rejects_"+mismatch.name, func(t *testing.T) {
			req := httptest.NewRequest(mismatch.target.Method, mismatch.target.Path, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			if err := authorizer.Authorize(req.Context(), req, mismatch.target); err == nil {
				t.Fatal("authorizer accepted token for mismatched target")
			}
		})
	}
}

func TestMinter_Expires(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	m, err := NewMinter(priv, testKeyID, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	token, err := m.MintScopedToken("sandbox", "dev-1", "uid-1", 4096, http.MethodGet, "/")
	if err != nil {
		t.Fatal(err)
	}
	authorizer, err := authz.NewScopedTokenAuthorizer(authz.ScopedTokenOptions{
		VerificationKeys: map[string]ed25519.PublicKey{testKeyID: pub},
		Clock:            func() time.Time { return time.Now().Add(2 * time.Second) },
	})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	if err := authorizer.Authorize(req.Context(), req, authz.AuthorizationTarget{
		Namespace: "sandbox", SandboxName: "dev-1", SandboxUID: "uid-1", Port: 4096, Method: http.MethodGet, Path: "/",
	}); err == nil {
		t.Fatal("authorizer accepted expired token")
	}
}

func TestNewMinter_Validation(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewMinter(priv, "bad key", time.Minute); err == nil {
		t.Fatal("accepted invalid key ID")
	}
	if _, err := NewMinter(priv, testKeyID, 0); err == nil {
		t.Fatal("accepted zero TTL")
	}
	if _, err := NewMinter(priv[:16], testKeyID, time.Minute); err == nil {
		t.Fatal("accepted short private key")
	}
}

func TestLoadSigningKey(t *testing.T) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()

	seedPath := filepath.Join(dir, "seed")
	if err := os.WriteFile(seedPath, priv.Seed(), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadSigningKey(seedPath)
	if err != nil {
		t.Fatalf("load seed: %v", err)
	}
	if !loaded.Equal(priv) {
		t.Fatal("seed key mismatch")
	}

	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	pemPath := filepath.Join(dir, "key.pem")
	if err := os.WriteFile(pemPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err = LoadSigningKey(pemPath)
	if err != nil {
		t.Fatalf("load PEM: %v", err)
	}
	if !loaded.Equal(priv) {
		t.Fatal("PEM key mismatch")
	}

	base64Path := filepath.Join(dir, "seed.b64")
	if err := os.WriteFile(base64Path, []byte(base64.StdEncoding.EncodeToString(priv.Seed())+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err = LoadSigningKey(base64Path)
	if err != nil {
		t.Fatalf("load base64 seed: %v", err)
	}
	if !loaded.Equal(priv) {
		t.Fatal("base64 seed key mismatch")
	}

	badPath := filepath.Join(dir, "bad")
	if err := os.WriteFile(badPath, []byte("not a key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadSigningKey(badPath); err == nil {
		t.Fatal("accepted invalid key file")
	}
}

func TestVerificationKeysJSON_RoundTripsThroughRouterParser(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := VerificationKeysJSON(map[string]ed25519.PublicKey{testKeyID: pub})
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := authz.ParseScopedTokenVerificationKeys(raw)
	if err != nil {
		t.Fatalf("router parser rejected generated key set: %v", err)
	}
	if !parsed[testKeyID].Equal(pub) {
		t.Fatal("round-tripped public key mismatch")
	}
}
