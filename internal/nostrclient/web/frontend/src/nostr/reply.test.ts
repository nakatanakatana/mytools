import type { Event } from 'nostr-tools';
import { describe, expect, it } from 'vitest';
import type { StoredRelayList } from './db';
import { buildReplyBatchPlan, getReplyTargetEventId, getReplyTargetInfo } from './reply';

function makeEvent(overrides: Partial<Event>): Event {
  return {
    id: 'ev-self',
    pubkey: 'pk1',
    created_at: 1000,
    kind: 1,
    tags: [],
    content: 'hello',
    sig: 'sig',
    ...overrides,
  };
}

describe('getReplyTargetEventId', () => {
  it('returns undefined for non-kind:1 events', () => {
    const repost = makeEvent({ kind: 6, tags: [['e', 'target-1']] });
    expect(getReplyTargetEventId(repost)).toBeUndefined();
  });

  it('prefers explicit reply marker over root and mention markers', () => {
    const ev = makeEvent({
      tags: [
        ['e', 'root-id', '', 'root'],
        ['e', 'reply-id', '', 'reply'],
        ['e', 'mention-id', '', 'mention'],
      ],
    });
    expect(getReplyTargetEventId(ev)).toBe('reply-id');
  });

  it('returns root marker when there is no reply marker (direct reply to root)', () => {
    const ev = makeEvent({
      tags: [
        ['e', 'root-id', '', 'root'],
        ['e', 'mention-id', '', 'mention'],
      ],
    });
    expect(getReplyTargetEventId(ev)).toBe('root-id');
  });

  it('ignores mention-only e-tags (quotes/mentions are not replies)', () => {
    const ev = makeEvent({
      tags: [['e', 'quoted-id', '', 'mention']],
    });
    expect(getReplyTargetEventId(ev)).toBeUndefined();
  });

  it('supports deprecated positional e-tags without markers', () => {
    const single = makeEvent({
      tags: [['e', 'parent-id']],
    });
    expect(getReplyTargetEventId(single)).toBe('parent-id');

    const thread = makeEvent({
      tags: [
        ['e', 'root-id'],
        ['e', 'parent-id'],
      ],
    });
    expect(getReplyTargetEventId(thread)).toBe('parent-id');
  });

  it('ignores self-referencing e-tags', () => {
    const ev = makeEvent({
      id: 'same-id',
      tags: [['e', 'same-id', '', 'reply']],
    });
    expect(getReplyTargetEventId(ev)).toBeUndefined();
  });
});

describe('getReplyTargetInfo', () => {
  const pkA = 'a'.repeat(64);
  const pkB = 'b'.repeat(64);

  it('extracts relay hint and author pubkey from the reply e-tag', () => {
    const ev = makeEvent({
      pubkey: pkA,
      tags: [
        ['e', 'reply-id', 'wss://relay.example.com', 'reply', pkB],
        ['p', pkA],
      ],
    });
    expect(getReplyTargetInfo(ev)).toEqual({
      eventId: 'reply-id',
      relayHint: 'wss://relay.example.com',
      authorPubkey: pkB,
    });
  });

  it('falls back to non-self p-tag when e-tag has no author field', () => {
    const ev = makeEvent({
      pubkey: pkA,
      tags: [
        ['e', 'reply-id', '', 'reply'],
        ['p', pkA],
        ['p', pkB],
      ],
    });
    expect(getReplyTargetInfo(ev)).toEqual({
      eventId: 'reply-id',
      relayHint: undefined,
      authorPubkey: pkB,
    });
  });

  it('returns undefined for non-reply notes', () => {
    const ev = makeEvent({
      tags: [['e', 'quoted-id', '', 'mention']],
    });
    expect(getReplyTargetInfo(ev)).toBeUndefined();
  });
});

describe('buildReplyBatchPlan', () => {
  it('groups event IDs onto fallback relays and top author read relays within budget', () => {
    const relayLists = new Map<string, StoredRelayList>([
      ['a1', { pubkey: 'a1', updated_at: 1, read: ['wss://r1.io/', 'wss://r2.io'], write: [] }],
      ['a2', { pubkey: 'a2', updated_at: 1, read: ['wss://r1.io'], write: [] }],
      ['a3', { pubkey: 'a3', updated_at: 1, read: ['wss://r3.io'], write: [] }],
    ]);

    const plan = buildReplyBatchPlan(
      [
        { eventId: 'e1', authorPubkey: 'a1' },
        { eventId: 'e2', authorPubkey: 'a2' },
        { eventId: 'e3', authorPubkey: 'a3' },
      ],
      relayLists,
      ['wss://own.io/'],
      2,
    );

    expect(plan.size).toBe(2);
    expect(plan.get('wss://own.io')).toEqual(['e1', 'e2', 'e3']);
    // wss://r1.io covers 2 events (e1, e2) vs r2.io/r3.io covering 1 each
    expect(plan.get('wss://r1.io')).toEqual(['e1', 'e2']);
  });

  it('skips unhealthy relays and deduplicates targets', () => {
    const relayLists = new Map<string, StoredRelayList>([
      ['a1', { pubkey: 'a1', updated_at: 1, read: ['wss://bad.io', 'wss://good.io'], write: [] }],
    ]);

    const plan = buildReplyBatchPlan(
      [
        { eventId: 'e1' },
        { eventId: 'e1', authorPubkey: 'a1' },
      ],
      relayLists,
      ['wss://bad.io', 'wss://own.io'],
      4,
      new Set(['wss://bad.io']),
    );

    expect(plan.has('wss://bad.io')).toBe(false);
    expect(plan.get('wss://own.io')).toEqual(['e1']);
    expect(plan.get('wss://good.io')).toEqual(['e1']);
  });
});
