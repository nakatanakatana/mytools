import type { StoredRelayList } from '../db';
import { normalizeRelayUrl } from './relayList';

export interface OutboxPlan {
  /** Map from relay URL to the list of author pubkeys to query on that relay. */
  relayToAuthors: Map<string, string[]>;
}

/**
 * Computes a mobile-friendly NIP-65 Outbox read plan using greedy set cover.
 * Caps the number of relays to `maxRelays` while maximizing author coverage,
 * and falls back to `fallbackRelays` for authors with no known write relays.
 */
export function buildOutboxReadPlan(
  authors: string[],
  relayLists: Map<string, StoredRelayList>,
  fallbackRelays: string[],
  maxRelays = 12,
  unhealthyRelays: Set<string> = new Set(),
): OutboxPlan {
  const uniqueAuthors = Array.from(new Set(authors));
  const normalizedFallback = fallbackRelays
    .map(normalizeRelayUrl)
    .filter((u): u is string => u !== null && !unhealthyRelays.has(u));

  // Map each relay -> set of authors who write to it
  const relayCandidates = new Map<string, Set<string>>();
  const authorsWithoutRelays: string[] = [];

  for (const author of uniqueAuthors) {
    const list = relayLists.get(author);
    const writes = (list?.write ?? [])
      .map(normalizeRelayUrl)
      .filter((u): u is string => u !== null && !unhealthyRelays.has(u));

    if (writes.length === 0) {
      authorsWithoutRelays.push(author);
      continue;
    }

    for (const r of writes) {
      let set = relayCandidates.get(r);
      if (!set) {
        set = new Set();
        relayCandidates.set(r, set);
      }
      set.add(author);
    }
  }

  // Greedy set cover: pick relays covering the most uncovered authors (aim for up to 2 relays per author when budget permits)
  const coverageCount = new Map<string, number>();
  const relayToAuthors = new Map<string, string[]>();
  const chosenRelays = new Set<string>();

  const targetCoverage = 2;
  const budget = Math.max(1, maxRelays);

  while (chosenRelays.size < budget && relayCandidates.size > 0) {
    let bestRelay: string | null = null;
    let bestScore = 0;

    for (const [relay, authorSet] of relayCandidates) {
      if (chosenRelays.has(relay)) continue;
      let score = 0;
      for (const a of authorSet) {
        const c = coverageCount.get(a) ?? 0;
        if (c === 0) score += 3;
        else if (c < targetCoverage) score += 1;
      }
      if (score > bestScore) {
        bestScore = score;
        bestRelay = relay;
      }
    }

    if (!bestRelay || bestScore === 0) break;

    chosenRelays.add(bestRelay);
    const covered = Array.from(relayCandidates.get(bestRelay) ?? []);
    relayToAuthors.set(bestRelay, covered);
    for (const a of covered) {
      coverageCount.set(a, (coverageCount.get(a) ?? 0) + 1);
    }
  }

  // Any remaining uncovered authors or authors without kind:10002 use fallback relays
  const uncovered = [
    ...authorsWithoutRelays,
    ...uniqueAuthors.filter((a) => !authorsWithoutRelays.includes(a) && (coverageCount.get(a) ?? 0) === 0),
  ];

  if (uncovered.length > 0 && normalizedFallback.length > 0) {
    for (const fb of normalizedFallback.slice(0, 3)) {
      const existing = new Set(relayToAuthors.get(fb) ?? []);
      for (const a of uncovered) existing.add(a);
      relayToAuthors.set(fb, Array.from(existing));
    }
  }

  return { relayToAuthors };
}

/**
 * Computes target write relays for publishing an event:
 * own Write relays + mentioned pubkeys' Read relays (NIP-65).
 */
export function buildOutboxWriteRelays(
  ownWriteRelays: string[],
  mentionedPubkeys: string[],
  relayLists: Map<string, StoredRelayList>,
  fallbackRelays: string[],
  maxExtraPerMention = 2,
): string[] {
  const targets = new Set<string>();
  const own = ownWriteRelays.map(normalizeRelayUrl).filter((u): u is string => u !== null);
  for (const r of own) targets.add(r);

  if (targets.size === 0) {
    for (const fb of fallbackRelays) {
      const u = normalizeRelayUrl(fb);
      if (u) targets.add(u);
    }
  }

  for (const pk of mentionedPubkeys) {
    const list = relayLists.get(pk);
    if (!list) continue;
    let added = 0;
    for (const r of list.read) {
      const u = normalizeRelayUrl(r);
      if (u) {
        targets.add(u);
        added++;
        if (added >= maxExtraPerMention) break;
      }
    }
  }

  return Array.from(targets);
}
