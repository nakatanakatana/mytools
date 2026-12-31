import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { CLOCK_TICK_MS, initClock, nowSec } from './clock';

describe('shared clock store', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(2026, 0, 1, 0, 0, 0));
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it('advances nowSec once per second after initClock', () => {
    const stop = initClock();
    const base = nowSec();
    vi.advanceTimersByTime(CLOCK_TICK_MS * 3);
    expect(nowSec()).toBe(base + 3);
    stop();
  });

  it('stops advancing after cleanup', () => {
    const stop = initClock();
    const base = nowSec();
    stop();
    vi.advanceTimersByTime(CLOCK_TICK_MS * 5);
    expect(nowSec()).toBe(base);
  });

  it('keeps a single timer when initClock is called twice and stops only after all cleanups', () => {
    const stopFirst = initClock();
    const stopSecond = initClock();
    const base = nowSec();
    vi.advanceTimersByTime(CLOCK_TICK_MS * 2);
    expect(nowSec()).toBe(base + 2);
    expect(vi.getTimerCount()).toBe(1);

    // Calling the first cleanup (even twice) must not stop the clock while the second holder is active.
    stopFirst();
    stopFirst();
    vi.advanceTimersByTime(CLOCK_TICK_MS * 2);
    expect(nowSec()).toBe(base + 4);
    expect(vi.getTimerCount()).toBe(1);

    stopSecond();
    expect(vi.getTimerCount()).toBe(0);
    vi.advanceTimersByTime(CLOCK_TICK_MS * 3);
    expect(nowSec()).toBe(base + 4);
  });

  it('pauses while document is hidden and re-syncs immediately when visible again', () => {
    const listeners = new Set<() => void>();
    const fakeDocument = {
      hidden: false,
      addEventListener: vi.fn((event: string, listener: () => void) => {
        if (event === 'visibilitychange') listeners.add(listener);
      }),
      removeEventListener: vi.fn((event: string, listener: () => void) => {
        if (event === 'visibilitychange') listeners.delete(listener);
      }),
    };
    const emitVisibilityChange = () => {
      for (const listener of listeners) listener();
    };
    vi.stubGlobal('document', fakeDocument);

    const stop = initClock();
    const base = nowSec();
    expect(vi.getTimerCount()).toBe(1);

    // Hide document: timer stops and nowSec does not advance.
    fakeDocument.hidden = true;
    emitVisibilityChange();
    expect(vi.getTimerCount()).toBe(0);
    vi.advanceTimersByTime(CLOCK_TICK_MS * 10);
    expect(nowSec()).toBe(base);

    // Become visible again: re-syncs immediately to the elapsed wall clock and resumes ticking.
    fakeDocument.hidden = false;
    emitVisibilityChange();
    expect(nowSec()).toBe(base + 10);
    expect(vi.getTimerCount()).toBe(1);

    vi.advanceTimersByTime(CLOCK_TICK_MS * 2);
    expect(nowSec()).toBe(base + 12);

    stop();
    expect(fakeDocument.removeEventListener).toHaveBeenCalledTimes(1);
    expect(listeners.size).toBe(0);
    expect(vi.getTimerCount()).toBe(0);
  });
});
