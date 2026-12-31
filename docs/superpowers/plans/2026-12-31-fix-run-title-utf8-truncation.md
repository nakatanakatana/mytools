# Fix: auto-generated run titles cut mid-multibyte character

- Date: 2026-12-31
- Repo: `nakatanakatana/mytools`
- Scope: `internal/sandboxcontrol/automation`
- Related run: `run-20261231-104051-2ea5a7fb`

## Root cause

`StartManualDurableRun` in `internal/sandboxcontrol/automation/runner.go` derives the run
title from the first line of the prompt when no explicit title is supplied:

```go
if len(title) > 72 {
	title = title[:72] + "..."
}
```

`len()` counts bytes and `title[:72]` slices bytes, so truncating a multibyte first line
(for example Japanese text) splits a rune in the middle. The resulting string is not valid
UTF-8, and `Store.CreateRun` persists `Run.Title` verbatim, so the mojibake is stored and
later rendered in the UI and in Web Push titles.

## Approach (approved: option A)

Reuse the existing rune-safe helper `truncateSummary` (already used by `RequestApproval`
push notifications in `internal/sandboxcontrol/automation/approval.go`) as the single
truncation helper, instead of introducing a second helper.

## Changes

1. `internal/sandboxcontrol/automation/approval.go`
   - Add a `maxLen <= 0` guard to `truncateSummary`.
   - Replace the inline 200-rune truncation in `SubmitReport` with `truncateSummary(summary, 200)`.
2. `internal/sandboxcontrol/automation/runner.go`
   - Replace `len(title) > 72 { title = title[:72] + "..." }` with
     `title = truncateSummary(title, 72)` (only when the derived title is non-empty;
     the `"Durable Chat"` fallback is unchanged).
3. `internal/sandboxcontrol/automation/run_title_truncation_test.go` (new)
   - `TestStartManualDurableRunAutoTitleTruncatesAtRuneBoundary`
   - `TestStartManualDurableRunAutoTitleKeepsShortMultibytePrompt`
   - `TestTruncateSummaryStaysOnRuneBoundaries`
   - `TestSubmitReportPushBodyTruncatesAtRuneBoundary`

## Behaviour changes

- Truncation limit is now 72 **runes** (characters) instead of 72 bytes.
- Ellipsis is unified to `…` (existing `truncateSummary` style), so truncated titles are
  71 runes + `…` = 72 runes total.
- `SubmitReport` push body becomes 199 runes + `…` (was 200 runes + `...`).

## Verification

```sh
go test ./...
go vet ./...
cd cmd/pi-durable-runner && npm run build && npm test
```

> Note: in the session that produced this change the execution sandbox was unavailable
> (`sandbox delegation HTTP 403`), so the test suite could not be executed there. The
> change was verified statically against the source and must be confirmed by CI.

## Out of scope

- `sbName[:48]` in `executeRun` / `EnsureRunSandbox` has the same byte-slice shape, but
  the input is an ASCII run id, so it cannot split a rune (and K8s names must stay ASCII).
- Existing rows already persisted with invalid UTF-8 titles are not migrated.
