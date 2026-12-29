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
	feedback TEXT NOT NULL DEFAULT '',
	grant_expires_at INTEGER NOT NULL DEFAULT 0,
	decided_at INTEGER NOT NULL DEFAULT 0,
	created_at INTEGER NOT NULL,
	FOREIGN KEY (run_id) REFERENCES runs(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS approvals_run_idx ON approvals(run_id);
