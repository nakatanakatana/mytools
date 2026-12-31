-- name: PutHook :exec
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
	updated_at=excluded.updated_at;

-- name: GetHook :one
SELECT id, target_type, target_name, sandbox_uid, allowed_source, auth_type, secret, enabled, expires_at, created_at, updated_at
FROM hooks
WHERE id = ?;

-- name: ListHooks :many
SELECT id, target_type, target_name, sandbox_uid, allowed_source, auth_type, secret, enabled, expires_at, created_at, updated_at
FROM hooks
ORDER BY created_at DESC, id ASC;

-- name: DeleteHook :exec
DELETE FROM hooks WHERE id = ?;

-- name: DeleteExpiredHooks :execrows
DELETE FROM hooks WHERE expires_at > 0 AND expires_at <= ?;

-- name: CreateRun :exec
INSERT INTO runs (id, source, rule_name, dedupe_key, title, severity, scope_json, payload_json, sandbox_name, sandbox_uid, status, summary_md, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: UpdateRun :exec
UPDATE runs
SET sandbox_name = ?, sandbox_uid = ?, status = ?, summary_md = ?, updated_at = ?
WHERE id = ?;

-- name: DeleteExpiredTerminalRuns :execrows
DELETE FROM runs
WHERE updated_at < sqlc.arg(cutoff)
  AND status NOT IN (sqlc.arg(active1), sqlc.arg(active2), sqlc.arg(active3), sqlc.arg(active4));

-- name: GetRun :one
SELECT id, source, rule_name, dedupe_key, title, severity, scope_json, payload_json, sandbox_name, sandbox_uid, status, summary_md, created_at, updated_at
FROM runs
WHERE id = ?;

-- name: ListRuns :many
SELECT id, source, rule_name, dedupe_key, title, severity, scope_json, payload_json, sandbox_name, sandbox_uid, status, summary_md, created_at, updated_at
FROM runs
ORDER BY created_at DESC, id DESC
LIMIT ?;

-- name: ListRunsByTwoStatuses :many
SELECT id, source, rule_name, dedupe_key, title, severity, scope_json, payload_json, sandbox_name, sandbox_uid, status, summary_md, created_at, updated_at
FROM runs
WHERE status IN (sqlc.arg(status1), sqlc.arg(status2))
ORDER BY created_at ASC;

-- name: FindActiveRunByDedupeKey :one
SELECT id, source, rule_name, dedupe_key, title, severity, scope_json, payload_json, sandbox_name, sandbox_uid, status, summary_md, created_at, updated_at
FROM runs
WHERE rule_name = sqlc.arg(rule_name)
  AND dedupe_key = sqlc.arg(dedupe_key)
  AND status IN (sqlc.arg(status1), sqlc.arg(status2), sqlc.arg(status3), sqlc.arg(status4))
ORDER BY created_at DESC
LIMIT 1;

-- name: LatestRunByDedupeKey :one
SELECT id, source, rule_name, dedupe_key, title, severity, scope_json, payload_json, sandbox_name, sandbox_uid, status, summary_md, created_at, updated_at
FROM runs
WHERE rule_name = ? AND dedupe_key = ?
ORDER BY created_at DESC
LIMIT 1;

-- name: CountActiveRunsByRule :one
SELECT COUNT(*)
FROM runs
WHERE rule_name = sqlc.arg(rule_name)
  AND status IN (sqlc.arg(status1), sqlc.arg(status2), sqlc.arg(status3), sqlc.arg(status4));

-- name: CancelPendingApprovalsForDedupeKey :exec
UPDATE approvals
SET status = 'cancelled', decided_at = sqlc.arg(decided_at)
WHERE approvals.status = 'pending'
  AND approvals.run_id IN (
    SELECT runs.id FROM runs
    WHERE runs.rule_name = sqlc.arg(rule_name)
      AND runs.dedupe_key = sqlc.arg(dedupe_key)
      AND runs.status IN (sqlc.arg(status1), sqlc.arg(status2), sqlc.arg(status3), sqlc.arg(status4))
  );

-- name: ResolveActiveRunsByDedupeKey :execrows
UPDATE runs
SET status = sqlc.arg(new_status),
    summary_md = CASE WHEN summary_md = '' THEN sqlc.arg(summary_md) ELSE summary_md END,
    updated_at = sqlc.arg(updated_at)
WHERE rule_name = sqlc.arg(rule_name)
  AND dedupe_key = sqlc.arg(dedupe_key)
  AND status IN (sqlc.arg(status1), sqlc.arg(status2), sqlc.arg(status3), sqlc.arg(status4));

-- name: FindLatestRunBySandbox :one
SELECT id, source, rule_name, dedupe_key, title, severity, scope_json, payload_json, sandbox_name, sandbox_uid, status, summary_md, created_at, updated_at
FROM runs
WHERE sandbox_name = ?
ORDER BY created_at DESC, id DESC
LIMIT 1;

-- name: CreateApproval :exec
INSERT INTO approvals (id, run_id, status, root_cause_md, plan_md, rollback_md, requested_grants_json, approved_grants_json, approved_by, feedback, grant_expires_at, decided_at, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetApproval :one
SELECT id, run_id, status, root_cause_md, plan_md, rollback_md, requested_grants_json, approved_grants_json, approved_by, feedback, grant_expires_at, decided_at, created_at
FROM approvals
WHERE id = ?;

-- name: ListApprovalsByRun :many
SELECT id, run_id, status, root_cause_md, plan_md, rollback_md, requested_grants_json, approved_grants_json, approved_by, feedback, grant_expires_at, decided_at, created_at
FROM approvals
WHERE run_id = ?
ORDER BY created_at DESC, id DESC;

-- name: ListApprovalsByStatus :many
SELECT id, run_id, status, root_cause_md, plan_md, rollback_md, requested_grants_json, approved_grants_json, approved_by, feedback, grant_expires_at, decided_at, created_at
FROM approvals
WHERE status = ?
ORDER BY created_at ASC;

-- name: ListActiveApprovedApprovals :many
SELECT id, run_id, status, root_cause_md, plan_md, rollback_md, requested_grants_json, approved_grants_json, approved_by, feedback, grant_expires_at, decided_at, created_at
FROM approvals
WHERE status = ? AND grant_expires_at > 0
ORDER BY grant_expires_at ASC;

-- name: UpdateApproval :exec
UPDATE approvals
SET status = ?, approved_grants_json = ?, approved_by = ?, feedback = ?, grant_expires_at = ?, decided_at = ?
WHERE id = ?;
