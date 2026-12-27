package automation

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

// ErrNotFound is returned when a hook or run does not exist.
var ErrNotFound = errors.New("not found")

const (
	TargetTypeSandbox     = "sandbox"
	TargetTypeTriggerRule = "trigger_rule"

	AuthTypeBearer     = "bearer"
	AuthTypeHMACSHA256 = "hmac_sha256"

	RunStatusQueued          = "queued"
	RunStatusRunning         = "running"
	RunStatusWaitingApproval = "waiting_approval"
	RunStatusCompleted       = "completed"
	RunStatusFailed          = "failed"
	RunStatusResolved        = "resolved"
)

// Hook represents a dynamic webhook binding persisted in SQLite.
type Hook struct {
	ID            string     `json:"id"`
	TargetType    string     `json:"target_type"`
	TargetName    string     `json:"target_name"`
	SandboxUID    string     `json:"sandbox_uid,omitempty"`
	AllowedSource string     `json:"allowed_source,omitempty"`
	AuthType      string     `json:"auth_type"`
	Secret        string     `json:"-"`
	Enabled       bool       `json:"enabled"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// Run represents a source-agnostic automated triage/remediation execution.
type Run struct {
	ID          string            `json:"id"`
	Source      string            `json:"source"`
	RuleName    string            `json:"rule_name"`
	DedupeKey   string            `json:"dedupe_key"`
	Title       string            `json:"title"`
	Severity    string            `json:"severity"`
	Scope       map[string]string `json:"scope,omitempty"`
	PayloadJSON string            `json:"payload_json,omitempty"`
	SandboxName string            `json:"sandbox_name,omitempty"`
	SandboxUID  string            `json:"sandbox_uid,omitempty"`
	Status      string            `json:"status"`
	SummaryMD   string            `json:"summary_md,omitempty"`
	CreatedAt   time.Time         `json:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at"`
}

// Store persists dynamic hooks, runs, and approvals in SQLite.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

const automationSchema = `
CREATE TABLE IF NOT EXISTS hooks (
	id TEXT PRIMARY KEY,
	target_type TEXT NOT NULL,
	target_name TEXT NOT NULL,
	sandbox_uid TEXT NOT NULL DEFAULT '',
	allowed_source TEXT NOT NULL DEFAULT '',
	auth_type TEXT NOT NULL DEFAULT 'bearer',
	secret TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	expires_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS hooks_target_idx ON hooks(target_type, target_name);
CREATE INDEX IF NOT EXISTS hooks_expires_idx ON hooks(expires_at);

CREATE TABLE IF NOT EXISTS runs (
	id TEXT PRIMARY KEY,
	source TEXT NOT NULL,
	rule_name TEXT NOT NULL,
	dedupe_key TEXT NOT NULL,
	title TEXT NOT NULL,
	severity TEXT NOT NULL DEFAULT '',
	scope_json TEXT NOT NULL DEFAULT '{}',
	payload_json TEXT NOT NULL DEFAULT '{}',
	sandbox_name TEXT NOT NULL DEFAULT '',
	sandbox_uid TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	summary_md TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS runs_dedupe_idx ON runs(dedupe_key, created_at DESC);
CREATE INDEX IF NOT EXISTS runs_rule_status_idx ON runs(rule_name, status);

CREATE TABLE IF NOT EXISTS approvals (
	id TEXT PRIMARY KEY,
	run_id TEXT NOT NULL,
	status TEXT NOT NULL,
	root_cause_md TEXT NOT NULL DEFAULT '',
	plan_md TEXT NOT NULL DEFAULT '',
	rollback_md TEXT NOT NULL DEFAULT '',
	requested_grants_json TEXT NOT NULL DEFAULT '{}',
	approved_grants_json TEXT NOT NULL DEFAULT '{}',
	approved_by TEXT NOT NULL DEFAULT '',
	grant_expires_at INTEGER NOT NULL DEFAULT 0,
	decided_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	FOREIGN KEY (run_id) REFERENCES runs(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS approvals_run_idx ON approvals(run_id);
`

// OpenStore opens (and migrates) the automation SQLite database.
func OpenStore(ctx context.Context, dbPath string) (*Store, error) {
	var dsn string
	if dbPath == "" || dbPath == ":memory:" {
		dsn = "file:automation?mode=memory&cache=shared&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)"
	} else {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o700); err != nil {
			return nil, fmt.Errorf("create automation db dir: %w", err)
		}
		params := url.Values{}
		params.Add("_pragma", "busy_timeout(5000)")
		params.Add("_pragma", "journal_mode(WAL)")
		params.Add("_pragma", "foreign_keys(ON)")
		params.Add("_pragma", "synchronous(NORMAL)")
		params.Add("_txlock", "immediate")
		dsn = (&url.URL{
			Scheme:   "file",
			Path:     filepath.ToSlash(dbPath),
			RawQuery: params.Encode(),
		}).String()
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open automation sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping automation sqlite: %w", err)
	}
	if _, err := db.ExecContext(ctx, automationSchema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("apply automation schema: %w", err)
	}
	return &Store{db: db, now: time.Now}, nil
}

// Close closes the underlying SQLite connection.
func (s *Store) Close() error { return s.db.Close() }

// PutHook upserts a dynamic hook record.
func (s *Store) PutHook(ctx context.Context, h Hook) error {
	if h.ID == "" || h.TargetType == "" || h.TargetName == "" || h.Secret == "" {
		return errors.New("hook requires id, target_type, target_name, and secret")
	}
	if h.AuthType == "" {
		h.AuthType = AuthTypeBearer
	}
	now := s.now().UTC().Unix()
	enabled := 0
	if h.Enabled {
		enabled = 1
	}
	var exp int64
	if h.ExpiresAt != nil && !h.ExpiresAt.IsZero() {
		exp = h.ExpiresAt.UTC().Unix()
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO hooks (id, target_type, target_name, sandbox_uid, allowed_source, auth_type, secret, enabled, expires_at, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	target_type=excluded.target_type,
	target_name=excluded.target_name,
	sandbox_uid=excluded.sandbox_uid,
	allowed_source=excluded.allowed_source,
	auth_type=excluded.auth_type,
	secret=excluded.secret,
	enabled=excluded.enabled,
	expires_at=excluded.expires_at,
	updated_at=excluded.updated_at`,
		h.ID, h.TargetType, h.TargetName, h.SandboxUID, h.AllowedSource, h.AuthType, h.Secret, enabled, exp, now, now)
	return err
}

// GetHook fetches a hook by ID (regardless of enabled/expiry so callers can decide).
func (s *Store) GetHook(ctx context.Context, id string) (*Hook, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, target_type, target_name, sandbox_uid, allowed_source, auth_type, secret, enabled, expires_at, created_at, updated_at FROM hooks WHERE id=?`, id)
	h, err := scanHook(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &h, nil
}

// ListHooks returns all hooks ordered by creation time descending.
func (s *Store) ListHooks(ctx context.Context) ([]Hook, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, target_type, target_name, sandbox_uid, allowed_source, auth_type, secret, enabled, expires_at, created_at, updated_at FROM hooks ORDER BY created_at DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Hook
	for rows.Next() {
		h, err := scanHook(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// DeleteHook removes a hook by ID.
func (s *Store) DeleteHook(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM hooks WHERE id=?`, id)
	return err
}

// DeleteExpiredHooks removes hooks whose expires_at has passed.
func (s *Store) DeleteExpiredHooks(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM hooks WHERE expires_at > 0 AND expires_at <= ?`, s.now().UTC().Unix())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// CreateRun inserts a new Run record.
func (s *Store) CreateRun(ctx context.Context, r Run) error {
	now := s.now().UTC()
	if r.CreatedAt.IsZero() {
		r.CreatedAt = now
	}
	r.UpdatedAt = now
	scopeRaw, err := json.Marshal(r.Scope)
	if err != nil || len(r.Scope) == 0 {
		scopeRaw = []byte("{}")
	}
	payload := r.PayloadJSON
	if payload == "" {
		payload = "{}"
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO runs (id, source, rule_name, dedupe_key, title, severity, scope_json, payload_json, sandbox_name, sandbox_uid, status, summary_md, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.Source, r.RuleName, r.DedupeKey, r.Title, r.Severity, string(scopeRaw), payload,
		r.SandboxName, r.SandboxUID, r.Status, r.SummaryMD, r.CreatedAt.Unix(), r.UpdatedAt.Unix())
	return err
}

// UpdateRun updates mutable fields of an existing Run.
func (s *Store) UpdateRun(ctx context.Context, r Run) error {
	now := s.now().UTC().Unix()
	_, err := s.db.ExecContext(ctx, `
UPDATE runs SET sandbox_name=?, sandbox_uid=?, status=?, summary_md=?, updated_at=? WHERE id=?`,
		r.SandboxName, r.SandboxUID, r.Status, r.SummaryMD, now, r.ID)
	return err
}

// GetRun returns one Run by ID.
func (s *Store) GetRun(ctx context.Context, id string) (*Run, error) {
	row := s.db.QueryRowContext(ctx, runSelect+` WHERE id=?`, id)
	r, err := scanRun(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// ListRuns returns recent runs ordered newest first.
func (s *Store) ListRuns(ctx context.Context, limit int) ([]Run, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, runSelect+` ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListRunningRuns returns all runs currently in queued or running state.
func (s *Store) ListRunningRuns(ctx context.Context) ([]Run, error) {
	rows, err := s.db.QueryContext(ctx, runSelect+` WHERE status IN (?, ?) ORDER BY created_at ASC`, RunStatusQueued, RunStatusRunning)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Run
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// FindActiveRunByDedupeKey returns an active (queued/running/waiting_approval) run for dedupeKey.
func (s *Store) FindActiveRunByDedupeKey(ctx context.Context, ruleName, dedupeKey string) (*Run, error) {
	row := s.db.QueryRowContext(ctx, runSelect+` WHERE rule_name=? AND dedupe_key=? AND status IN (?, ?, ?) ORDER BY created_at DESC LIMIT 1`,
		ruleName, dedupeKey, RunStatusQueued, RunStatusRunning, RunStatusWaitingApproval)
	r, err := scanRun(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// LatestRunByDedupeKey returns the most recent run for ruleName and dedupeKey.
func (s *Store) LatestRunByDedupeKey(ctx context.Context, ruleName, dedupeKey string) (*Run, error) {
	row := s.db.QueryRowContext(ctx, runSelect+` WHERE rule_name=? AND dedupe_key=? ORDER BY created_at DESC LIMIT 1`,
		ruleName, dedupeKey)
	r, err := scanRun(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// CountActiveRunsByRule counts queued/running/waiting_approval runs for ruleName.
func (s *Store) CountActiveRunsByRule(ctx context.Context, ruleName string) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM runs WHERE rule_name=? AND status IN (?, ?, ?)`,
		ruleName, RunStatusQueued, RunStatusRunning, RunStatusWaitingApproval).Scan(&count)
	return count, err
}

// ResolveRunsByDedupeKey transitions active or waiting_approval runs for dedupeKey to resolved
// and cancels any pending approvals for those runs.
func (s *Store) ResolveRunsByDedupeKey(ctx context.Context, ruleName, dedupeKey, summary string) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	now := s.now().UTC().Unix()
	if _, err := tx.ExecContext(ctx, `
UPDATE approvals SET status='cancelled', decided_at=?
WHERE status='pending' AND run_id IN (
	SELECT id FROM runs WHERE rule_name=? AND dedupe_key=? AND status IN (?, ?, ?)
)`, now, ruleName, dedupeKey, RunStatusQueued, RunStatusRunning, RunStatusWaitingApproval); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `
UPDATE runs SET status=?, summary_md=CASE WHEN summary_md='' THEN ? ELSE summary_md END, updated_at=?
WHERE rule_name=? AND dedupe_key=? AND status IN (?, ?, ?)`,
		RunStatusResolved, summary, now, ruleName, dedupeKey, RunStatusQueued, RunStatusRunning, RunStatusWaitingApproval)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

const runSelect = `SELECT id, source, rule_name, dedupe_key, title, severity, scope_json, payload_json, sandbox_name, sandbox_uid, status, summary_md, created_at, updated_at FROM runs`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanHook(row rowScanner) (Hook, error) {
	var (
		h         Hook
		enabled   int
		expiresAt int64
		createdAt int64
		updatedAt int64
	)
	if err := row.Scan(&h.ID, &h.TargetType, &h.TargetName, &h.SandboxUID, &h.AllowedSource,
		&h.AuthType, &h.Secret, &enabled, &expiresAt, &createdAt, &updatedAt); err != nil {
		return Hook{}, err
	}
	h.Enabled = enabled != 0
	if expiresAt > 0 {
		t := time.Unix(expiresAt, 0).UTC()
		h.ExpiresAt = &t
	}
	h.CreatedAt = time.Unix(createdAt, 0).UTC()
	h.UpdatedAt = time.Unix(updatedAt, 0).UTC()
	return h, nil
}

func scanRun(row rowScanner) (Run, error) {
	var (
		r         Run
		scopeJSON string
		createdAt int64
		updatedAt int64
	)
	if err := row.Scan(&r.ID, &r.Source, &r.RuleName, &r.DedupeKey, &r.Title, &r.Severity,
		&scopeJSON, &r.PayloadJSON, &r.SandboxName, &r.SandboxUID, &r.Status, &r.SummaryMD,
		&createdAt, &updatedAt); err != nil {
		return Run{}, err
	}
	if scopeJSON != "" {
		_ = json.Unmarshal([]byte(scopeJSON), &r.Scope)
	}
	r.CreatedAt = time.Unix(createdAt, 0).UTC()
	r.UpdatedAt = time.Unix(updatedAt, 0).UTC()
	return r, nil
}
