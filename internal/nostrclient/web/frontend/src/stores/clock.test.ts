import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { CLOCK_TICK_MS, initClock, nowSec } from './clock';

describe('shared clock store', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date(2026, 0, 1, 0, 0, 0));
  });

  afterEach(() => {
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

  it('keeps a single timer when initClock is called twice', () => {
    const stopFirst = initClock();
    const stopSecond = initClock();
    const base = nowSec();
    vi.advanceTimersByTime(CLOCK_TICK_MS * 2);
    expect(nowSec()).toBe(base + 2);
    expect(vi.getTimerCount()).toBe(1);
    stopSecond();
    stopFirst();
  });
});
