import { describe, expect, it } from 'vitest';
import type { StoredRelayList } from '../db';
import { buildRelayListTemplate, normalizeRelayUrl, parseRelayListEvent } from './relayList';
import { buildOutboxReadPlan, buildOutboxWriteRelays } from './router';

describe('NIP-65 relayList', () => {
  it('parses read/write markers properly', () => {
    const parsed = parseRelayListEvent({
      id: '1',
      pubkey: 'pk1',
      created_at: 100,
      kind: 10002,
      sig: 'sig',
      content: '',
      tags: [
        ['r', 'wss://relay.one/'],
        ['r', 'wss://relay.read/', 'read'],
        ['r', 'wss://relay.write/', 'write'],
        ['r', 'https://invalid.example'],
      ],
    });
    expect(parsed.read).toEqual(['wss://relay.one', 'wss://relay.read']);
    expect(parsed.write).toEqual(['wss://relay.one', 'wss://relay.write']);
  });

  it('builds minimal kind:10002 tags', () => {
    const tmpl = buildRelayListTemplate([
      { url: 'wss://a.example/', read: true, write: true },
      { url: 'wss://b.example', read: true, write: false },
      { url: 'wss://c.example', read: false, write: true },
    ]);
    expect(tmpl.kind).toBe(10002);
    expect(tmpl.tags).toEqual([
      ['r', 'wss://a.example'],
      ['r', 'wss://b.example', 'read'],
      ['r', 'wss://c.example', 'write'],
    ]);
  });

  it('normalizes relay urls', () => {
    expect(normalizeRelayUrl('wss://relay.damus.io/')).toBe('wss://relay.damus.io');
    expect(normalizeRelayUrl('not-a-url')).toBeNull();
  });
});

describe('NIP-65 OutboxRouter', () => {
  it('caps relays using greedy set cover and routes fallback authors', () => {
    const relayLists = new Map<string, StoredRelayList>([
      ['a1', { pubkey: 'a1', updated_at: 1, read: [], write: ['wss://r1.io', 'wss://r2.io'] }],
      ['a2', { pubkey: 'a2', updated_at: 1, read: [], write: ['wss://r1.io', 'wss://r3.io'] }],
      ['a3', { pubkey: 'a3', updated_at: 1, read: [], write: ['wss://r4.io'] }],
    ]);

    const plan = buildOutboxReadPlan(
      ['a1', 'a2', 'a3', 'a4'],
      relayLists,
      ['wss://fb.io'],
      2,
    );

    expect(plan.relayToAuthors.get('wss://r1.io')).toEqual(['a1', 'a2']);
    expect(plan.relayToAuthors.get('wss://r4.io')).toEqual(['a3']);
    expect(plan.relayToAuthors.get('wss://fb.io')).toEqual(['a4']);
  });

  it('combines own write relays with mentioned users read relays', () => {
    const relayLists = new Map<string, StoredRelayList>([
      ['target', { pubkey: 'target', updated_at: 1, read: ['wss://target-read.io'], write: [] }],
    ]);
    const relays = buildOutboxWriteRelays(
      ['wss://my-write.io'],
      ['target'],
      relayLists,
      ['wss://fb.io'],
    );
    expect(relays).toContain('wss://my-write.io');
    expect(relays).toContain('wss://target-read.io');
  });
});
