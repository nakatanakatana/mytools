import { describe, expect, it } from 'vitest';
import { formatLocalTime, isRunActive, isRunCompleted } from './time';

describe('time helpers', () => {
  it('formats valid ISO timestamps and handles empty or invalid values', () => {
    expect(formatLocalTime(undefined)).toBe('-');
    expect(formatLocalTime('')).toBe('-');
    expect(formatLocalTime('not-a-date')).toBe('not-a-date');
    const formatted = formatLocalTime('2026-12-30T01:02:03Z', 'full');
    expect(formatted).not.toBe('-');
    expect(formatted).not.toBe('2026-12-30T01:02:03Z');
  });

  it('classifies active and completed run statuses', () => {
    expect(isRunActive('queued')).toBe(true);
    expect(isRunActive('running')).toBe(true);
    expect(isRunActive('waiting_input')).toBe(true);
    expect(isRunActive('waiting_approval')).toBe(true);
    expect(isRunActive('completed')).toBe(false);
    expect(isRunActive('failed')).toBe(false);

    expect(isRunCompleted('completed')).toBe(true);
    expect(isRunCompleted('resolved')).toBe(true);
    expect(isRunCompleted('cancelled')).toBe(true);
    expect(isRunCompleted('failed')).toBe(false);
    expect(isRunCompleted('running')).toBe(false);
  });
});
