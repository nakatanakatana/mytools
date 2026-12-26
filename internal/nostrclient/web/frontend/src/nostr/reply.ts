import type { Event } from 'nostr-tools';
import type { StoredRelayList } from './db';
import { normalizeRelayUrl } from './outbox/relayList';

export interface ReplyFetchTarget {
  eventId: string;
  authorPubkey?: string;
}

export interface ReplyTargetInfo {
  eventId: string;
  relayHint?: string;
  authorPubkey?: string;
}

const HEX_64_RE = /^[0-9a-f]{64}$/i;

function pickReplyETag(ev: Event): string[] | undefined {
  if (ev.kind !== 1) return undefined;

  const eTags = ev.tags.filter((t) => t[0] === 'e' && Boolean(t[1]) && t[1] !== ev.id);
  if (eTags.length === 0) return undefined;

  const replyTag = eTags.find((t) => t[3] === 'reply');
  if (replyTag) return replyTag;

  const rootTag = eTags.find((t) => t[3] === 'root');
  if (rootTag) return rootTag;

  const nonMentionTags = eTags.filter((t) => t[3] !== 'mention');
  if (nonMentionTags.length === 0) return undefined;

  return nonMentionTags[nonMentionTags.length - 1];
}

/**
 * Extracts the direct reply target event ID from a kind:1 event according to NIP-10.
 *
 * - Ignores non-kind:1 events and self-references.
 * - Prefers explicit "reply" marker, then "root" marker (direct reply to root).
 * - Ignores "mention" markers so quoted/mentioned notes are not counted as replies.
 * - Falls back to positional e-tags (deprecated NIP-10) when no markers are present.
 */
export function getReplyTargetEventId(ev: Event): string | undefined {
  return pickReplyETag(ev)?.[1];
}

/**
 * Extracts the direct reply target event ID along with optional relay hint and target author pubkey.
 */
export function getReplyTargetInfo(ev: Event): ReplyTargetInfo | undefined {
  const tag = pickReplyETag(ev);
  if (!tag) return undefined;

  const rawHint = tag[2];
  const relayHint =
    rawHint && (rawHint.startsWith('wss://') || rawHint.startsWith('ws://'))
      ? rawHint
      : undefined;

  let authorPubkey: string | undefined;
  if (tag[4] && HEX_64_RE.test(tag[4])) {
    authorPubkey = tag[4].toLowerCase();
  } else {
    const pTags = ev.tags
      .filter((t) => t[0] === 'p' && Boolean(t[1]) && HEX_64_RE.test(t[1]))
      .map((t) => t[1].toLowerCase());
    if (pTags.length > 0) {
      authorPubkey = pTags.find((pk) => pk !== ev.pubkey.toLowerCase()) ?? pTags[0];
    }
  }

  return {
    eventId: tag[1],
    relayHint,
    authorPubkey,
  };
}

/**
 * Groups target event IDs by relay URL for batched `#e` reply queries.
 *
 * Always includes healthy fallback relays (such as own read relays) for all targets,
 * and adds authors' NIP-65 read relays ranked by how many targets they cover up to `maxRelays`.
 */
export function buildReplyBatchPlan(
  targets: ReplyFetchTarget[],
  relayLists: Map<string, StoredRelayList>,
  fallbackRelays: string[],
  maxRelays = 12,
  unhealthyRelays: Set<string> = new Set(),
): Map<string, string[]> {
  const uniqueTargets = new Map<string, ReplyFetchTarget>();
  for (const t of targets) {
    if (!t.eventId) continue;
    const prev = uniqueTargets.get(t.eventId);
    if (!prev || (!prev.authorPubkey && t.authorPubkey)) {
      uniqueTargets.set(t.eventId, t);
    }
  }
  if (uniqueTargets.size === 0) return new Map();

  const budget = Math.max(1, maxRelays);
  const relayToEventIds = new Map<string, Set<string>>();

  const normalizedFallback = Array.from(
    new Set(
      fallbackRelays
        .map(normalizeRelayUrl)
        .filter((u): u is string => u !== null && !unhealthyRelays.has(u)),
    ),
  ).slice(0, budget);

  for (const fb of normalizedFallback) {
    relayToEventIds.set(fb, new Set(uniqueTargets.keys()));
  }

  // Collect author NIP-65 read relays (replies are typically sent to the author's read relays).
  const candidateRelays = new Map<string, Set<string>>();
  for (const { eventId, authorPubkey } of uniqueTargets.values()) {
    if (!authorPubkey) continue;
    const reads = (relayLists.get(authorPubkey)?.read ?? [])
      .map(normalizeRelayUrl)
      .filter((u): u is string => u !== null && !unhealthyRelays.has(u))
      .slice(0, 2);

    for (const r of reads) {
      if (relayToEventIds.has(r)) {
        relayToEventIds.get(r)!.add(eventId);
        continue;
      }
      let set = candidateRelays.get(r);
      if (!set) {
        set = new Set();
        candidateRelays.set(r, set);
      }
      set.add(eventId);
    }
  }

  const remainingBudget = budget - relayToEventIds.size;
  if (remainingBudget > 0 && candidateRelays.size > 0) {
    const ranked = Array.from(candidateRelays.entries())
      .sort((a, b) => b[1].size - a[1].size)
      .slice(0, remainingBudget);
    for (const [relay, ids] of ranked) {
      relayToEventIds.set(relay, ids);
    }
  }

  const result = new Map<string, string[]>();
  for (const [relay, ids] of relayToEventIds) {
    if (ids.size > 0) {
      result.set(relay, Array.from(ids));
    }
  }
  return result;
}
