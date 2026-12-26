import { beforeEach, describe, expect, it } from 'vitest';
import {
  clearAllScrollStates,
  clearScrollState,
  getScrollState,
  saveScrollState,
} from './scroll';

describe('scroll state store', () => {
  beforeEach(() => {
    clearAllScrollStates();
  });

  it('saves, retrieves, and clears scroll state by key', () => {
    saveScrollState('timeline:following', { scrollY: 420, focusedIndex: 5 });
    expect(getScrollState('timeline:following')).toEqual({
      scrollY: 420,
      measurements: undefined,
      focusedIndex: 5,
    });

    clearScrollState('timeline:following');
    expect(getScrollState('timeline:following')).toBeUndefined();
  });

  it('clamps negative scrollY to 0', () => {
    saveScrollState('notifications', { scrollY: -20 });
    expect(getScrollState('notifications')?.scrollY).toBe(0);
  });

  it('evicts oldest entries beyond the cap', () => {
    for (let i = 0; i < 55; i++) {
      saveScrollState(`profile:${i}`, { scrollY: i * 10 });
    }
    expect(getScrollState('profile:0')).toBeUndefined();
    expect(getScrollState('profile:4')).toBeUndefined();
    expect(getScrollState('profile:5')?.scrollY).toBe(50);
    expect(getScrollState('profile:54')?.scrollY).toBe(540);
  });
});
