package store

import (
	"bytes"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func testKEK() []byte {
	kek := make([]byte, 32)
	for i := range kek {
		kek[i] = byte(i + 1)
	}
	return kek
}

func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "broker.db"), testKEK())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestGrantRoundTrip(t *testing.T) {
	s := openTestStore(t)
	ctx := t.Context()
	expires := time.Now().Add(time.Hour).UTC().Truncate(time.Second)
	want := Grant{
		SandboxID:         "sb-1",
		Owner:             "alice",
		Provider:          "github",
		Profile:           "dev-coder",
		Repositories:      []string{"nakatanakatana/mytools"},
		Permissions:       map[string]string{"contents": "write"},
		GCPServiceAccount: "agent-dev@example.iam.gserviceaccount.com",
		GCPScopes:         []string{"https://www.googleapis.com/auth/cloud-platform"},
		AllowedTools:      []string{"get_file_contents", "create_pull_request"},
		ExpiresAt:         expires,
	}
	if err := s.PutGrant(ctx, want); err != nil {
		t.Fatalf("put grant: %v", err)
	}

	got, err := s.GetGrant(ctx, "sb-1", "github")
	if err != nil {
		t.Fatalf("get grant: %v", err)
	}
	if got.Owner != want.Owner || got.Profile != want.Profile || got.GCPServiceAccount != want.GCPServiceAccount {
		t.Fatalf("unexpected grant: %+v", got)
	}
	if len(got.Repositories) != 1 || got.Repositories[0] != want.Repositories[0] {
		t.Fatalf("repositories = %v", got.Repositories)
	}
	if got.Permissions["contents"] != "write" {
		t.Fatalf("permissions = %v", got.Permissions)
	}
	if !got.ExpiresAt.Equal(expires) {
		t.Fatalf("expires = %v, want %v", got.ExpiresAt, expires)
	}

	// Upsert replaces metadata but keeps the grant addressable.
	want.Profile = "readonly-investigator"
	want.Repositories = []string{"other/repo"}
	if err := s.PutGrant(ctx, want); err != nil {
		t.Fatalf("upsert grant: %v", err)
	}
	got, err = s.GetGrant(ctx, "sb-1", "github")
	if err != nil {
		t.Fatalf("get upserted grant: %v", err)
	}
	if got.Profile != "readonly-investigator" || len(got.Repositories) != 1 || got.Repositories[0] != "other/repo" {
		t.Fatalf("upsert not applied: %+v", got)
	}

	list, err := s.ListGrants(ctx, "sb-1")
	if err != nil {
		t.Fatalf("list grants: %v", err)
	}
	if len(list) != 1 || list[0].Provider != "github" {
		t.Fatalf("list = %+v", list)
	}

	if err := s.DeleteGrant(ctx, "sb-1", "github"); err != nil {
		t.Fatalf("delete grant: %v", err)
	}
	if _, err := s.GetGrant(ctx, "sb-1", "github"); err != ErrNotFound {
		t.Fatalf("get deleted grant error = %v, want ErrNotFound", err)
	}
}

func TestOAuthTokenEncryptedAtRestAndSurvivesReopen(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "broker.db")
	kek := testKEK()
	s, err := Open(t.Context(), dbPath, kek)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	ctx := t.Context()
	if err := s.PutGrant(ctx, Grant{SandboxID: "sb-1", Owner: "alice", Provider: "github"}); err != nil {
		t.Fatalf("put grant: %v", err)
	}
	want := OAuthToken{
		RefreshToken:         "refresh-plaintext-value",
		AccessToken:          "access-plaintext-value",
		AccessTokenExpiresAt: time.Now().Add(time.Hour).UTC().Truncate(time.Second),
	}
	if err := s.PutOAuthToken(ctx, "sb-1", "github", want); err != nil {
		t.Fatalf("put token: %v", err)
	}

	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	var refreshBlob, accessBlob []byte
	if err := raw.QueryRowContext(ctx, `SELECT refresh_token, access_token FROM oauth_tokens WHERE sandbox_id='sb-1' AND provider='github'`).Scan(&refreshBlob, &accessBlob); err != nil {
		t.Fatalf("read raw token columns: %v", err)
	}
	_ = raw.Close()
	if bytes.Contains(refreshBlob, []byte(want.RefreshToken)) || bytes.Contains(accessBlob, []byte(want.AccessToken)) {
		t.Fatal("OAuth token plaintext found in SQLite")
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	s, err = Open(ctx, dbPath, kek)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer func() { _ = s.Close() }()
	got, err := s.GetOAuthToken(ctx, "sb-1", "github")
	if err != nil {
		t.Fatalf("get token after reopen: %v", err)
	}
	if got.RefreshToken != want.RefreshToken || got.AccessToken != want.AccessToken || !got.AccessTokenExpiresAt.Equal(want.AccessTokenExpiresAt) {
		t.Fatalf("token mismatch: %+v", got)
	}

	// A different KEK must not decrypt persisted tokens.
	bad, err := Open(ctx, dbPath, bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatalf("open with wrong KEK: %v", err)
	}
	defer func() { _ = bad.Close() }()
	if _, err := bad.GetOAuthToken(ctx, "sb-1", "github"); err == nil {
		t.Fatal("decrypted token with wrong KEK")
	}
}

func TestExpiryAndCleanup(t *testing.T) {
	s := openTestStore(t)
	ctx := t.Context()
	if err := s.PutGrant(ctx, Grant{SandboxID: "expired", Owner: "alice", Provider: "github", ExpiresAt: time.Now().Add(-time.Minute)}); err != nil {
		t.Fatalf("put expired grant: %v", err)
	}
	if err := s.PutGrant(ctx, Grant{SandboxID: "live", Owner: "alice", Provider: "github", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
		t.Fatalf("put live grant: %v", err)
	}
	if _, err := s.GetGrant(ctx, "expired", "github"); err != ErrNotFound {
		t.Fatalf("expired grant get error = %v, want ErrNotFound", err)
	}
	if err := s.PutOAuthToken(ctx, "expired", "github", OAuthToken{RefreshToken: "r"}); err != nil {
		t.Fatalf("put token for expired grant: %v", err)
	}

	deleted, err := s.DeleteExpired(ctx)
	if err != nil {
		t.Fatalf("delete expired: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("deleted = %d, want 1", deleted)
	}
	if _, err := s.GetOAuthToken(ctx, "expired", "github"); err != ErrNotFound {
		t.Fatalf("expired token still present: %v", err)
	}
	if _, err := s.GetGrant(ctx, "live", "github"); err != nil {
		t.Fatalf("live grant removed: %v", err)
	}
}

func TestDeleteSandbox(t *testing.T) {
	s := openTestStore(t)
	ctx := t.Context()
	for _, provider := range []string{"github", "gcp"} {
		if err := s.PutGrant(ctx, Grant{SandboxID: "sb-1", Owner: "alice", Provider: provider}); err != nil {
			t.Fatalf("put %s grant: %v", provider, err)
		}
	}
	if err := s.PutOAuthToken(ctx, "sb-1", "github", OAuthToken{RefreshToken: "r"}); err != nil {
		t.Fatalf("put token: %v", err)
	}
	if err := s.DeleteSandbox(ctx, "sb-1"); err != nil {
		t.Fatalf("delete sandbox: %v", err)
	}
	list, err := s.ListGrants(ctx, "sb-1")
	if err != nil {
		t.Fatalf("list grants: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("grants remain: %+v", list)
	}
	if _, err := s.GetOAuthToken(ctx, "sb-1", "github"); err != ErrNotFound {
		t.Fatalf("token remains: %v", err)
	}
}
