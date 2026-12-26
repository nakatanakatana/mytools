import type { VirtualItem } from '@tanstack/virtual-core';

export interface SavedScrollState {
  scrollY: number;
  measurements?: VirtualItem<string>[];
  focusedIndex?: number;
}

const MAX_SCROLL_ENTRIES = 50;
const scrollStates = new Map<string, SavedScrollState>();

export function saveScrollState(key: string, state: SavedScrollState): void {
  if (!key) return;
  const normalized: SavedScrollState = {
    scrollY: Math.max(0, state.scrollY),
    measurements: state.measurements,
    focusedIndex: state.focusedIndex,
  };
  // Refresh insertion order for LRU eviction.
  scrollStates.delete(key);
  scrollStates.set(key, normalized);
  while (scrollStates.size > MAX_SCROLL_ENTRIES) {
    const oldestKey = scrollStates.keys().next().value;
    if (oldestKey === undefined) break;
    scrollStates.delete(oldestKey);
  }
}

export function getScrollState(key: string): SavedScrollState | undefined {
  return scrollStates.get(key);
}

export function clearScrollState(key: string): void {
  scrollStates.delete(key);
}

export function clearAllScrollStates(): void {
  scrollStates.clear();
}

/**
 * Schedules a window scroll restoration after the next paint frame.
 * Returns a cleanup function that cancels the pending restoration.
 */
export function scheduleScrollRestore(scrollY: number): () => void {
  if (typeof window === 'undefined') return () => {};
  const targetY = Math.max(0, scrollY);
  let rafId = requestAnimationFrame(() => {
    rafId = 0;
    window.scrollTo(0, targetY);
  });
  return () => {
    if (rafId) {
      cancelAnimationFrame(rafId);
      rafId = 0;
    }
  };
}
