# Live relative timestamps and poll deadlines — implementation plan

**Goal:** Relative timestamps (`42秒`, `5分`, ...) and NIP-88 poll deadline state must follow the
current time automatically instead of only updating on reload.

**Root cause:** `formatRelativeTime()` reads `Date.now()` itself, and `PollCard`'s tally memo omits
`tallyPollResponses`'s `nowSec` argument. Solid only re-runs a memo when one of its signals changes,
so both freeze at first evaluation.

**Approach:** one shared 1-second reactive clock (`stores/clock.ts`), injected as an argument at the
call sites that need to observe time.

## Tech stack

Solid.js + TypeScript + Vite, vitest (`environment: 'node'`), Tailwind.

## Tasks

### Task 1 — shared clock store

- Files: `src/stores/clock.ts` (new), `src/stores/clock.test.ts` (new)
- `nowSec()` accessor backed by a `createSignal`; `initClock()` owns the single `setInterval`.
- Pauses while `document.hidden`, re-syncs on `visibilitychange`, idempotent, returns cleanup.
- Verify: `npm test -- src/stores/clock.test.ts` (fake timers: +3s, cleanup stops ticking, single timer).

### Task 2 — injectable `nowSec` for relative time

- Files: `src/nostr/content.ts`, `src/nostr/content.test.ts`
- `formatRelativeTime(unixSec, nowSec = Math.floor(Date.now() / 1000))`; thresholds and output unchanged.
- Tests cover seconds/minutes/hours/days, future clamping, the `M/D` fallback, and the omitted argument.
- Verify: `npm test -- src/nostr/content.test.ts`.

### Task 3 — wire call sites to the clock

- `src/features/timeline/NoteCard.tsx`, `src/features/timeline/QuotedEventCard.tsx`,
  `src/features/notifications/NotificationsView.tsx`: pass `nowSec()` to `formatRelativeTime`.
- `src/features/timeline/PollCard.tsx`: pass `nowSec()` to `tallyPollResponses` so `ended`, the
  「終了済み」 label and vote eligibility flip at the deadline.
- `src/App.tsx`: `onSettled` returns `initClock()` so the clock stops on unmount.

### Task 4 — verification

- `cd internal/nostrclient/web/frontend`
- `npm run typecheck`
- `npm test`
- `npm run build`

## Constraints

- No new dependencies, no i18n key changes, `environment: 'node'` unchanged.
- Absolute time display (`formatFullDateTime`) is out of scope: it does not change over time.
