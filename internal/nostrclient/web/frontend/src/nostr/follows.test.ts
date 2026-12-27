import type { Event } from 'nostr-tools';
import { describe, expect, it } from 'vitest';
import {
  buildUpdatedContactsTemplate,
  extractFollowersFromContacts,
  extractFollowingFromContacts,
} from './follows';

const pkA = 'a'.repeat(64);
const pkB = 'b'.repeat(64);
const pkC = 'c'.repeat(64);

function makeContacts(pubkey: string, created_at: number, followed: string[]): Event {
  return {
    id: `${pubkey.slice(0, 8)}-${created_at}`,
    pubkey,
    created_at,
    kind: 3,
    tags: followed.map((p) => ['p', p]),
    content: '',
    sig: '0'.repeat(128),
  };
}

describe('extractFollowingFromContacts', () => {
  it('uses the latest kind:3 event and deduplicates valid pubkeys', () => {
    const older = makeContacts(pkA, 100, [pkB]);
    const newer = makeContacts(pkA, 200, [pkC, pkB, pkC, 'invalid-pk']);
    const otherAuthor = makeContacts(pkB, 300, [pkA]);

    expect(extractFollowingFromContacts([older, newer, otherAuthor], pkA)).toEqual([pkC, pkB]);
  });
});

describe('extractFollowersFromContacts', () => {
  it('keeps only authors whose latest kind:3 still follows the target', () => {
    const bFollowsA = makeContacts(pkB, 100, [pkA]);
    const bUnfollowsA = makeContacts(pkB, 200, [pkC]);
    const cFollowsA = makeContacts(pkC, 150, [pkA]);

    expect(extractFollowersFromContacts([bFollowsA, bUnfollowsA, cFollowsA], pkA)).toEqual([pkC]);
  });

  it('sorts followers by latest kind:3 timestamp descending', () => {
    const bFollowsA = makeContacts(pkB, 100, [pkA]);
    const cFollowsA = makeContacts(pkC, 250, [pkA]);

    expect(extractFollowersFromContacts([bFollowsA, cFollowsA], pkA)).toEqual([pkC, pkB]);
  });
});

describe('buildUpdatedContactsTemplate', () => {
  it('preserves existing tags, relay hints, petnames, and content when following', () => {
    const base: Event = {
      id: 'base-id',
      pubkey: pkA,
      created_at: 500,
      kind: 3,
      tags: [
        ['p', pkB, 'wss://relay.example.com', 'bob'],
        ['t', 'nostr'],
      ],
      content: '{"wss://relay.example.com":{"read":true,"write":true}}',
      sig: '0'.repeat(128),
    };

    const { template, following } = buildUpdatedContactsTemplate(
      base,
      [],
      pkC,
      'follow',
      'wss://c.example.com',
      500,
    );

    expect(template.kind).toBe(3);
    expect(template.created_at).toBe(501);
    expect(template.content).toBe(base.content);
    expect(template.tags).toEqual([
      ['p', pkB, 'wss://relay.example.com', 'bob'],
      ['t', 'nostr'],
      ['p', pkC, 'wss://c.example.com'],
    ]);
    expect(following).toEqual([pkB, pkC]);
  });

  it('removes only the target pubkey when unfollowing', () => {
    const base = makeContacts(pkA, 300, [pkB, pkC]);
    const { template, following } = buildUpdatedContactsTemplate(base, [], pkB, 'unfollow', undefined, 400);

    expect(template.created_at).toBe(400);
    expect(template.tags).toEqual([['p', pkC]]);
    expect(following).toEqual([pkC]);
  });

  it('falls back to cached following list when no base event is available', () => {
    const { template, following } = buildUpdatedContactsTemplate(null, [pkB], pkC, 'follow', undefined, 400);

    expect(template.tags).toEqual([
      ['p', pkB],
      ['p', pkC],
    ]);
    expect(following).toEqual([pkB, pkC]);
  });
});
