import { generateSecretKey, getPublicKey, type Event } from 'nostr-tools/pure';
import * as nip04 from 'nostr-tools/nip04';
import * as nip44 from 'nostr-tools/nip44';
import { describe, expect, it } from 'vitest';
import {
  buildEncryptedMuteListTemplate,
  decryptMuteListEvent,
  EMPTY_MUTE_LIST,
  getMuteTagVisibility,
  isEventMuted,
  withAddedMuteTag,
  withAddedPrivateMuteTag,
  withRemovedMuteTag,
} from './mute';
import type { NostrSigner } from './signer/types';

const PK1 = 'a'.repeat(64);
const PK2 = 'b'.repeat(64);
const EV1 = 'c'.repeat(64);
const EV2 = 'd'.repeat(64);

function makeEvent(partial: Partial<Event>): Event {
  return {
    id: EV2,
    pubkey: PK2,
    created_at: 100,
    kind: 1,
    sig: '0'.repeat(128),
    tags: [],
    content: 'hello world',
    ...partial,
  };
}

function makeTestSigner(sk: Uint8Array): NostrSigner {
  const pk = getPublicKey(sk);
  return {
    method: 'nip46',
    getPublicKey: async () => pk,
    signEvent: async () => {
      throw new Error('unused');
    },
    nip44: {
      encrypt: async (to, pt) => nip44.v2.encrypt(pt, nip44.v2.utils.getConversationKey(sk, to)),
      decrypt: async (from, ct) => nip44.v2.decrypt(ct, nip44.v2.utils.getConversationKey(sk, from)),
    },
    nip04: {
      encrypt: async (to, pt) => nip04.encrypt(sk, to, pt),
      decrypt: async (from, ct) => nip04.decrypt(sk, from, ct),
    },
  };
}

describe('NIP-51 public & private mute list', () => {
  it('decrypts NIP-44 private mute tags (Nostter format) and round-trips safely', async () => {
    const sk = generateSecretKey();
    const pk = getPublicKey(sk);
    const signer = makeTestSigner(sk);

    const privateTags = [
      ['p', PK1],
      ['word', 'SecretNG'],
    ];
    const encrypted = await signer.nip44!.encrypt(pk, JSON.stringify(privateTags));
    const ev = makeEvent({
      kind: 10000,
      pubkey: pk,
      tags: [['t', '#PublicTag']],
      content: encrypted,
    });

    const parsed = await decryptMuteListEvent(ev, pk, signer);
    expect(parsed.pubkeys).toEqual([PK1]);
    expect(parsed.words).toEqual(['secretng']);
    expect(parsed.hashtags).toEqual(['publictag']);
    expect(parsed.legacyNip04).toBe(false);

    const added = withAddedPrivateMuteTag(parsed, 'word', 'AnotherNG');
    expect(added.words).toContain('anotherng');
    expect(getMuteTagVisibility(added, 'word', 'anotherng')).toBe('private');
    const addedPublic = withAddedMuteTag(added, 'word', 'PublicNG', 'public');
    expect(getMuteTagVisibility(addedPublic, 'word', 'publicng')).toBe('public');
    const removed = withRemovedMuteTag(addedPublic, 'p', PK1);
    expect(removed.pubkeys).toEqual([]);

    const tmpl = await buildEncryptedMuteListTemplate(removed, pk, signer);
    expect(tmpl.kind).toBe(10000);
    expect(tmpl.tags).toEqual([
      ['t', '#PublicTag'],
      ['word', 'publicng'],
    ]);
    expect(tmpl.content.length).toBeGreaterThan(20);
  });

  it('decrypts legacy NIP-04 private mute tags', async () => {
    const sk = generateSecretKey();
    const pk = getPublicKey(sk);
    const signer = makeTestSigner(sk);

    const encrypted = await signer.nip04!.encrypt(pk, JSON.stringify([['p', PK1]]));
    const ev = makeEvent({
      kind: 10000,
      pubkey: pk,
      tags: [],
      content: encrypted,
    });

    const parsed = await decryptMuteListEvent(ev, pk, signer);
    expect(parsed.pubkeys).toEqual([PK1]);
    expect(parsed.legacyNip04).toBe(true);
  });

  it('matches muted pubkey, event, hashtag, and word', () => {
    const mute = {
      ...EMPTY_MUTE_LIST,
      pubkeys: [PK1],
      events: [EV1],
      hashtags: ['spoiler'],
      words: ['badword'],
      updated_at: 100,
    };

    expect(isEventMuted(makeEvent({ pubkey: PK1 }), mute)).toBe(true);
    expect(isEventMuted(makeEvent({ tags: [['e', EV1]] }), mute)).toBe(true);
    expect(isEventMuted(makeEvent({ tags: [['t', 'Spoiler']] }), mute)).toBe(true);
    expect(isEventMuted(makeEvent({ content: 'This contains BadWord!' }), mute)).toBe(true);
    expect(isEventMuted(makeEvent({ content: 'Normal post' }), mute)).toBe(false);
  });
});
