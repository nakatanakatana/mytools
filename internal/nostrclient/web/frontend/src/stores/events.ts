import type { Event } from 'nostr-tools';
import { createStore } from 'solid-js';
import { extractProxyInfo } from '../nostr/content';
import { db, type ProfileMetadata } from '../nostr/db';
import { extractFollowersFromContacts, extractFollowingFromContacts } from '../nostr/follows';
import { parsePollEvent, POLL_RESPONSE_KIND } from '../nostr/poll';
import { relayPool } from '../nostr/pool';
import {
  buildReplyBatchPlan,
  getReplyTargetEventId,
  type ReplyFetchTarget,
} from '../nostr/reply';
import {
  activeOutboxRelays,
  getOwnReadRelays,
  ingestRelayListEvent,
  relayListMap,
  runtimeConfig,
} from './session';

export interface ReactionSummary {
  likes: number;
  likedByMe: boolean;
  myLikeEventId?: string;
  reposts: number;
  repostedByMe: boolean;
  myRepostEventId?: string;
}

const [events, setEvents] = createStore<Record<string, Event>>({});
const [missingEvents, setMissingEvents] = createStore<Record<string, boolean>>({});
const [profiles, setProfiles] = createStore<Record<string, ProfileMetadata>>({});
const [reactions, setReactions] = createStore<Record<string, ReactionSummary>>({});
const [replyIds, setReplyIds] = createStore<Record<string, string[]>>({});
const [userFollowing, setUserFollowing] = createStore<Record<string, string[]>>({});
const [userFollowers, setUserFollowers] = createStore<Record<string, string[]>>({});
const [pollResponses, setPollResponses] = createStore<Record<string, Event[]>>({});

const followingFetchedAt = new Map<string, number>();
const followersFetchedAt = new Map<string, number>();
const pollResponsesFetchedAt = new Map<string, number>();
const pollResponsesInflight = new Map<string, Promise<Event[]>>();
const FOLLOW_LIST_TTL_MS = 120_000;
const POLL_RESPONSES_TTL_MS = 30_000;

const replyIdSets = new Map<string, Set<string>>();
const replyQueue = new Map<string, string | undefined>();
const replyInflight = new Set<string>();
const replyFetchedAt = new Map<string, number>();
let replyTimer: ReturnType<typeof setTimeout> | null = null;

const REPLY_BATCH_DEBOUNCE_MS = 200;
const REPLY_BATCH_SIZE = 20;
const REPLY_FETCH_TTL_MS = 60_000;

const profileQueue = new Set<string>();
let profileTimer: ReturnType<typeof setTimeout> | null = null;

const eventQueue = new Set<string>();
const eventRelayHints = new Set<string>();
let eventTimer: ReturnType<typeof setTimeout> | null = null;

export function ingestProfileEvent(ev: Event): void {
  try {
    const parsed = JSON.parse(ev.content) as ProfileMetadata;
    const proxy = extractProxyInfo(ev);
    if (proxy) {
      const website = parsed.website?.trim();
      const hasHttpWebsite = Boolean(website && (website.startsWith('https://') || website.startsWith('http://')));
      parsed.proxy = {
        ...proxy,
        url: hasHttpWebsite && (proxy.protocol === 'atproto' || !proxy.url) ? website : proxy.url,
      };
    }
    setProfiles((draft) => {
      draft[ev.pubkey] = parsed;
    });
    void db.profiles.put({
      pubkey: ev.pubkey,
      updated_at: ev.created_at,
      metadata: parsed,
    });
  } catch {
    // ignore malformed kind:0 JSON
  }
}

export function requestProfile(pubkey: string): void {
  if (!pubkey || profiles[pubkey]) return;
  profileQueue.add(pubkey);
  if (profileTimer) return;
  profileTimer = setTimeout(() => {
    profileTimer = null;
    const batchKeys = Array.from(profileQueue);
    profileQueue.clear();
    if (batchKeys.length === 0) return;
    const cfg = runtimeConfig();
    const relays = Array.from(new Set([...cfg.bootstrapRelays, ...getOwnReadRelays()]));
    void relayPool.query(relays, { kinds: [0], authors: batchKeys }, 3500).then((evs) => {
      const latest = new Map<string, Event>();
      for (const ev of evs) {
        const prev = latest.get(ev.pubkey);
        if (!prev || ev.created_at > prev.created_at) latest.set(ev.pubkey, ev);
      }
      for (const ev of latest.values()) ingestProfileEvent(ev);
    });
  }, 200);
}

export function requestEvent(
  eventId: string,
  relayHints?: string | string[],
  forceRetry = false,
): void {
  if (!eventId || events[eventId]) return;
  if (forceRetry && missingEvents[eventId]) {
    setMissingEvents((draft) => {
      draft[eventId] = false;
    });
  }
  eventQueue.add(eventId);
  const hintsList = Array.isArray(relayHints) ? relayHints : relayHints ? [relayHints] : [];
  for (const h of hintsList) {
    if (h && (h.startsWith('wss://') || h.startsWith('ws://'))) {
      eventRelayHints.add(h);
    }
  }
  if (eventTimer) return;
  eventTimer = setTimeout(() => {
    eventTimer = null;
    const batchIds = Array.from(eventQueue);
    const hints = Array.from(eventRelayHints);
    eventQueue.clear();
    eventRelayHints.clear();
    if (batchIds.length === 0) return;

    const cfg = runtimeConfig();
    const relays = Array.from(
      new Set([...hints, ...getOwnReadRelays(), ...activeOutboxRelays(), ...cfg.defaultRelays]),
    );
    void relayPool.query(relays, { ids: batchIds }, 5000).then((evs) => {
      const foundIds = new Set<string>();
      setEvents((draft) => {
        for (const ev of evs) {
          foundIds.add(ev.id);
          if (!draft[ev.id]) {
            draft[ev.id] = ev;
          }
        }
      });
      setMissingEvents((draft) => {
        for (const ev of evs) {
          draft[ev.id] = false;
        }
        for (const id of batchIds) {
          if (!foundIds.has(id) && !events[id]) {
            draft[id] = true;
          }
        }
      });
      for (const ev of evs) {
        requestProfile(ev.pubkey);
      }
      indexReplyEvents(evs);
      if (evs.length > 0) {
        void db.events.bulkPut(evs);
      }
    });
  }, 150);
}

export function updateReactionCount(
  targetId: string,
  kind: 6 | 7,
  isMine: boolean,
  eventId?: string,
): void {
  setReactions((draft) => {
    const prev = draft[targetId] ?? {
      likes: 0,
      likedByMe: false,
      reposts: 0,
      repostedByMe: false,
    };
    if (kind === 7) {
      draft[targetId] = {
        ...prev,
        likes: prev.likes + 1,
        likedByMe: prev.likedByMe || isMine,
        myLikeEventId: isMine && eventId ? eventId : prev.myLikeEventId,
      };
    } else {
      draft[targetId] = {
        ...prev,
        reposts: prev.reposts + 1,
        repostedByMe: prev.repostedByMe || isMine,
        myRepostEventId: isMine && eventId ? eventId : prev.myRepostEventId,
      };
    }
  });
}

export async function fetchHashtagNotes(rawTag: string): Promise<Event[]> {
  const tag = rawTag.trim().replace(/^#/, '').toLowerCase();
  if (!tag) return [];

  const cfg = runtimeConfig();
  const relays = Array.from(
    new Set([...getOwnReadRelays(), ...activeOutboxRelays(), ...cfg.defaultRelays]),
  ).slice(0, cfg.maxOutboxRelays);

  const fetched = await relayPool.query(
    relays,
    { kinds: [1, 1068], '#t': [tag], limit: 60 },
    4500,
  );

  const dedup = new Map<string, Event>();
  setEvents((draft) => {
    for (const ev of fetched) {
      dedup.set(ev.id, ev);
      if (!draft[ev.id]) draft[ev.id] = ev;
    }
  });
  for (const ev of dedup.values()) {
    requestProfile(ev.pubkey);
  }
  indexReplyEvents(dedup.values());
  if (fetched.length > 0) {
    void db.events.bulkPut(fetched);
  }
  return Array.from(dedup.values()).sort((a, b) => b.created_at - a.created_at);
}

export async function fetchUserNotes(pubkey: string): Promise<Event[]> {
  requestProfile(pubkey);
  const cfg = runtimeConfig();

  if (!relayListMap.has(pubkey)) {
    const relayEvs = await relayPool.query(
      cfg.bootstrapRelays,
      { kinds: [10002], authors: [pubkey], limit: 2 },
      3000,
    );
    for (const ev of relayEvs) {
      await ingestRelayListEvent(ev);
    }
  }

  const userWrites = relayListMap.get(pubkey)?.write ?? [];
  const relays = Array.from(
    new Set([...userWrites, ...getOwnReadRelays(), ...cfg.defaultRelays]),
  ).slice(0, cfg.maxOutboxRelays);

  const fetched = await relayPool.query(
    relays,
    { kinds: [1, 6, 16, 1068], authors: [pubkey], limit: 50 },
    4500,
  );

  const dedup = new Map<string, Event>();
  setEvents((draft) => {
    for (const ev of fetched) {
      dedup.set(ev.id, ev);
      if (!draft[ev.id]) draft[ev.id] = ev;
    }
  });
  for (const ev of dedup.values()) {
    requestProfile(ev.pubkey);
  }
  indexReplyEvents(dedup.values());
  if (fetched.length > 0) {
    void db.events.bulkPut(fetched);
  }
  return Array.from(dedup.values()).sort((a, b) => b.created_at - a.created_at);
}

export function indexReplyEvents(evs: Iterable<Event>): void {
  const addedByParent = new Map<string, string[]>();
  for (const ev of evs) {
    const parentId = getReplyTargetEventId(ev);
    if (!parentId) continue;
    let set = replyIdSets.get(parentId);
    if (!set) {
      set = new Set<string>();
      replyIdSets.set(parentId, set);
    }
    if (set.has(ev.id)) continue;
    set.add(ev.id);
    let added = addedByParent.get(parentId);
    if (!added) {
      added = [];
      addedByParent.set(parentId, added);
    }
    added.push(ev.id);
  }

  if (addedByParent.size === 0) return;

  setReplyIds((draft) => {
    for (const [parentId, added] of addedByParent) {
      const prev = draft[parentId];
      if (!prev) {
        draft[parentId] = added;
      } else {
        draft[parentId] = [...prev, ...added];
      }
    }
  });
}

async function flushReplyBatch(targets: ReplyFetchTarget[]): Promise<void> {
  if (targets.length === 0) return;
  const cfg = runtimeConfig();
  const fallbackRelays = Array.from(
    new Set([...getOwnReadRelays(), ...cfg.defaultRelays]),
  );

  for (let i = 0; i < targets.length; i += REPLY_BATCH_SIZE) {
    const chunk = targets.slice(i, i + REPLY_BATCH_SIZE);
    const plan = buildReplyBatchPlan(
      chunk,
      relayListMap,
      fallbackRelays,
      cfg.maxOutboxRelays,
      relayPool.getUnhealthyRelays(),
    );

    try {
      const batches = await Promise.all(
        Array.from(plan.entries()).map(([relayUrl, ids]) =>
          relayPool.query(
            [relayUrl],
            { kinds: [1], '#e': ids, limit: Math.min(200, ids.length * 10) },
            4500,
          ),
        ),
      );

      const dedup = new Map<string, Event>();
      const toPersist: Event[] = [];
      for (const ev of batches.flat()) {
        if (ev.kind !== 1) continue;
        if (!dedup.has(ev.id)) {
          dedup.set(ev.id, ev);
          if (!events[ev.id]) {
            toPersist.push(ev);
          }
        }
      }

      if (toPersist.length > 0) {
        setEvents((draft) => {
          for (const ev of toPersist) {
            if (!draft[ev.id]) draft[ev.id] = ev;
          }
        });
      }

      if (dedup.size > 0) {
        indexReplyEvents(dedup.values());
      }

      if (toPersist.length > 0) {
        void db.events.bulkPut(toPersist);
      }
    } finally {
      const now = Date.now();
      for (const t of chunk) {
        replyInflight.delete(t.eventId);
        replyFetchedAt.set(t.eventId, now);
      }
    }
  }
}

export function requestEventReplies(eventId: string, authorPubkey?: string): void {
  if (!eventId) return;
  if (replyInflight.has(eventId)) return;
  const lastFetched = replyFetchedAt.get(eventId);
  if (lastFetched !== undefined && Date.now() - lastFetched < REPLY_FETCH_TTL_MS) {
    return;
  }

  const prevAuthor = replyQueue.get(eventId);
  if (!replyQueue.has(eventId) || (!prevAuthor && authorPubkey)) {
    replyQueue.set(eventId, authorPubkey);
  }
  if (replyTimer) return;

  replyTimer = setTimeout(() => {
    replyTimer = null;
    const targets: ReplyFetchTarget[] = [];
    for (const [id, pk] of replyQueue) {
      replyInflight.add(id);
      targets.push({ eventId: id, authorPubkey: pk });
    }
    replyQueue.clear();
    void flushReplyBatch(targets);
  }, REPLY_BATCH_DEBOUNCE_MS);
}

export async function fetchUserFollowing(pubkey: string, force = false): Promise<string[]> {
  if (!pubkey) return [];
  const lastFetched = followingFetchedAt.get(pubkey);
  if (!force && lastFetched !== undefined && Date.now() - lastFetched < FOLLOW_LIST_TTL_MS) {
    return userFollowing[pubkey] ?? [];
  }

  const cfg = runtimeConfig();
  const userWrites = relayListMap.get(pubkey)?.write ?? [];
  const relays = Array.from(
    new Set([...userWrites, ...cfg.bootstrapRelays, ...getOwnReadRelays(), ...cfg.defaultRelays]),
  ).slice(0, cfg.maxOutboxRelays);

  const fetched = await relayPool.query(
    relays,
    { kinds: [3], authors: [pubkey], limit: 3 },
    4500,
  );
  const list = extractFollowingFromContacts(fetched, pubkey);
  setUserFollowing((draft) => {
    draft[pubkey] = list;
  });
  followingFetchedAt.set(pubkey, Date.now());
  return list;
}

export async function fetchUserFollowers(pubkey: string, force = false): Promise<string[]> {
  if (!pubkey) return [];
  const lastFetched = followersFetchedAt.get(pubkey);
  if (!force && lastFetched !== undefined && Date.now() - lastFetched < FOLLOW_LIST_TTL_MS) {
    return userFollowers[pubkey] ?? [];
  }

  const cfg = runtimeConfig();
  const userReads = relayListMap.get(pubkey)?.read ?? [];
  const relays = Array.from(
    new Set([...userReads, ...cfg.bootstrapRelays, ...getOwnReadRelays(), ...cfg.defaultRelays]),
  ).slice(0, cfg.maxOutboxRelays);

  const fetched = await relayPool.query(
    relays,
    { kinds: [3], '#p': [pubkey], limit: 500 },
    5000,
  );
  const list = extractFollowersFromContacts(fetched, pubkey);
  setUserFollowers((draft) => {
    draft[pubkey] = list;
  });
  followersFetchedAt.set(pubkey, Date.now());
  return list;
}

export function recordPollResponse(pollId: string, ev: Event): void {
  setPollResponses((draft) => {
    const prev = draft[pollId] ?? [];
    if (prev.some((existing) => existing.id === ev.id)) return;
    draft[pollId] = [...prev, ev];
  });
}

export async function fetchPollResponses(pollEvent: Event, force = false): Promise<Event[]> {
  const poll = parsePollEvent(pollEvent);
  if (!poll) return [];

  const lastFetched = pollResponsesFetchedAt.get(poll.id);
  if (!force && lastFetched !== undefined && Date.now() - lastFetched < POLL_RESPONSES_TTL_MS) {
    return pollResponses[poll.id] ?? [];
  }

  const inflight = pollResponsesInflight.get(poll.id);
  if (inflight) return inflight;

  const promise = (async () => {
    const cfg = runtimeConfig();
    const relays = Array.from(
      new Set([...poll.relays, ...getOwnReadRelays(), ...cfg.defaultRelays]),
    ).slice(0, cfg.maxOutboxRelays);

    const filter: { kinds: number[]; '#e': string[]; limit: number; until?: number } = {
      kinds: [POLL_RESPONSE_KIND],
      '#e': [poll.id],
      limit: 500,
    };
    if (poll.endsAt !== undefined) {
      filter.until = poll.endsAt;
    }

    const fetched = await relayPool.query(relays, filter, 4500);
    const byId = new Map<string, Event>();
    for (const prev of pollResponses[poll.id] ?? []) {
      byId.set(prev.id, prev);
    }
    for (const ev of fetched) {
      if (ev.kind === POLL_RESPONSE_KIND) {
        byId.set(ev.id, ev);
      }
    }
    const merged = Array.from(byId.values());
    setPollResponses((draft) => {
      draft[poll.id] = merged;
    });
    pollResponsesFetchedAt.set(poll.id, Date.now());
    return merged;
  })().finally(() => {
    pollResponsesInflight.delete(poll.id);
  });

  pollResponsesInflight.set(poll.id, promise);
  return promise;
}

export async function fetchEventReplies(
  eventId: string,
  authorPubkey?: string,
  extraRelays: string[] = [],
): Promise<Event[]> {
  const cfg = runtimeConfig();
  const authorReads = authorPubkey ? (relayListMap.get(authorPubkey)?.read ?? []) : [];
  const relays = Array.from(
    new Set([...extraRelays, ...authorReads, ...getOwnReadRelays(), ...cfg.defaultRelays]),
  ).slice(0, cfg.maxOutboxRelays);

  const fetched = await relayPool.query(
    relays,
    { kinds: [1], '#e': [eventId], limit: 80 },
    4500,
  );

  const dedup = new Map<string, Event>();
  setEvents((draft) => {
    for (const ev of fetched) {
      if (ev.id === eventId) continue;
      dedup.set(ev.id, ev);
      if (!draft[ev.id]) draft[ev.id] = ev;
    }
  });
  for (const ev of dedup.values()) {
    requestProfile(ev.pubkey);
  }
  indexReplyEvents(dedup.values());
  replyFetchedAt.set(eventId, Date.now());
  if (fetched.length > 0) {
    void db.events.bulkPut(fetched);
  }
  return Array.from(dedup.values()).sort((a, b) => a.created_at - b.created_at);
}

export {
  events,
  missingEvents,
  pollResponses,
  profiles,
  reactions,
  replyIds,
  setEvents,
  setMissingEvents,
  setPollResponses,
  setProfiles,
  setReactions,
  setUserFollowers,
  setUserFollowing,
  userFollowers,
  userFollowing,
};
