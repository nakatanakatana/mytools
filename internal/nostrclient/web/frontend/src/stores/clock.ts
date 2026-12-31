import { createSignal } from 'solid-js';

/** Interval between shared clock ticks in milliseconds. */
export const CLOCK_TICK_MS = 1000;

function currentUnixSec(): number {
  return Math.floor(Date.now() / 1000);
}

const [nowSec, setNowSec] = createSignal(currentUnixSec());

let timer: ReturnType<typeof setInterval> | null = null;
let visibilityHandler: (() => void) | null = null;
let refCount = 0;

function sync(): void {
  setNowSec(currentUnixSec());
}

function startTimer(): void {
  if (timer !== null) return;
  sync();
  timer = setInterval(sync, CLOCK_TICK_MS);
}

function stopTimer(): void {
  if (timer === null) return;
  clearInterval(timer);
  timer = null;
}

/**
 * Starts the single shared clock used by relative timestamps and poll deadlines.
 * Reference-counted: repeated calls share the single running timer until every
 * caller runs its returned cleanup function. While the document is hidden the
 * timer is paused, and it re-syncs immediately when the document becomes visible
 * again.
 */
export function initClock(): () => void {
  const isFirst = refCount === 0;
  refCount += 1;

  if (isFirst) {
    let hidden = false;
    if (typeof document !== 'undefined') {
      hidden = document.hidden === true;
      const onVisibilityChange = () => {
        if (document.hidden) {
          stopTimer();
        } else {
          startTimer();
        }
      };
      visibilityHandler = onVisibilityChange;
      document.addEventListener('visibilitychange', onVisibilityChange);
    }

    if (!hidden) {
      startTimer();
    }
  }

  let cleanedUp = false;
  return () => {
    if (cleanedUp) return;
    cleanedUp = true;
    refCount = Math.max(0, refCount - 1);
    if (refCount > 0) return;

    stopTimer();
    if (visibilityHandler && typeof document !== 'undefined') {
      document.removeEventListener('visibilitychange', visibilityHandler);
    }
    visibilityHandler = null;
  };
}

export { nowSec };
