import type { Event } from 'nostr-tools';
import { createStore } from 'solid-js';
import { db, type ProfileMetadata } from '../nostr/db';
import { relayPool } from '../nostr/pool';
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

const profileQueue = new Set<string>();
let profileTimer: ReturnType<typeof setTimeout> | null = null;

const eventQueue = new Set<string>();
const eventRelayHints = new Set<string>();
let eventTimer: ReturnType<typeof setTimeout> | null = null;

export function ingestProfileEvent(ev: Event): void {
  try {
    const parsed = JSON.parse(ev.content) as ProfileMetadata;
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
    { kinds: [1, 6, 16], authors: [pubkey], limit: 50 },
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
  if (fetched.length > 0) {
    void db.events.bulkPut(fetched);
  }
  return Array.from(dedup.values()).sort((a, b) => b.created_at - a.created_at);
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
  if (fetched.length > 0) {
    void db.events.bulkPut(fetched);
  }
  return Array.from(dedup.values()).sort((a, b) => a.created_at - b.created_at);
}

export {
  events,
  missingEvents,
  profiles,
  reactions,
  setEvents,
  setMissingEvents,
  setProfiles,
  setReactions,
};
