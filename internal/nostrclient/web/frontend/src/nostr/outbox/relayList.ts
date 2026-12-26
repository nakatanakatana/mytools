import type { Event, EventTemplate } from 'nostr-tools';

export interface RelayEntry {
  url: string;
  read: boolean;
  write: boolean;
}

export interface ParsedRelayList {
  pubkey: string;
  updated_at: number;
  read: string[];
  write: string[];
}

export function normalizeRelayUrl(raw: string): string | null {
  try {
    const trimmed = raw.trim();
    if (!trimmed) return null;
    const u = new URL(trimmed);
    if (u.protocol !== 'wss:' && u.protocol !== 'ws:') return null;
    u.hash = '';
    let normalized = u.toString();
    if (normalized.endsWith('/') && u.pathname === '/') {
      normalized = normalized.slice(0, -1);
    }
    return normalized;
  } catch {
    return null;
  }
}

export function parseRelayListEvent(event: Event): ParsedRelayList {
  const readSet = new Set<string>();
  const writeSet = new Set<string>();

  for (const tag of event.tags) {
    if (tag[0] !== 'r' || !tag[1]) continue;
    const url = normalizeRelayUrl(tag[1]);
    if (!url) continue;
    const marker = tag[2]?.toLowerCase();
    if (!marker) {
      readSet.add(url);
      writeSet.add(url);
    } else if (marker === 'read') {
      readSet.add(url);
    } else if (marker === 'write') {
      writeSet.add(url);
    }
  }

  return {
    pubkey: event.pubkey,
    updated_at: event.created_at,
    read: Array.from(readSet),
    write: Array.from(writeSet),
  };
}

export function buildRelayListTemplate(entries: RelayEntry[]): EventTemplate {
  const tags: string[][] = [];
  const seen = new Set<string>();

  for (const entry of entries) {
    const url = normalizeRelayUrl(entry.url);
    if (!url || seen.has(url)) continue;
    if (!entry.read && !entry.write) continue;
    seen.add(url);
    if (entry.read && entry.write) {
      tags.push(['r', url]);
    } else if (entry.read) {
      tags.push(['r', url, 'read']);
    } else {
      tags.push(['r', url, 'write']);
    }
  }

  return {
    kind: 10002,
    created_at: Math.floor(Date.now() / 1000),
    tags,
    content: '',
  };
}

export function toRelayEntries(list: { read: string[]; write: string[] }): RelayEntry[] {
  const map = new Map<string, RelayEntry>();
  for (const r of list.read) {
    const url = normalizeRelayUrl(r);
    if (!url) continue;
    map.set(url, { url, read: true, write: false });
  }
  for (const w of list.write) {
    const url = normalizeRelayUrl(w);
    if (!url) continue;
    const existing = map.get(url);
    if (existing) {
      existing.write = true;
    } else {
      map.set(url, { url, read: false, write: true });
    }
  }
  return Array.from(map.values());
}
