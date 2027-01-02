package sshgw

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestKeyStore_ClearsRevokedKeysWhenRefreshReturnsEmptyOK(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatalf("new ssh pubkey: %v", err)
	}
	authorizedLine := string(ssh.MarshalAuthorizedKey(sshPub))

	var revoked atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		if !revoked.Load() {
			_, _ = w.Write([]byte(authorizedLine))
		}
	}))
	defer srv.Close()

	ks := NewKeyStore(KeyStoreOptions{
		GitHubUsers:   []string{"alice"},
		GitHubBaseURL: srv.URL,
	})
	if err := ks.Refresh(context.Background()); err != nil {
		t.Fatalf("initial refresh failed: %v", err)
	}
	if !ks.Authorize(sshPub) {
		t.Fatalf("expected key to be authorized before revocation")
	}

	// Revoke all keys (200 OK with empty body)
	revoked.Store(true)
	_ = ks.Refresh(context.Background())

	if ks.Count() != 0 {
		t.Fatalf("expected revoked keys to be cleared, got count %d", ks.Count())
	}
	if ks.Authorize(sshPub) {
		t.Fatalf("revoked key must not remain authorized")
	}
}
