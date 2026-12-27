// Package store persists sandbox grants and encrypted OAuth tokens.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// ErrNotFound is returned when a grant, token, or sandbox record does not exist
// (or has expired).
var ErrNotFound = errors.New("not found")

// Grant is the non-secret metadata for one provider grant.
type Grant struct {
	SandboxID         string            `json:"sandbox_id"`
	Owner             string            `json:"owner"`
	Provider          string            `json:"provider"`
	Profile           string            `json:"profile,omitempty"`
	Repositories      []string          `json:"repositories,omitempty"`
	Permissions       map[string]string `json:"permissions,omitempty"`
	GCPServiceAccount string            `json:"gcp_sa,omitempty"`
	GCPScopes         []string          `json:"gcp_scopes,omitempty"`
	AllowedTools      []string          `json:"allowed_tools,omitempty"`
	AllowedNamespaces []string          `json:"allowed_namespaces,omitempty"`
	ExpiresAt         time.Time         `json:"expires_at,omitempty"`
	CreatedAt         time.Time         `json:"created_at,omitempty"`
	UpdatedAt         time.Time         `json:"updated_at,omitempty"`
}

// OAuthToken is the non-reissuable user OAuth state for a grant. It is encrypted
// at rest and never returned by the Admin API.
type OAuthToken struct {
	RefreshToken         string    `json:"-"`
	AccessToken          string    `json:"-"`
	AccessTokenExpiresAt time.Time `json:"-"`
}

// Store is a SQLite-backed grant store with AES-256-GCM token encryption.
type Store struct {
	db  *sql.DB
	box *cipherBox
	now func() time.Time
}

const schema = `
CREATE TABLE IF NOT EXISTS grants (
	sandbox_id TEXT NOT NULL,
	provider TEXT NOT NULL,
	owner TEXT NOT NULL,
	profile TEXT NOT NULL DEFAULT '',
	repositories TEXT NOT NULL DEFAULT '[]',
	permissions TEXT NOT NULL DEFAULT '{}',
	gcp_sa TEXT NOT NULL DEFAULT '',
	gcp_scopes TEXT NOT NULL DEFAULT '[]',
	allowed_tools TEXT NOT NULL DEFAULT '[]',
	allowed_namespaces TEXT NOT NULL DEFAULT '[]',
	expires_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (sandbox_id, provider)
);
CREATE INDEX IF NOT EXISTS grants_expires_at ON grants(expires_at);
CREATE TABLE IF NOT EXISTS oauth_tokens (
	sandbox_id TEXT NOT NULL,
	provider TEXT NOT NULL,
	refresh_token BLOB,
	access_token BLOB,
	access_token_expires_at INTEGER NOT NULL DEFAULT 0,
	updated_at INTEGER NOT NULL,
	PRIMARY KEY (sandbox_id, provider),
	FOREIGN KEY (sandbox_id, provider) REFERENCES grants(sandbox_id, provider) ON DELETE CASCADE
);
`

// Open opens (and initializes) the broker database.
func Open(ctx context.Context, databasePath string, kek []byte) (*Store, error) {
	box, err := newCipherBox(kek)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", sqliteDSN(databasePath))
	if err != nil {
		return nil, fmt.Errorf("open SQLite database: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping SQLite database: %w", err)
	}
	if _, err := db.ExecContext(ctx, schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("apply credential-broker schema: %w", err)
	}
	if err := ensureColumn(ctx, db, "grants", "allowed_namespaces", "TEXT NOT NULL DEFAULT '[]'"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate credential-broker schema: %w", err)
	}
	return &Store{db: db, box: box, now: time.Now}, nil
}

func ensureColumn(ctx context.Context, db *sql.DB, table, column, definition string) error {
	rows, err := db.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var (
			cid       int
			name      string
			colType   string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &pk); err != nil {
			return err
		}
		if name == column {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column, definition))
	return err
}

func sqliteDSN(databasePath string) string {
	params := url.Values{}
	params.Add("_pragma", "busy_timeout(5000)")
	params.Add("_pragma", "journal_mode(WAL)")
	params.Add("_pragma", "foreign_keys(ON)")
	params.Add("_pragma", "synchronous(NORMAL)")
	params.Add("_txlock", "immediate")
	return (&url.URL{
		Scheme:   "file",
		Path:     filepath.ToSlash(databasePath),
		RawQuery: params.Encode(),
	}).String()
}

// Close closes the underlying database.
func (s *Store) Close() error { return s.db.Close() }

// Ping verifies database availability.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// PutGrant inserts or updates grant metadata. OAuth tokens are managed separately.
func (s *Store) PutGrant(ctx context.Context, g Grant) error {
	if g.SandboxID == "" || g.Provider == "" || g.Owner == "" {
		return errors.New("grant requires sandbox_id, provider, and owner")
	}
	now := s.now().UTC()
	repositories, err := marshalStrings(g.Repositories)
	if err != nil {
		return err
	}
	permissions, err := marshalMap(g.Permissions)
	if err != nil {
		return err
	}
	scopes, err := marshalStrings(g.GCPScopes)
	if err != nil {
		return err
	}
	allowed, err := marshalStrings(g.AllowedTools)
	if err != nil {
		return err
	}
	allowedNamespaces, err := marshalStrings(g.AllowedNamespaces)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO grants (
	sandbox_id, provider, owner, profile, repositories, permissions, gcp_sa,
	gcp_scopes, allowed_tools, allowed_namespaces, expires_at, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(sandbox_id, provider) DO UPDATE SET
	owner=excluded.owner,
	profile=excluded.profile,
	repositories=excluded.repositories,
	permissions=excluded.permissions,
	gcp_sa=excluded.gcp_sa,
	gcp_scopes=excluded.gcp_scopes,
	allowed_tools=excluded.allowed_tools,
	allowed_namespaces=excluded.allowed_namespaces,
	expires_at=excluded.expires_at,
	updated_at=excluded.updated_at`,
		g.SandboxID, g.Provider, g.Owner, g.Profile, repositories, permissions,
		g.GCPServiceAccount, scopes, allowed, allowedNamespaces, unixOrZero(g.ExpiresAt), now.Unix(), now.Unix())
	if err != nil {
		return fmt.Errorf("put grant %s/%s: %w", g.SandboxID, g.Provider, err)
	}
	return nil
}

// GetGrant returns a non-expired grant.
func (s *Store) GetGrant(ctx context.Context, sandboxID, provider string) (*Grant, error) {
	row := s.db.QueryRowContext(ctx, grantSelect+` WHERE sandbox_id=? AND provider=? AND (expires_at=0 OR expires_at > ?)`,
		sandboxID, provider, s.now().Unix())
	g, err := scanGrant(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get grant %s/%s: %w", sandboxID, provider, err)
	}
	return &g, nil
}

// ListGrants returns all non-expired grants for a sandbox.
func (s *Store) ListGrants(ctx context.Context, sandboxID string) ([]Grant, error) {
	rows, err := s.db.QueryContext(ctx, grantSelect+` WHERE sandbox_id=? AND (expires_at=0 OR expires_at > ?) ORDER BY provider`,
		sandboxID, s.now().Unix())
	if err != nil {
		return nil, fmt.Errorf("list grants for %s: %w", sandboxID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []Grant
	for rows.Next() {
		g, err := scanGrant(rows)
		if err != nil {
			return nil, fmt.Errorf("scan grant: %w", err)
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// DeleteGrant removes a grant and any associated OAuth token.
func (s *Store) DeleteGrant(ctx context.Context, sandboxID, provider string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM oauth_tokens WHERE sandbox_id=? AND provider=?`, sandboxID, provider); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM grants WHERE sandbox_id=? AND provider=?`, sandboxID, provider); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteSandbox removes every grant and token for a sandbox.
func (s *Store) DeleteSandbox(ctx context.Context, sandboxID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM oauth_tokens WHERE sandbox_id=?`, sandboxID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM grants WHERE sandbox_id=?`, sandboxID); err != nil {
		return err
	}
	return tx.Commit()
}

// PutOAuthToken encrypts and upserts OAuth state for an existing grant.
func (s *Store) PutOAuthToken(ctx context.Context, sandboxID, provider string, token OAuthToken) error {
	if token.RefreshToken == "" && token.AccessToken == "" {
		return errors.New("OAuth token requires a refresh token or access token")
	}
	refresh, err := s.encryptToken(sandboxID, provider, "refresh", token.RefreshToken)
	if err != nil {
		return err
	}
	access, err := s.encryptToken(sandboxID, provider, "access", token.AccessToken)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO oauth_tokens (sandbox_id, provider, refresh_token, access_token, access_token_expires_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(sandbox_id, provider) DO UPDATE SET
	refresh_token=excluded.refresh_token,
	access_token=excluded.access_token,
	access_token_expires_at=excluded.access_token_expires_at,
	updated_at=excluded.updated_at`,
		sandboxID, provider, refresh, access, unixOrZero(token.AccessTokenExpiresAt), s.now().UTC().Unix())
	if err != nil {
		return fmt.Errorf("put OAuth token %s/%s: %w", sandboxID, provider, err)
	}
	return nil
}

// GetOAuthToken decrypts OAuth state. It returns ErrNotFound when absent.
func (s *Store) GetOAuthToken(ctx context.Context, sandboxID, provider string) (*OAuthToken, error) {
	var refreshBlob, accessBlob []byte
	var expires int64
	err := s.db.QueryRowContext(ctx,
		`SELECT refresh_token, access_token, access_token_expires_at FROM oauth_tokens WHERE sandbox_id=? AND provider=?`,
		sandboxID, provider).Scan(&refreshBlob, &accessBlob, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get OAuth token %s/%s: %w", sandboxID, provider, err)
	}
	refresh, err := s.decryptToken(sandboxID, provider, "refresh", refreshBlob)
	if err != nil {
		return nil, err
	}
	access, err := s.decryptToken(sandboxID, provider, "access", accessBlob)
	if err != nil {
		return nil, err
	}
	return &OAuthToken{
		RefreshToken:         refresh,
		AccessToken:          access,
		AccessTokenExpiresAt: timeFromUnix(expires),
	}, nil
}

// DeleteExpired removes expired grants (and cascaded tokens). It returns the
// number of grants removed.
func (s *Store) DeleteExpired(ctx context.Context) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `DELETE FROM grants WHERE expires_at > 0 AND expires_at <= ?`, s.now().Unix())
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	// Defensive orphan cleanup for databases opened without FK enforcement.
	if _, err := tx.ExecContext(ctx, `DELETE FROM oauth_tokens WHERE NOT EXISTS (
		SELECT 1 FROM grants g WHERE g.sandbox_id=oauth_tokens.sandbox_id AND g.provider=oauth_tokens.provider
	)`); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return int(n), nil
}

func (s *Store) encryptToken(sandboxID, provider, kind, plaintext string) ([]byte, error) {
	if plaintext == "" {
		return nil, nil
	}
	ct, err := s.box.encrypt([]byte(plaintext), tokenAAD(sandboxID, provider, kind))
	if err != nil {
		return nil, fmt.Errorf("encrypt %s token: %w", kind, err)
	}
	return ct, nil
}

func (s *Store) decryptToken(sandboxID, provider, kind string, ciphertext []byte) (string, error) {
	pt, err := s.box.decrypt(ciphertext, tokenAAD(sandboxID, provider, kind))
	if err != nil {
		return "", fmt.Errorf("decrypt %s token: %w", kind, err)
	}
	return string(pt), nil
}

func tokenAAD(sandboxID, provider, kind string) []byte {
	return []byte("credential-broker/oauth/" + sandboxID + "/" + provider + "/" + kind)
}

const grantSelect = `SELECT sandbox_id, provider, owner, profile, repositories, permissions, gcp_sa, gcp_scopes, allowed_tools, allowed_namespaces, expires_at, created_at, updated_at FROM grants`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanGrant(row rowScanner) (Grant, error) {
	var (
		g                                   Grant
		repositories, permissions           string
		gcpScopes, allowedTools, allowedNS  string
		expiresAt, createdAt, updated       int64
	)
	if err := row.Scan(&g.SandboxID, &g.Provider, &g.Owner, &g.Profile, &repositories, &permissions,
		&g.GCPServiceAccount, &gcpScopes, &allowedTools, &allowedNS, &expiresAt, &createdAt, &updated); err != nil {
		return Grant{}, err
	}
	if err := json.Unmarshal([]byte(repositories), &g.Repositories); err != nil {
		return Grant{}, fmt.Errorf("decode repositories: %w", err)
	}
	if err := json.Unmarshal([]byte(permissions), &g.Permissions); err != nil {
		return Grant{}, fmt.Errorf("decode permissions: %w", err)
	}
	if err := json.Unmarshal([]byte(gcpScopes), &g.GCPScopes); err != nil {
		return Grant{}, fmt.Errorf("decode gcp scopes: %w", err)
	}
	if err := json.Unmarshal([]byte(allowedTools), &g.AllowedTools); err != nil {
		return Grant{}, fmt.Errorf("decode allowed tools: %w", err)
	}
	if err := json.Unmarshal([]byte(allowedNS), &g.AllowedNamespaces); err != nil {
		return Grant{}, fmt.Errorf("decode allowed namespaces: %w", err)
	}
	g.ExpiresAt = timeFromUnix(expiresAt)
	g.CreatedAt = timeFromUnix(createdAt)
	g.UpdatedAt = timeFromUnix(updated)
	return g, nil
}

func marshalStrings(v []string) (string, error) {
	if v == nil {
		return "[]", nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func marshalMap(v map[string]string) (string, error) {
	if v == nil {
		return "{}", nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func unixOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UTC().Unix()
}

func timeFromUnix(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.Unix(v, 0).UTC()
}
