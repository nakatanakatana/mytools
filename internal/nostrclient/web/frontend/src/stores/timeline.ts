import type { Event, EventTemplate } from 'nostr-tools';
import type { SubCloser } from 'nostr-tools/pool';
import { createSignal } from 'solid-js';
import { db, setAppState } from '../nostr/db';
import { extractHashtags } from '../nostr/content';
import { buildImetaTag, type ProcessedImage } from '../nostr/media/processor';
import { uploadImage } from '../nostr/media/uploader';
import { isEventMuted } from '../nostr/mute';
import {
  buildRelayListTemplate,
  normalizeRelayUrl,
  type RelayEntry,
} from '../nostr/outbox/relayList';
import { buildOutboxReadPlan, buildOutboxWriteRelays } from '../nostr/outbox/router';
import { buildPollResponseTemplate, isPollEvent, parsePollEvent } from '../nostr/poll';
import { relayPool } from '../nostr/pool';
import {
  extractEmbeddedRepost,
  getTargetEventId,
  getTargetRelayHint,
  isRepostEvent,
} from '../nostr/repost';
import {
  events,
  indexReplyEvents,
  reactions,
  recordPollResponse,
  requestEvent,
  requestProfile,
  setEvents,
  setReactions,
  updateReactionCount,
} from './events';
import { muteList } from './mute';
import { t } from './i18n';
import {
  following,
  getOwnReadRelays,
  getOwnWriteRelays,
  ingestRelayListEvent,
  LAST_READ_NOTIF_KEY,
  relayListMap,
  runtimeConfig,
  setActiveOutboxRelays,
  signer,
  uploadConfig,
  userPubkey,
} from './session';
import { showToast } from './toast';

export interface NotificationGroup {
  key: string;
  kind: 1 | 6 | 7;
  targetEventId?: string;
  events: Event[];
  latestAt: number;
}

const [followingTimelineIds, setFollowingTimelineIds] = createSignal<string[]>([]);
const [pendingNewIds, setPendingNewIds] = createSignal<string[]>([]);
const [globalTimelineIds, setGlobalTimelineIds] = createSignal<string[]>([]);
const [notificationIds, setNotificationIds] = createSignal<string[]>([]);
const [lastReadNotifAt, setLastReadNotifAt] = createSignal<number>(0);
const [timelineLoading, setTimelineLoading] = createSignal<boolean>(false);
const [loadingOlder, setLoadingOlder] = createSignal<boolean>(false);
const [hasMoreFollowing, setHasMoreFollowing] = createSignal<boolean>(true);
const [hasMoreGlobal, setHasMoreGlobal] = createSignal<boolean>(true);

let timelineSubs: SubCloser[] = [];
let globalSub: SubCloser | null = null;
let notifSub: SubCloser | null = null;
let timelineInitialLoaded = false;

const incomingBuffer: { event: Event; target: 'following' | 'global' | 'notification' }[] = [];
let flushTimer: ReturnType<typeof setTimeout> | null = null;

export function closeAllSubscriptions(): void {
  for (const s of timelineSubs) s.close();
  timelineSubs = [];
  globalSub?.close();
  globalSub = null;
  notifSub?.close();
  notifSub = null;
}

export function resetTimelines(): void {
  setFollowingTimelineIds([]);
  setPendingNewIds([]);
  setGlobalTimelineIds([]);
  setNotificationIds([]);
  setActiveOutboxRelays([]);
}

export function hydrateTimelineFromCache(
  myPubkey: string,
  followList: string[],
  cachedEvents: Event[],
): void {
  if (cachedEvents.length === 0) return;
  const authorSet = new Set([myPubkey, ...followList]);
  const ids: string[] = [];
  const createdAtById = new Map<string, number>();
  for (const ev of cachedEvents) {
    if (
      !createdAtById.has(ev.id) &&
      authorSet.has(ev.pubkey) &&
      (ev.kind === 1 || isPollEvent(ev) || isRepostEvent(ev))
    ) {
      createdAtById.set(ev.id, ev.created_at);
      ids.push(ev.id);
    }
  }
  if (ids.length > 0) {
    ids.sort((a, b) => (createdAtById.get(b) ?? 0) - (createdAtById.get(a) ?? 0));
    setFollowingTimelineIds(ids);
  }
}

function hydrateRepostTarget(ev: Event, toPersist: Event[]): void {
  if (!isRepostEvent(ev)) return;
  const targetId = getTargetEventId(ev);
  if (!targetId) return;
  const embedded = extractEmbeddedRepost(ev);
  if (embedded) {
    if (!events[embedded.id]) {
      setEvents((draft) => {
        draft[embedded.id] = embedded;
      });
      toPersist.push(embedded);
    }
    requestProfile(embedded.pubkey);
  } else if (!events[targetId]) {
    requestEvent(targetId, getTargetRelayHint(ev, targetId));
  }
}

function enqueueIncoming(event: Event, target: 'following' | 'global' | 'notification'): void {
  incomingBuffer.push({ event, target });
  if (flushTimer) return;
  flushTimer = setTimeout(flushIncomingBuffer, 180);
}

function flushIncomingBuffer(): void {
  flushTimer = null;
  if (incomingBuffer.length === 0) return;
  const items = incomingBuffer.splice(0, incomingBuffer.length);
  const myPk = userPubkey();

  const newFollowing: Event[] = [];
  const newGlobal: Event[] = [];
  const newNotifs: Event[] = [];
  const toPersist: Event[] = [];
  const incomingCreatedAt = new Map<string, number>();
  const getCreatedAt = (id: string) => incomingCreatedAt.get(id) ?? events[id]?.created_at ?? 0;

  for (const { event, target } of items) {
    incomingCreatedAt.set(event.id, event.created_at);
    const existed = Boolean(events[event.id]);
    if (!existed) {
      toPersist.push(event);
    }
    requestProfile(event.pubkey);

    if (event.kind === 7 || isRepostEvent(event)) {
      const targetId = getTargetEventId(event);
      if (targetId && !existed) {
        updateReactionCount(targetId, event.kind === 7 ? 7 : 6, event.pubkey === myPk, event.id);
      }
      hydrateRepostTarget(event, toPersist);
    }

    if (target === 'following' && (event.kind === 1 || isPollEvent(event) || isRepostEvent(event))) {
      newFollowing.push(event);
    } else if (target === 'global' && (event.kind === 1 || isPollEvent(event) || isRepostEvent(event))) {
      newGlobal.push(event);
    } else if (target === 'notification' && event.pubkey !== myPk) {
      newNotifs.push(event);
    }
  }

  if (toPersist.length > 0) {
    setEvents((draft) => {
      for (const ev of toPersist) {
        if (!draft[ev.id]) draft[ev.id] = ev;
      }
    });
    indexReplyEvents(toPersist);
  }

  if (newFollowing.length > 0) {
    const existing = new Set(followingTimelineIds());
    const freshById = new Map<string, Event>();
    for (const e of newFollowing) {
      if (!existing.has(e.id) && !freshById.has(e.id)) freshById.set(e.id, e);
    }
    const fresh = Array.from(freshById.values());
    if (fresh.length > 0) {
      if (!timelineInitialLoaded) {
        const merged = Array.from(new Set([...followingTimelineIds(), ...fresh.map((e) => e.id)]));
        merged.sort((a, b) => getCreatedAt(b) - getCreatedAt(a));
        setFollowingTimelineIds(merged);
      } else {
        const pendingSet = new Set(pendingNewIds());
        const topTs = getCreatedAt(followingTimelineIds()[0]);
        const newer: string[] = [];
        const older: string[] = [];
        for (const e of fresh) {
          if (e.created_at > topTs && e.pubkey !== myPk) {
            if (!pendingSet.has(e.id)) {
              pendingSet.add(e.id);
              newer.push(e.id);
            }
          } else {
            older.push(e.id);
          }
        }
        if (newer.length > 0) {
          setPendingNewIds((prev) => Array.from(new Set([...newer, ...prev])));
        }
        if (older.length > 0) {
          const merged = Array.from(new Set([...followingTimelineIds(), ...older]));
          merged.sort((a, b) => getCreatedAt(b) - getCreatedAt(a));
          setFollowingTimelineIds(merged);
        }
      }
    }
  }

  if (newGlobal.length > 0) {
    const existing = new Set(globalTimelineIds());
    const fresh = Array.from(
      new Set(newGlobal.filter((e) => !existing.has(e.id)).map((e) => e.id)),
    );
    if (fresh.length > 0) {
      const merged = Array.from(new Set([...globalTimelineIds(), ...fresh]));
      merged.sort((a, b) => getCreatedAt(b) - getCreatedAt(a));
      setGlobalTimelineIds(merged.slice(0, 300));
    }
  }

  if (newNotifs.length > 0) {
    const existing = new Set(notificationIds());
    const fresh = Array.from(
      new Set(newNotifs.filter((e) => !existing.has(e.id)).map((e) => e.id)),
    );
    if (fresh.length > 0) {
      const merged = Array.from(new Set([...notificationIds(), ...fresh]));
      merged.sort((a, b) => getCreatedAt(b) - getCreatedAt(a));
      setNotificationIds(merged.slice(0, 300));
    }
  }

  if (toPersist.length > 0) {
    void db.events.bulkPut(toPersist);
  }
}

export function flushPendingNewNotes(): void {
  const pending = pendingNewIds();
  if (pending.length === 0) return;
  const merged = Array.from(new Set([...pending, ...followingTimelineIds()]));
  merged.sort((a, b) => (events[b]?.created_at ?? 0) - (events[a]?.created_at ?? 0));
  setFollowingTimelineIds(merged);
  setPendingNewIds([]);
}

function buildFollowingRelayPlan(authors: string[]): Map<string, string[]> {
  const cfg = runtimeConfig();
  const plan = buildOutboxReadPlan(
    authors,
    relayListMap,
    getOwnReadRelays(),
    cfg.maxOutboxRelays,
    relayPool.getUnhealthyRelays(),
  );
  for (const ownRead of getOwnReadRelays()) {
    const normalized = normalizeRelayUrl(ownRead);
    if (!normalized) continue;
    const existing = new Set(plan.relayToAuthors.get(normalized) ?? []);
    for (const a of authors) existing.add(a);
    plan.relayToAuthors.set(normalized, Array.from(existing));
  }
  return plan.relayToAuthors;
}

export async function subscribeFollowingTimeline(opts?: { silent?: boolean }): Promise<void> {
  const silent = Boolean(opts?.silent && timelineInitialLoaded);
  for (const s of timelineSubs) s.close();
  timelineSubs = [];
  if (!silent) {
    timelineInitialLoaded = false;
    setTimelineLoading(true);
    setHasMoreFollowing(true);
  }

  const pk = userPubkey();
  const authors = pk ? Array.from(new Set([pk, ...following()])) : [];
  if (authors.length === 0) {
    if (!silent) setTimelineLoading(false);
    return;
  }

  const relayToAuthors = buildFollowingRelayPlan(authors);
  setActiveOutboxRelays(Array.from(relayToAuthors.keys()));

  let eoseRemaining = relayToAuthors.size;
  const defaultSince = Math.floor(Date.now() / 1000) - 86400 * 3;
  const latestKnownAt = followingTimelineIds().reduce(
    (max, id) => Math.max(max, events[id]?.created_at ?? 0),
    0,
  );
  const since = silent && latestKnownAt > 0 ? Math.max(defaultSince, latestKnownAt - 300) : defaultSince;

  for (const [relayUrl, relayAuthors] of relayToAuthors) {
    const sub = relayPool.subscribe(
      [relayUrl],
      { kinds: [1, 6, 16, 1068], authors: relayAuthors, since, limit: 80 },
      {
        onevent: (ev) => enqueueIncoming(ev, 'following'),
        oneose: () => {
          eoseRemaining--;
          if (eoseRemaining <= 0) {
            timelineInitialLoaded = true;
            setTimelineLoading(false);
          }
        },
      },
    );
    timelineSubs.push(sub);
  }

  if (!silent) {
    setTimeout(() => {
      timelineInitialLoaded = true;
      setTimelineLoading(false);
    }, 4000);
  }
}

export function subscribeGlobalTimeline(): void {
  globalSub?.close();
  setHasMoreGlobal(true);
  globalSub = relayPool.subscribe(
    getOwnReadRelays(),
    { kinds: [1, 6, 16, 1068], limit: 60 },
    { onevent: (ev) => enqueueIncoming(ev, 'global') },
  );
}

export async function resubscribeActiveTimelines(): Promise<void> {
  if (userPubkey() && timelineSubs.length > 0) {
    await subscribeFollowingTimeline({ silent: true });
  }
  if (globalSub) {
    subscribeGlobalTimeline();
  }
}

export async function loadOlderTimeline(feed: 'following' | 'global'): Promise<number> {
  if (loadingOlder()) return 0;
  const currentIds = feed === 'following' ? followingTimelineIds() : globalTimelineIds();
  if (currentIds.length === 0) return 0;

  let oldestTs = Infinity;
  for (const id of currentIds) {
    const ts = events[id]?.created_at;
    if (typeof ts === 'number' && ts < oldestTs) oldestTs = ts;
  }
  if (!Number.isFinite(oldestTs)) return 0;

  const until = oldestTs - 1;
  setLoadingOlder(true);

  try {
    let fetched: Event[] = [];
    if (feed === 'following') {
      const pk = userPubkey();
      const authors = pk ? Array.from(new Set([pk, ...following()])) : [];
      if (authors.length === 0) return 0;
      const relayToAuthors = buildFollowingRelayPlan(authors);
      const batches = await Promise.all(
        Array.from(relayToAuthors.entries()).map(([relayUrl, relayAuthors]) =>
          relayPool.query(
            [relayUrl],
            { kinds: [1, 6, 16, 1068], authors: relayAuthors, until, limit: 60 },
            5000,
          ),
        ),
      );
      fetched = batches.flat();
    } else {
      fetched = await relayPool.query(
        getOwnReadRelays(),
        { kinds: [1, 6, 16, 1068], until, limit: 60 },
        5000,
      );
    }

    const existingSet = new Set(currentIds);
    const freshById = new Map<string, Event>();
    const toPersist: Event[] = [];
    const fetchedCreatedAt = new Map<string, number>();
    const getCreatedAt = (id: string) => fetchedCreatedAt.get(id) ?? events[id]?.created_at ?? 0;

    for (const ev of fetched) {
      fetchedCreatedAt.set(ev.id, ev.created_at);
      if (!events[ev.id]) {
        toPersist.push(ev);
      }
      requestProfile(ev.pubkey);
      hydrateRepostTarget(ev, toPersist);
      if (!existingSet.has(ev.id) && !freshById.has(ev.id)) {
        freshById.set(ev.id, ev);
      }
    }

    if (toPersist.length > 0) {
      setEvents((draft) => {
        for (const ev of toPersist) {
          if (!draft[ev.id]) draft[ev.id] = ev;
        }
      });
      indexReplyEvents(toPersist);
    }

    const addedIds = Array.from(freshById.keys());
    if (addedIds.length > 0) {
      const merged = Array.from(new Set([...currentIds, ...addedIds]));
      merged.sort((a, b) => getCreatedAt(b) - getCreatedAt(a));
      if (feed === 'following') setFollowingTimelineIds(merged);
      else setGlobalTimelineIds(merged);
    } else if (feed === 'following') {
      setHasMoreFollowing(false);
    } else {
      setHasMoreGlobal(false);
    }

    if (toPersist.length > 0) {
      void db.events.bulkPut(toPersist);
    }
    if (freshById.size === 0) {
      showToast(t('timeline.noOlderFound'), 'info');
    }
    return freshById.size;
  } finally {
    setLoadingOlder(false);
  }
}

export async function subscribeNotifications(): Promise<void> {
  notifSub?.close();
  const pk = userPubkey();
  if (!pk) return;
  const since = Math.floor(Date.now() / 1000) - 86400 * 7;
  notifSub = relayPool.subscribe(
    getOwnReadRelays(),
    { kinds: [1, 6, 7], '#p': [pk], since, limit: 120 },
    { onevent: (ev) => enqueueIncoming(ev, 'notification') },
  );
}

export async function markNotificationsRead(): Promise<void> {
  const now = Math.floor(Date.now() / 1000);
  setLastReadNotifAt(now);
  await setAppState(LAST_READ_NOTIF_KEY, now);
}

export function getUnreadNotificationCount(): number {
  const cutoff = lastReadNotifAt();
  let count = 0;
  for (const id of notificationIds()) {
    const ev = events[id];
    if (ev && ev.created_at > cutoff) count++;
  }
  return count;
}

export function getGroupedNotifications(
  filter: 'all' | 'replies' | 'reactions',
): NotificationGroup[] {
  const groups = new Map<string, NotificationGroup>();
  const mute = muteList();

  for (const id of notificationIds()) {
    const ev = events[id];
    if (!ev || isEventMuted(ev, mute)) continue;
    if (filter === 'replies' && ev.kind !== 1) continue;
    if (filter === 'reactions' && ev.kind === 1) continue;

    if (ev.kind === 1) {
      groups.set(`reply:${ev.id}`, {
        key: `reply:${ev.id}`,
        kind: 1,
        targetEventId: getTargetEventId(ev),
        events: [ev],
        latestAt: ev.created_at,
      });
    } else if (ev.kind === 6 || ev.kind === 7) {
      const targetId = getTargetEventId(ev) ?? 'unknown';
      const key = `${ev.kind}:${targetId}`;
      const existing = groups.get(key);
      if (existing) {
        existing.events.push(ev);
        if (ev.created_at > existing.latestAt) existing.latestAt = ev.created_at;
      } else {
        groups.set(key, {
          key,
          kind: ev.kind,
          targetEventId: targetId,
          events: [ev],
          latestAt: ev.created_at,
        });
      }
    }
  }

  return Array.from(groups.values()).sort((a, b) => b.latestAt - a.latestAt);
}

export async function publishNote(
  content: string,
  opts?: {
    replyTo?: Event;
    images?: { processed: ProcessedImage }[];
    onProgress?: (msg: string) => void;
  },
): Promise<Event> {
  const currentSigner = signer();
  if (!currentSigner) throw new Error(t('auth.loginRequired'));

  const tags: string[][] = [];
  let finalContent = content.trim();
  const mentionedPubkeys: string[] = [];

  if (opts?.replyTo) {
    tags.push(['e', opts.replyTo.id, '', 'reply']);
    tags.push(['p', opts.replyTo.pubkey]);
    mentionedPubkeys.push(opts.replyTo.pubkey);
  }

  if (opts?.images && opts.images.length > 0) {
    const cfg = uploadConfig();
    const uploadedUrls: string[] = [];
    for (let i = 0; i < opts.images.length; i++) {
      opts.onProgress?.(
        t('composer.uploadingImage', { current: i + 1, total: opts.images.length }),
      );
      const res = await uploadImage(cfg, opts.images[i].processed, currentSigner);
      uploadedUrls.push(res.url);
      tags.push(buildImetaTag(res.url, opts.images[i].processed));
    }
    finalContent = [finalContent, ...uploadedUrls].filter(Boolean).join('\n');
  }

  if (!finalContent) throw new Error(t('composer.emptyContent'));

  for (const tag of extractHashtags(finalContent)) {
    tags.push(['t', tag]);
  }

  opts?.onProgress?.(t('composer.signing'));
  const template: EventTemplate = {
    kind: 1,
    created_at: Math.floor(Date.now() / 1000),
    tags,
    content: finalContent,
  };

  const signed = await currentSigner.signEvent(template);

  setEvents((draft) => {
    draft[signed.id] = signed;
  });
  indexReplyEvents([signed]);
  setFollowingTimelineIds((prev) => [signed.id, ...prev.filter((id) => id !== signed.id)]);
  void db.events.put(signed);

  opts?.onProgress?.(t('composer.publishing'));
  const targets = buildOutboxWriteRelays(
    getOwnWriteRelays(),
    mentionedPubkeys,
    relayListMap,
    runtimeConfig().defaultRelays,
  );
  const { succeeded } = await relayPool.publish(targets, signed);
  if (succeeded.length === 0) {
    showToast(t('composer.publishFailed'), 'error');
  } else {
    showToast(t('composer.published', { count: succeeded.length }), 'success');
  }
  return signed;
}

async function publishDeletion(
  eventIds: string[],
  kind: number,
  targetPubkey: string,
): Promise<void> {
  const currentSigner = signer();
  if (!currentSigner) throw new Error(t('auth.loginRequired'));
  const uniqueIds = Array.from(new Set(eventIds.filter(Boolean)));
  if (uniqueIds.length === 0) return;

  const signed = await currentSigner.signEvent({
    kind: 5,
    created_at: Math.floor(Date.now() / 1000),
    tags: [...uniqueIds.map((id) => ['e', id]), ['k', String(kind)]],
    content: '',
  });
  const targets = buildOutboxWriteRelays(
    getOwnWriteRelays(),
    [targetPubkey],
    relayListMap,
    runtimeConfig().defaultRelays,
  );
  await relayPool.publish(targets, signed);
  await db.events.bulkDelete(uniqueIds);
}

export async function publishReaction(target: Event, content = '+'): Promise<void> {
  const currentSigner = signer();
  const myPk = userPubkey();
  if (!currentSigner || !myPk) {
    showToast(t('auth.likeLoginRequired'), 'error');
    return;
  }

  const prev = reactions[target.id] ?? {
    likes: 0,
    likedByMe: false,
    reposts: 0,
    repostedByMe: false,
  };

  if (prev.likedByMe) {
    setReactions((draft) => {
      draft[target.id] = {
        ...prev,
        likes: Math.max(0, prev.likes - 1),
        likedByMe: false,
        myLikeEventId: undefined,
      };
    });
    try {
      let idsToDelete = prev.myLikeEventId ? [prev.myLikeEventId] : [];
      if (idsToDelete.length === 0) {
        const found = await relayPool.query(
          Array.from(new Set([...getOwnWriteRelays(), ...getOwnReadRelays()])),
          { kinds: [7], authors: [myPk], '#e': [target.id], limit: 10 },
          3500,
        );
        idsToDelete = found.map((e) => e.id);
      }
      await publishDeletion(idsToDelete, 7, target.pubkey);
      showToast(t('action.unliked'), 'info');
    } catch (err) {
      setReactions((draft) => {
        draft[target.id] = prev;
      });
      showToast(err instanceof Error ? err.message : t('action.unlikeFailed'), 'error');
    }
    return;
  }

  setReactions((draft) => {
    draft[target.id] = { ...prev, likes: prev.likes + 1, likedByMe: true };
  });
  try {
    const signed = await currentSigner.signEvent({
      kind: 7,
      created_at: Math.floor(Date.now() / 1000),
      tags: [
        ['e', target.id],
        ['p', target.pubkey],
      ],
      content,
    });
    setReactions((draft) => {
      if (draft[target.id]) {
        draft[target.id].myLikeEventId = signed.id;
      }
    });
    const targets = buildOutboxWriteRelays(
      getOwnWriteRelays(),
      [target.pubkey],
      relayListMap,
      runtimeConfig().defaultRelays,
    );
    await relayPool.publish(targets, signed);
  } catch (err) {
    setReactions((draft) => {
      draft[target.id] = prev;
    });
    showToast(err instanceof Error ? err.message : t('action.likeFailed'), 'error');
  }
}

export async function publishRepost(target: Event): Promise<void> {
  const currentSigner = signer();
  const myPk = userPubkey();
  if (!currentSigner || !myPk) {
    showToast(t('auth.repostLoginRequired'), 'error');
    return;
  }

  const prev = reactions[target.id] ?? {
    likes: 0,
    likedByMe: false,
    reposts: 0,
    repostedByMe: false,
  };

  if (prev.repostedByMe) {
    setReactions((draft) => {
      draft[target.id] = {
        ...prev,
        reposts: Math.max(0, prev.reposts - 1),
        repostedByMe: false,
        myRepostEventId: undefined,
      };
    });
    try {
      let idsToDelete = prev.myRepostEventId ? [prev.myRepostEventId] : [];
      if (idsToDelete.length === 0) {
        const found = await relayPool.query(
          Array.from(new Set([...getOwnWriteRelays(), ...getOwnReadRelays()])),
          { kinds: [6, 16], authors: [myPk], '#e': [target.id], limit: 10 },
          3500,
        );
        idsToDelete = found.map((e) => e.id);
      }
      await publishDeletion(idsToDelete, 6, target.pubkey);
      if (idsToDelete.length > 0) {
        const delSet = new Set(idsToDelete);
        setFollowingTimelineIds((list) => list.filter((id) => !delSet.has(id)));
        setGlobalTimelineIds((list) => list.filter((id) => !delSet.has(id)));
      }
      showToast(t('action.unreposted'), 'info');
    } catch (err) {
      setReactions((draft) => {
        draft[target.id] = prev;
      });
      showToast(err instanceof Error ? err.message : t('action.unrepostFailed'), 'error');
    }
    return;
  }

  setReactions((draft) => {
    draft[target.id] = { ...prev, reposts: prev.reposts + 1, repostedByMe: true };
  });
  try {
    const signed = await currentSigner.signEvent({
      kind: 6,
      created_at: Math.floor(Date.now() / 1000),
      tags: [
        ['e', target.id, ''],
        ['p', target.pubkey],
      ],
      content: JSON.stringify(target),
    });
    setReactions((draft) => {
      if (draft[target.id]) {
        draft[target.id].myRepostEventId = signed.id;
      }
    });
    const targets = buildOutboxWriteRelays(
      getOwnWriteRelays(),
      [target.pubkey],
      relayListMap,
      runtimeConfig().defaultRelays,
    );
    await relayPool.publish(targets, signed);
    showToast(t('action.reposted'), 'success');
  } catch (err) {
    setReactions((draft) => {
      draft[target.id] = prev;
    });
    showToast(err instanceof Error ? err.message : t('action.repostFailed'), 'error');
  }
}

export async function publishPollVote(pollEvent: Event, optionIds: string[]): Promise<Event> {
  const currentSigner = signer();
  const myPk = userPubkey();
  if (!currentSigner || !myPk) {
    throw new Error(t('poll.voteLoginRequired'));
  }

  const poll = parsePollEvent(pollEvent);
  if (!poll) {
    throw new Error(t('poll.invalidPoll'));
  }
  if (poll.endsAt !== undefined && Math.floor(Date.now() / 1000) >= poll.endsAt) {
    throw new Error(t('poll.endedError'));
  }

  const template = buildPollResponseTemplate(poll.id, optionIds);
  if (template.tags.filter((tag) => tag[0] === 'response').length === 0) {
    throw new Error(t('poll.selectOption'));
  }

  const signed = await currentSigner.signEvent(template);
  recordPollResponse(poll.id, signed);

  const targets = Array.from(
    new Set([
      ...poll.relays,
      ...getOwnWriteRelays(),
      ...runtimeConfig().defaultRelays,
    ]),
  );
  const { succeeded } = await relayPool.publish(targets, signed);
  if (succeeded.length === 0) {
    showToast(t('poll.voteFailed'), 'error');
  } else {
    showToast(t('poll.votedToast'), 'success');
  }
  return signed;
}

export async function publishOwnRelayList(entries: RelayEntry[]): Promise<void> {
  const currentSigner = signer();
  if (!currentSigner) throw new Error(t('auth.loginRequired'));

  const template = buildRelayListTemplate(entries);
  const signed = await currentSigner.signEvent(template);
  await ingestRelayListEvent(signed);

  const cfg = runtimeConfig();
  const targets = Array.from(
    new Set([
      ...cfg.bootstrapRelays,
      ...entries.filter((e) => e.write).map((e) => e.url),
      ...getOwnWriteRelays(),
    ]),
  );
  const { succeeded } = await relayPool.publish(targets, signed);
  if (succeeded.length === 0) {
    throw new Error(t('settings.relayPublishFailed'));
  }
  showToast(t('settings.relayUpdated', { count: succeeded.length }), 'success');
  await Promise.all([subscribeFollowingTimeline(), subscribeNotifications()]);
}

export {
  followingTimelineIds,
  globalTimelineIds,
  hasMoreFollowing,
  hasMoreGlobal,
  lastReadNotifAt,
  loadingOlder,
  notificationIds,
  pendingNewIds,
  setLastReadNotifAt,
  timelineLoading,
};
