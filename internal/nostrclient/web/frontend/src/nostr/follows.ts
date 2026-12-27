import type { Event, EventTemplate } from 'nostr-tools';

const HEX_64_RE = /^[0-9a-f]{64}$/i;

/**
 * Extracts deduplicated followed pubkeys from the latest kind:3 event of `authorPubkey`.
 */
export function extractFollowingFromContacts(events: Event[], authorPubkey: string): string[] {
  const authorLower = authorPubkey.toLowerCase();
  let latest: Event | null = null;
  for (const ev of events) {
    if (ev.kind !== 3 || ev.pubkey.toLowerCase() !== authorLower) continue;
    if (!latest || ev.created_at > latest.created_at) {
      latest = ev;
    }
  }
  if (!latest) return [];

  const result: string[] = [];
  const seen = new Set<string>();
  for (const tag of latest.tags) {
    if (tag[0] !== 'p' || !tag[1] || !HEX_64_RE.test(tag[1])) continue;
    const pk = tag[1].toLowerCase();
    if (!seen.has(pk)) {
      seen.add(pk);
      result.push(pk);
    }
  }
  return result;
}

/**
 * Extracts unique follower pubkeys who follow `targetPubkey` in their latest kind:3 event.
 */
export function extractFollowersFromContacts(events: Event[], targetPubkey: string): string[] {
  const targetLower = targetPubkey.toLowerCase();
  const latestByAuthor = new Map<string, Event>();

  for (const ev of events) {
    if (ev.kind !== 3 || !HEX_64_RE.test(ev.pubkey)) continue;
    const pk = ev.pubkey.toLowerCase();
    const prev = latestByAuthor.get(pk);
    if (!prev || ev.created_at > prev.created_at) {
      latestByAuthor.set(pk, ev);
    }
  }

  const followers: { pubkey: string; createdAt: number }[] = [];
  for (const [pk, ev] of latestByAuthor) {
    const followsTarget = ev.tags.some(
      (t) => t[0] === 'p' && Boolean(t[1]) && t[1].toLowerCase() === targetLower,
    );
    if (followsTarget) {
      followers.push({ pubkey: pk, createdAt: ev.created_at });
    }
  }

  followers.sort((a, b) => b.createdAt - a.createdAt);
  return followers.map((f) => f.pubkey);
}

/**
 * Builds an updated NIP-02 kind:3 EventTemplate while preserving existing tags
 * (relay hints, petnames, non-p tags) and content from `baseEvent`.
 */
export function buildUpdatedContactsTemplate(
  baseEvent: Event | null,
  fallbackFollowing: string[],
  targetPubkey: string,
  action: 'follow' | 'unfollow',
  relayHint?: string,
  nowSec = Math.floor(Date.now() / 1000),
): { template: EventTemplate; following: string[] } {
  const targetLower = targetPubkey.toLowerCase();
  const baseTags: string[][] = baseEvent
    ? baseEvent.tags.map((tag) => [...tag])
    : fallbackFollowing
        .filter((pk) => HEX_64_RE.test(pk))
        .map((pk) => ['p', pk.toLowerCase()]);

  let nextTags: string[][];
  if (action === 'follow') {
    const alreadyFollowing = baseTags.some(
      (tag) => tag[0] === 'p' && Boolean(tag[1]) && tag[1].toLowerCase() === targetLower,
    );
    if (alreadyFollowing) {
      nextTags = baseTags;
    } else {
      const newTag = relayHint ? ['p', targetLower, relayHint] : ['p', targetLower];
      nextTags = [...baseTags, newTag];
    }
  } else {
    nextTags = baseTags.filter(
      (tag) => !(tag[0] === 'p' && Boolean(tag[1]) && tag[1].toLowerCase() === targetLower),
    );
  }

  const nextFollowing: string[] = [];
  const seen = new Set<string>();
  for (const tag of nextTags) {
    if (tag[0] !== 'p' || !tag[1] || !HEX_64_RE.test(tag[1])) continue;
    const pk = tag[1].toLowerCase();
    if (!seen.has(pk)) {
      seen.add(pk);
      nextFollowing.push(pk);
    }
  }

  const created_at = Math.max(nowSec, (baseEvent?.created_at ?? 0) + 1);
  return {
    template: {
      kind: 3,
      created_at,
      tags: nextTags,
      content: baseEvent?.content ?? '',
    },
    following: nextFollowing,
  };
}
