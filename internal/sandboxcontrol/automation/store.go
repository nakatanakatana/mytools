package automation

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	automationsqlc "github.com/nakatanakatana/mytools/internal/sandboxcontrol/automation/sqlc"
	_ "modernc.org/sqlite"
)

//go:embed sql/schema.sql
var automationSchema string

// ErrNotFound is returned when a hook or run does not exist.
var ErrNotFound = errors.New("not found")

const (
	TargetTypeSandbox     = "sandbox"
	TargetTypeTriggerRule = "trigger_rule"

	AuthTypeBearer     = "bearer"
	AuthTypeHMACSHA256 = "hmac_sha256"

	RunStatusQueued          = "queued"
	RunStatusRunning         = "running"
	RunStatusWaitingInput    = "waiting_input"
	RunStatusWaitingApproval = "waiting_approval"
	RunStatusCompleted       = "completed"
	RunStatusFailed          = "failed"
	RunStatusResolved        = "resolved"
	RunStatusCancelled       = "cancelled"

	ApprovalStatusPending   = "pending"
	ApprovalStatusApproved  = "approved"
	ApprovalStatusRejected  = "rejected"
	ApprovalStatusExpired   = "expired"
	ApprovalStatusCancelled = "cancelled"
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

// Approval represents a Mode B human-in-the-loop approval request for a Run.
type Approval struct {
	ID              string              `json:"id"`
	RunID           string              `json:"run_id"`
	Status          string              `json:"status"`
	RootCauseMD     string              `json:"root_cause_md"`
	PlanMD          string              `json:"plan_md"`
	RollbackMD      string              `json:"rollback_md"`
	RequestedGrants map[string][]string `json:"requested_grants"`
	ApprovedGrants  map[string][]string `json:"approved_grants,omitempty"`
	ApprovedBy      string              `json:"approved_by,omitempty"`
	Feedback        string              `json:"feedback,omitempty"`
	GrantExpiresAt  *time.Time          `json:"grant_expires_at,omitempty"`
	DecidedAt       *time.Time          `json:"decided_at,omitempty"`
	CreatedAt       time.Time           `json:"created_at"`
}

// Store persists dynamic hooks, runs, and approvals in SQLite.
type Store struct {
	db  *sql.DB
	q   *automationsqlc.Queries
	now func() time.Time
}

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
	if err := ensureColumn(ctx, db, "approvals", "feedback", "TEXT NOT NULL DEFAULT ''"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate approvals schema: %w", err)
	}
	return &Store{db: db, q: automationsqlc.New(db), now: time.Now}, nil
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
	var enabled int64
	if h.Enabled {
		enabled = 1
	}
	return s.q.PutHook(ctx, automationsqlc.PutHookParams{
		ID:            h.ID,
		TargetType:    h.TargetType,
		TargetName:    h.TargetName,
		SandboxUid:    h.SandboxUID,
		AllowedSource: h.AllowedSource,
		AuthType:      h.AuthType,
		Secret:        h.Secret,
		Enabled:       enabled,
		ExpiresAt:     unixPtrOrZero(h.ExpiresAt),
		CreatedAt:     now,
		UpdatedAt:     now,
	})
}

// GetHook fetches a hook by ID (regardless of enabled/expiry so callers can decide).
func (s *Store) GetHook(ctx context.Context, id string) (*Hook, error) {
	row, err := s.q.GetHook(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	h := hookFromRow(row)
	return &h, nil
}

// ListHooks returns all hooks ordered by creation time descending.
func (s *Store) ListHooks(ctx context.Context) ([]Hook, error) {
	rows, err := s.q.ListHooks(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Hook, 0, len(rows))
	for _, row := range rows {
		out = append(out, hookFromRow(row))
	}
	return out, nil
}

// DeleteHook removes a hook by ID.
func (s *Store) DeleteHook(ctx context.Context, id string) error {
	return s.q.DeleteHook(ctx, id)
}

// DeleteExpiredHooks removes hooks whose expires_at has passed.
func (s *Store) DeleteExpiredHooks(ctx context.Context) (int64, error) {
	return s.q.DeleteExpiredHooks(ctx, s.now().UTC().Unix())
}

// DeleteExpiredTerminalRuns deletes non-active runs (and cascading approvals)
// whose updated_at is older than cutoff.
func (s *Store) DeleteExpiredTerminalRuns(ctx context.Context, cutoff time.Time) (int64, error) {
	return s.q.DeleteExpiredTerminalRuns(ctx, automationsqlc.DeleteExpiredTerminalRunsParams{
		Cutoff:  cutoff.UTC().Unix(),
		Active1: RunStatusQueued,
		Active2: RunStatusRunning,
		Active3: RunStatusWaitingInput,
		Active4: RunStatusWaitingApproval,
	})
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
	return s.q.CreateRun(ctx, automationsqlc.CreateRunParams{
		ID:          r.ID,
		Source:      r.Source,
		RuleName:    r.RuleName,
		DedupeKey:   r.DedupeKey,
		Title:       r.Title,
		Severity:    r.Severity,
		ScopeJson:   string(scopeRaw),
		PayloadJson: payload,
		SandboxName: r.SandboxName,
		SandboxUid:  r.SandboxUID,
		Status:      r.Status,
		SummaryMd:   r.SummaryMD,
		CreatedAt:   r.CreatedAt.Unix(),
		UpdatedAt:   r.UpdatedAt.Unix(),
	})
}

// UpdateRun updates mutable fields of an existing Run.
func (s *Store) UpdateRun(ctx context.Context, r Run) error {
	return s.q.UpdateRun(ctx, automationsqlc.UpdateRunParams{
		SandboxName: r.SandboxName,
		SandboxUid:  r.SandboxUID,
		Status:      r.Status,
		SummaryMd:   r.SummaryMD,
		UpdatedAt:   s.now().UTC().Unix(),
		ID:          r.ID,
	})
}

// GetRun returns one Run by ID.
func (s *Store) GetRun(ctx context.Context, id string) (*Run, error) {
	row, err := s.q.GetRun(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r := runFromRow(row)
	return &r, nil
}

// ListRuns returns recent runs ordered newest first.
func (s *Store) ListRuns(ctx context.Context, limit int) ([]Run, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.q.ListRuns(ctx, int64(limit))
	if err != nil {
		return nil, err
	}
	return runsFromRows(rows), nil
}

// ListRunningRuns returns all runs currently in queued or running state.
func (s *Store) ListRunningRuns(ctx context.Context) ([]Run, error) {
	rows, err := s.q.ListRunsByTwoStatuses(ctx, automationsqlc.ListRunsByTwoStatusesParams{
		Status1: RunStatusQueued,
		Status2: RunStatusRunning,
	})
	if err != nil {
		return nil, err
	}
	return runsFromRows(rows), nil
}

// FindActiveRunByDedupeKey returns an active (queued/running/waiting_input/waiting_approval) run for dedupeKey.
func (s *Store) FindActiveRunByDedupeKey(ctx context.Context, ruleName, dedupeKey string) (*Run, error) {
	row, err := s.q.FindActiveRunByDedupeKey(ctx, automationsqlc.FindActiveRunByDedupeKeyParams{
		RuleName:  ruleName,
		DedupeKey: dedupeKey,
		Status1:   RunStatusQueued,
		Status2:   RunStatusRunning,
		Status3:   RunStatusWaitingInput,
		Status4:   RunStatusWaitingApproval,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r := runFromRow(row)
	return &r, nil
}

// LatestRunByDedupeKey returns the most recent run for ruleName and dedupeKey.
func (s *Store) LatestRunByDedupeKey(ctx context.Context, ruleName, dedupeKey string) (*Run, error) {
	row, err := s.q.LatestRunByDedupeKey(ctx, automationsqlc.LatestRunByDedupeKeyParams{
		RuleName:  ruleName,
		DedupeKey: dedupeKey,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r := runFromRow(row)
	return &r, nil
}

// CountActiveRunsByRule counts queued/running/waiting_input/waiting_approval runs for ruleName.
func (s *Store) CountActiveRunsByRule(ctx context.Context, ruleName string) (int, error) {
	n, err := s.q.CountActiveRunsByRule(ctx, automationsqlc.CountActiveRunsByRuleParams{
		RuleName: ruleName,
		Status1:  RunStatusQueued,
		Status2:  RunStatusRunning,
		Status3:  RunStatusWaitingInput,
		Status4:  RunStatusWaitingApproval,
	})
	return int(n), err
}

// ResolveRunsByDedupeKey transitions active or waiting_approval runs for dedupeKey to resolved
// and cancels any pending approvals for those runs.
func (s *Store) ResolveRunsByDedupeKey(ctx context.Context, ruleName, dedupeKey, summary string) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	qtx := s.q.WithTx(tx)
	now := s.now().UTC().Unix()
	if err := qtx.CancelPendingApprovalsForDedupeKey(ctx, automationsqlc.CancelPendingApprovalsForDedupeKeyParams{
		DecidedAt: now,
		RuleName:  ruleName,
		DedupeKey: dedupeKey,
		Status1:   RunStatusQueued,
		Status2:   RunStatusRunning,
		Status3:   RunStatusWaitingInput,
		Status4:   RunStatusWaitingApproval,
	}); err != nil {
		return 0, err
	}
	n, err := qtx.ResolveActiveRunsByDedupeKey(ctx, automationsqlc.ResolveActiveRunsByDedupeKeyParams{
		NewStatus: RunStatusResolved,
		SummaryMd: summary,
		UpdatedAt: now,
		RuleName:  ruleName,
		DedupeKey: dedupeKey,
		Status1:   RunStatusQueued,
		Status2:   RunStatusRunning,
		Status3:   RunStatusWaitingInput,
		Status4:   RunStatusWaitingApproval,
	})
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return n, nil
}

// FindLatestRunBySandbox returns the most recent Run bound to sandboxName.
func (s *Store) FindLatestRunBySandbox(ctx context.Context, sandboxName string) (*Run, error) {
	row, err := s.q.FindLatestRunBySandbox(ctx, sandboxName)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r := runFromRow(row)
	return &r, nil
}

// CreateApproval inserts a new Approval record.
func (s *Store) CreateApproval(ctx context.Context, a Approval) error {
	if a.CreatedAt.IsZero() {
		a.CreatedAt = s.now().UTC()
	}
	reqRaw, err := marshalGrantsMap(a.RequestedGrants)
	if err != nil {
		return err
	}
	appRaw, err := marshalGrantsMap(a.ApprovedGrants)
	if err != nil {
		return err
	}
	return s.q.CreateApproval(ctx, automationsqlc.CreateApprovalParams{
		ID:                  a.ID,
		RunID:               a.RunID,
		Status:              a.Status,
		RootCauseMd:         a.RootCauseMD,
		PlanMd:              a.PlanMD,
		RollbackMd:          a.RollbackMD,
		RequestedGrantsJson: reqRaw,
		ApprovedGrantsJson:  appRaw,
		ApprovedBy:          a.ApprovedBy,
		Feedback:            a.Feedback,
		GrantExpiresAt:      unixPtrOrZero(a.GrantExpiresAt),
		DecidedAt:           unixPtrOrZero(a.DecidedAt),
		CreatedAt:           a.CreatedAt.UTC().Unix(),
	})
}

// GetApproval fetches one Approval by ID.
func (s *Store) GetApproval(ctx context.Context, id string) (*Approval, error) {
	row, err := s.q.GetApproval(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	a := approvalFromRow(row)
	return &a, nil
}

// ListApprovalsByRun returns all Approvals for runID ordered newest first.
func (s *Store) ListApprovalsByRun(ctx context.Context, runID string) ([]Approval, error) {
	rows, err := s.q.ListApprovalsByRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	return approvalsFromRows(rows), nil
}

// ListPendingApprovals returns all pending approval records ordered by creation time.
func (s *Store) ListPendingApprovals(ctx context.Context) ([]Approval, error) {
	rows, err := s.q.ListApprovalsByStatus(ctx, ApprovalStatusPending)
	if err != nil {
		return nil, err
	}
	return approvalsFromRows(rows), nil
}

// ListActiveApprovedApprovals returns approved records that still hold an active escalated grant (grant_expires_at > 0).
func (s *Store) ListActiveApprovedApprovals(ctx context.Context) ([]Approval, error) {
	rows, err := s.q.ListActiveApprovedApprovals(ctx, ApprovalStatusApproved)
	if err != nil {
		return nil, err
	}
	return approvalsFromRows(rows), nil
}

// UpdateApproval updates decision fields on an Approval record.
func (s *Store) UpdateApproval(ctx context.Context, a Approval) error {
	appRaw, err := marshalGrantsMap(a.ApprovedGrants)
	if err != nil {
		return err
	}
	return s.q.UpdateApproval(ctx, automationsqlc.UpdateApprovalParams{
		Status:             a.Status,
		ApprovedGrantsJson: appRaw,
		ApprovedBy:         a.ApprovedBy,
		Feedback:           a.Feedback,
		GrantExpiresAt:     unixPtrOrZero(a.GrantExpiresAt),
		DecidedAt:          unixPtrOrZero(a.DecidedAt),
		ID:                 a.ID,
	})
}

func hookFromRow(row automationsqlc.Hook) Hook {
	h := Hook{
		ID:            row.ID,
		TargetType:    row.TargetType,
		TargetName:    row.TargetName,
		SandboxUID:    row.SandboxUid,
		AllowedSource: row.AllowedSource,
		AuthType:      row.AuthType,
		Secret:        row.Secret,
		Enabled:       row.Enabled != 0,
		CreatedAt:     time.Unix(row.CreatedAt, 0).UTC(),
		UpdatedAt:     time.Unix(row.UpdatedAt, 0).UTC(),
	}
	if row.ExpiresAt > 0 {
		t := time.Unix(row.ExpiresAt, 0).UTC()
		h.ExpiresAt = &t
	}
	return h
}

func runFromRow(row automationsqlc.Run) Run {
	r := Run{
		ID:          row.ID,
		Source:      row.Source,
		RuleName:    row.RuleName,
		DedupeKey:   row.DedupeKey,
		Title:       row.Title,
		Severity:    row.Severity,
		PayloadJSON: row.PayloadJson,
		SandboxName: row.SandboxName,
		SandboxUID:  row.SandboxUid,
		Status:      row.Status,
		SummaryMD:   row.SummaryMd,
		CreatedAt:   time.Unix(row.CreatedAt, 0).UTC(),
		UpdatedAt:   time.Unix(row.UpdatedAt, 0).UTC(),
	}
	if row.ScopeJson != "" {
		_ = json.Unmarshal([]byte(row.ScopeJson), &r.Scope)
	}
	return r
}

func runsFromRows(rows []automationsqlc.Run) []Run {
	out := make([]Run, 0, len(rows))
	for _, row := range rows {
		out = append(out, runFromRow(row))
	}
	return out
}

func approvalFromRow(row automationsqlc.Approval) Approval {
	a := Approval{
		ID:          row.ID,
		RunID:       row.RunID,
		Status:      row.Status,
		RootCauseMD: row.RootCauseMd,
		PlanMD:      row.PlanMd,
		RollbackMD:  row.RollbackMd,
		ApprovedBy:  row.ApprovedBy,
		Feedback:    row.Feedback,
		CreatedAt:   time.Unix(row.CreatedAt, 0).UTC(),
	}
	if row.RequestedGrantsJson != "" {
		_ = json.Unmarshal([]byte(row.RequestedGrantsJson), &a.RequestedGrants)
	}
	if row.ApprovedGrantsJson != "" {
		_ = json.Unmarshal([]byte(row.ApprovedGrantsJson), &a.ApprovedGrants)
	}
	if row.GrantExpiresAt > 0 {
		t := time.Unix(row.GrantExpiresAt, 0).UTC()
		a.GrantExpiresAt = &t
	}
	if row.DecidedAt > 0 {
		t := time.Unix(row.DecidedAt, 0).UTC()
		a.DecidedAt = &t
	}
	return a
}

func approvalsFromRows(rows []automationsqlc.Approval) []Approval {
	out := make([]Approval, 0, len(rows))
	for _, row := range rows {
		out = append(out, approvalFromRow(row))
	}
	return out
}

func marshalGrantsMap(m map[string][]string) (string, error) {
	if len(m) == 0 {
		return "{}", nil
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func unixPtrOrZero(t *time.Time) int64 {
	if t == nil || t.IsZero() {
		return 0
	}
	return t.UTC().Unix()
}
