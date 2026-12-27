import type { Event } from 'nostr-tools';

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
