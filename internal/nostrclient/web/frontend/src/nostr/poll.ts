import type { Event, EventTemplate } from 'nostr-tools';
import { normalizeRelayUrl } from './outbox/relayList';

export const POLL_EVENT_KIND = 1068;
export const POLL_RESPONSE_KIND = 1018;

export type PollType = 'singlechoice' | 'multiplechoice';

export interface PollOption {
  id: string;
  label: string;
}

export interface ParsedPoll {
  id: string;
  pubkey: string;
  createdAt: number;
  options: PollOption[];
  pollType: PollType;
  endsAt?: number;
  relays: string[];
}

export interface PollTally {
  counts: Record<string, number>;
  totalVoters: number;
  myVotes: string[];
  ended: boolean;
}

export function isPollEvent(ev: Event): boolean {
  return ev.kind === POLL_EVENT_KIND;
}

/**
 * Parses a NIP-88 kind:1068 poll event. Returns null if not a poll or no valid options exist.
 */
export function parsePollEvent(ev: Event): ParsedPoll | null {
  if (!isPollEvent(ev)) return null;

  const options: PollOption[] = [];
  const seenOptionIds = new Set<string>();
  const relaysSet = new Set<string>();
  let pollType: PollType = 'singlechoice';
  let endsAt: number | undefined;

  for (const tag of ev.tags) {
    if (tag[0] === 'option' && tag[1] && tag[2] !== undefined) {
      const id = tag[1].trim();
      const label = tag[2].trim();
      if (id && label && !seenOptionIds.has(id)) {
        seenOptionIds.add(id);
        options.push({ id, label });
      }
    } else if (tag[0] === 'relay' && tag[1]) {
      const normalized = normalizeRelayUrl(tag[1]);
      if (normalized) relaysSet.add(normalized);
    } else if (tag[0] === 'polltype' && tag[1]) {
      if (tag[1] === 'multiplechoice' || tag[1] === 'singlechoice') {
        pollType = tag[1];
      }
    } else if (tag[0] === 'endsAt' && tag[1]) {
      const parsed = Number(tag[1]);
      if (Number.isFinite(parsed) && parsed > 0) {
        endsAt = Math.floor(parsed);
      }
    }
  }

  if (options.length === 0) return null;

  return {
    id: ev.id,
    pubkey: ev.pubkey,
    createdAt: ev.created_at,
    options,
    pollType,
    endsAt,
    relays: Array.from(relaysSet),
  };
}

/**
 * Tallies NIP-88 kind:1018 poll responses:
 * - Only responses referencing `poll.id` and created at or before `poll.endsAt` (if set) count.
 * - Each pubkey gets at most one counted response: their latest valid kind:1018 event.
 * - For `singlechoice`, only the first valid option in that event counts.
 * - For `multiplechoice`, all unique valid options in that event count.
 */
export function tallyPollResponses(
  poll: ParsedPoll,
  responses: Event[],
  myPubkey?: string | null,
  nowSec = Math.floor(Date.now() / 1000),
): PollTally {
  const validOptionIds = new Set(poll.options.map((o) => o.id));
  const latestByVoter = new Map<string, Event>();

  for (const ev of responses) {
    if (ev.kind !== POLL_RESPONSE_KIND) continue;
    const targetsPoll = ev.tags.some((t) => t[0] === 'e' && t[1] === poll.id);
    if (!targetsPoll) continue;
    if (poll.endsAt !== undefined && ev.created_at > poll.endsAt) continue;

    const voter = ev.pubkey.toLowerCase();
    const prev = latestByVoter.get(voter);
    if (!prev || ev.created_at > prev.created_at) {
      latestByVoter.set(voter, ev);
    }
  }

  const counts: Record<string, number> = {};
  for (const opt of poll.options) {
    counts[opt.id] = 0;
  }

  let totalVoters = 0;
  let myVotes: string[] = [];
  const myLower = myPubkey?.toLowerCase();

  for (const [voter, ev] of latestByVoter) {
    const selected: string[] = [];
    const seen = new Set<string>();
    for (const tag of ev.tags) {
      if (tag[0] !== 'response' || !tag[1]) continue;
      const optId = tag[1];
      if (!validOptionIds.has(optId) || seen.has(optId)) continue;
      seen.add(optId);
      selected.push(optId);
      if (poll.pollType === 'singlechoice') break;
    }

    if (selected.length === 0) continue;
    totalVoters++;
    for (const optId of selected) {
      counts[optId] = (counts[optId] ?? 0) + 1;
    }
    if (myLower && voter === myLower) {
      myVotes = selected;
    }
  }

  return {
    counts,
    totalVoters,
    myVotes,
    ended: poll.endsAt !== undefined && nowSec >= poll.endsAt,
  };
}

/**
 * Builds a NIP-88 kind:1018 poll response EventTemplate.
 */
export function buildPollResponseTemplate(
  pollId: string,
  optionIds: string[],
  nowSec = Math.floor(Date.now() / 1000),
): EventTemplate {
  const uniqueOptions = Array.from(new Set(optionIds.filter(Boolean)));
  return {
    kind: POLL_RESPONSE_KIND,
    created_at: nowSec,
    tags: [['e', pollId], ...uniqueOptions.map((id) => ['response', id])],
    content: '',
  };
}
