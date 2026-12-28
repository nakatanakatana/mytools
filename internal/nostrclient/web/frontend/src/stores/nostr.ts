import type { Event } from 'nostr-tools';
import { loadRuntimeConfig } from '../nostr/config';
import { db, getAppState, getRecentEvents, pruneOldEvents, setAppState } from '../nostr/db';
import { buildUpdatedContactsTemplate } from '../nostr/follows';
import type { UploadConfig } from '../nostr/media/uploader';
import { normalizeRelayUrl } from '../nostr/outbox/relayList';
import { relayPool } from '../nostr/pool';
import {
  clearNip46Session,
  connectWithBunkerInput,
  ReadOnlySigner,
  restoreNip46Session,
} from '../nostr/signer/nip46';
import type { NostrSigner } from '../nostr/signer/types';
import {
  indexReplyEvents,
  ingestProfileEvent,
  setEvents,
  setProfiles,
  setUserFollowers,
  setUserFollowing,
  userFollowers,
} from './events';
import { t } from './i18n';
import { showToast } from './toast';
import { applyMuteEvent, loadSavedMuteList, refreshMuteList, resetMuteList } from './mute';
import { clearAllScrollStates } from './scroll';
import {
  FOLLOWING_KEY,
  following,
  getOwnReadRelays,
  getOwnWriteRelays,
  handleAuthUrl,
  ingestRelayListEvent,
  LAST_READ_NOTIF_KEY,
  READONLY_PUBKEY_KEY,
  relayConnectionStatus,
  relayListMap,
  runtimeConfig,
  setAuthLoading,
  setFollowing,
  setRelayConnectionStatus,
  setRelayLists,
  setRuntimeConfig,
  setSigner,
  setUploadConfigState,
  setUserPubkey,
  signer,
  UPLOAD_CONFIG_KEY,
  updateUploadConfig,
  uploadConfig,
  userPubkey,
} from './session';
import {
  closeAllSubscriptions,
  hydrateTimelineFromCache,
  resetTimelines,
  resubscribeActiveTimelines,
  setLastReadNotifAt,
  subscribeFollowingTimeline,
  subscribeNotifications,
} from './timeline';

let initialCachedEvents: Event[] = [];
let ownContactsEvent: Event | null = null;
let connectionStatusPollTimer: ReturnType<typeof setInterval> | null = null;

function syncRelayConnectionStatus(): void {
  const raw = relayPool.getConnectionStatus();
  const next: Record<string, boolean> = {};
  for (const [url, connected] of raw) {
    const normalized = normalizeRelayUrl(url) ?? url;
    next[normalized] = Boolean(next[normalized] || connected);
  }
  const prev = relayConnectionStatus();
  const prevKeys = Object.keys(prev);
  const nextKeys = Object.keys(next);
  if (
    prevKeys.length === nextKeys.length &&
    nextKeys.every((k) => prev[k] === next[k])
  ) {
    return;
  }
  setRelayConnectionStatus(next);
}

export async function initApp(): Promise<void> {
  const cfg = await loadRuntimeConfig();
  setRuntimeConfig(cfg);

  const savedUpload = await getAppState<UploadConfig>(UPLOAD_CONFIG_KEY);
  if (savedUpload) {
    setUploadConfigState(savedUpload);
  } else {
    setUploadConfigState({
      provider: 'blossom',
      blossomServer: cfg.blossomServers[0] ?? 'https://blossom.primal.net',
      nip96Endpoint: cfg.defaultNip96Url,
    });
  }

  const savedLastRead = await getAppState<number>(LAST_READ_NOTIF_KEY);
  if (typeof savedLastRead === 'number') {
    setLastReadNotifAt(savedLastRead);
  }

  const savedFollowing = await getAppState<string[]>(FOLLOWING_KEY);
  if (Array.isArray(savedFollowing) && savedFollowing.length > 0) {
    setFollowing(savedFollowing);
  }

  await loadSavedMuteList();

  const [cachedProfiles, cachedRelays, cachedEvents] = await Promise.all([
    db.profiles.toArray(),
    db.relayLists.toArray(),
    getRecentEvents(150),
  ]);
  initialCachedEvents = cachedEvents;

  setProfiles((draft) => {
    for (const p of cachedProfiles) draft[p.pubkey] = p.metadata;
  });
  setRelayLists((draft) => {
    for (const r of cachedRelays) {
      relayListMap.set(r.pubkey, r);
      draft[r.pubkey] = r;
    }
  });
  setEvents((draft) => {
    for (const ev of cachedEvents) draft[ev.id] = ev;
  });
  indexReplyEvents(cachedEvents);

  relayPool.onConnectionChange(syncRelayConnectionStatus);
  syncRelayConnectionStatus();
  if (typeof window !== 'undefined' && !connectionStatusPollTimer) {
    connectionStatusPollTimer = setInterval(() => {
      if (typeof document === 'undefined' || document.visibilityState === 'visible') {
        syncRelayConnectionStatus();
      }
    }, 3000);
  }

  relayPool.onReconnect(({ reason, hiddenDurationMs }) => {
    syncRelayConnectionStatus();
    const currentSigner = signer();
    if (currentSigner?.reconnect) void currentSigner.reconnect();
    if (!userPubkey()) return;
    const shouldResubscribe = reason === 'online' || hiddenDurationMs >= 30_000;
    if (shouldResubscribe) {
      void subscribeNotifications();
      void resubscribeActiveTimelines();
    }
  });

  try {
    const restored = await restoreNip46Session(handleAuthUrl);
    if (restored) {
      await activateSigner(restored);
      return;
    }
    const roPubkey = await getAppState<string>(READONLY_PUBKEY_KEY);
    if (roPubkey) {
      await activateSigner(new ReadOnlySigner(roPubkey));
      return;
    }
  } catch (err) {
    console.warn('session restore failed', err);
  } finally {
    setAuthLoading(false);
  }
}

export async function activateSigner(newSigner: NostrSigner): Promise<void> {
  setAuthLoading(true);
  try {
    const pk = await newSigner.getPublicKey();
    setSigner(newSigner);
    setUserPubkey(pk);
    relayPool.setAuthSigner(
      newSigner.method === 'nip46' ? (evt) => newSigner.signEvent(evt) : null,
    );

    // Immediately render cached timeline instead of blocking the UI on relay queries.
    if (initialCachedEvents.length > 0) {
      hydrateTimelineFromCache(pk, following(), initialCachedEvents);
      initialCachedEvents = [];
    }

    setAuthLoading(false);
    void bootstrapUserAccount(pk);
  } catch (err) {
    setAuthLoading(false);
    throw err;
  }
}

export async function loginWithBunker(input: string): Promise<void> {
  const adapter = await connectWithBunkerInput(input, handleAuthUrl);
  await activateSigner(adapter);
}

export async function loginReadOnly(pubkeyHex: string): Promise<void> {
  await setAppState(READONLY_PUBKEY_KEY, pubkeyHex);
  await activateSigner(new ReadOnlySigner(pubkeyHex));
}

export async function logout(): Promise<void> {
  closeAllSubscriptions();
  relayPool.setAuthSigner(null);
  const s = signer();
  if (s?.close) await s.close();
  await clearNip46Session();
  await setAppState(READONLY_PUBKEY_KEY, null);
  await setAppState(FOLLOWING_KEY, null);
  setSigner(null);
  setUserPubkey(null);
  setFollowing([]);
  ownContactsEvent = null;
  resetMuteList();
  resetTimelines();
  clearAllScrollStates();
}

async function bootstrapUserAccount(pubkey: string): Promise<void> {
  const cfg = runtimeConfig();
  const cachedOwn = relayListMap.get(pubkey);

  // Start subscriptions immediately so the timeline and relay status are active right after reload.
  void subscribeFollowingTimeline();
  void subscribeNotifications();

  const bootstrapRelays = Array.from(
    new Set([
      ...(cachedOwn?.read ?? []),
      ...(cachedOwn?.write ?? []),
      ...cfg.bootstrapRelays,
      ...cfg.defaultRelays,
    ]),
  );

  const metaEvents = await relayPool.query(
    bootstrapRelays,
    { authors: [pubkey], kinds: [0, 3, 10000, 10002, 10063] },
    3000,
  );

  const latestByKind = new Map<number, Event>();
  for (const ev of metaEvents) {
    const prev = latestByKind.get(ev.kind);
    if (!prev || ev.created_at > prev.created_at) latestByKind.set(ev.kind, ev);
  }

  const profileEv = latestByKind.get(0);
  if (profileEv) ingestProfileEvent(profileEv);

  const prevRelayUpdatedAt = relayListMap.get(pubkey)?.updated_at ?? 0;
  const relayEv = latestByKind.get(10002);
  let relayListChanged = false;
  if (relayEv) {
    await ingestRelayListEvent(relayEv);
    relayListChanged = relayEv.created_at > prevRelayUpdatedAt;
  }

  // Refresh mute list in background without blocking timeline startup.
  const muteEv = latestByKind.get(10000);
  void (async () => {
    if (muteEv) await applyMuteEvent(muteEv);
    await refreshMuteList(pubkey);
  })();

  const blossomEv = latestByKind.get(10063);
  if (blossomEv) {
    const servers = blossomEv.tags.filter((t) => t[0] === 'server' && t[1]).map((t) => t[1]);
    if (servers.length > 0) {
      await db.blossomLists.put({ pubkey, updated_at: blossomEv.created_at, servers });
      const current = uploadConfig();
      if (!current.blossomServer) {
        await updateUploadConfig({ ...current, blossomServer: servers[0] });
      }
    }
  }

  const contactsEv = latestByKind.get(3);
  if (contactsEv && (!ownContactsEvent || contactsEv.created_at >= ownContactsEvent.created_at)) {
    ownContactsEvent = contactsEv;
  }
  const follows = contactsEv
    ? Array.from(new Set(contactsEv.tags.filter((t) => t[0] === 'p' && t[1]).map((t) => t[1])))
    : following();

  const followingChanged =
    follows.length !== following().length ||
    follows.some((pk, idx) => pk !== following()[idx]);

  if (follows.length > 0) {
    setFollowing(follows);
    if (followingChanged) {
      await setAppState(FOLLOWING_KEY, follows);
    }
  }

  if (followingChanged || relayListChanged) {
    await discoverRelayLists(follows);
    await Promise.all([subscribeFollowingTimeline(), subscribeNotifications()]);
  } else {
    void discoverRelayLists(follows).then((updated) => {
      if (updated && userPubkey() === pubkey) {
        void subscribeFollowingTimeline({ silent: true });
      }
    });
  }
  void pruneOldEvents();
}

async function discoverRelayLists(pubkeys: string[]): Promise<boolean> {
  if (pubkeys.length === 0) return false;
  const nowSec = Math.floor(Date.now() / 1000);
  const ttlSec = 24 * 3600;
  const staleOrMissing = pubkeys.filter((pk) => {
    const cached = relayListMap.get(pk);
    return !cached || nowSec - cached.updated_at > ttlSec;
  });
  if (staleOrMissing.length === 0) return false;

  const cfg = runtimeConfig();
  const chunkSize = 150;
  let updated = false;
  for (let i = 0; i < staleOrMissing.length; i += chunkSize) {
    const chunk = staleOrMissing.slice(i, i + chunkSize);
    const evs = await relayPool.query(
      cfg.bootstrapRelays,
      { kinds: [10002], authors: chunk },
      3500,
    );
    for (const ev of evs) {
      const prevUpdatedAt = relayListMap.get(ev.pubkey)?.updated_at ?? 0;
      await ingestRelayListEvent(ev);
      if (ev.created_at > prevUpdatedAt) {
        updated = true;
      }
    }
  }
  return updated;
}

export function isFollowingPubkey(pubkey: string): boolean {
  if (!pubkey) return false;
  const target = pubkey.toLowerCase();
  return following().some((pk) => pk.toLowerCase() === target);
}

export async function toggleFollowPubkey(targetPubkey: string): Promise<boolean> {
  const currentSigner = signer();
  const myPk = userPubkey();
  if (!currentSigner || !myPk) {
    throw new Error(t('auth.loginRequired'));
  }

  const targetLower = targetPubkey.toLowerCase();
  const currentlyFollowing = isFollowingPubkey(targetLower);
  const action: 'follow' | 'unfollow' = currentlyFollowing ? 'unfollow' : 'follow';

  const cfg = runtimeConfig();
  const queryRelays = Array.from(
    new Set([
      ...getOwnWriteRelays(),
      ...getOwnReadRelays(),
      ...cfg.bootstrapRelays,
      ...cfg.defaultRelays,
    ]),
  );

  const fetched = await relayPool.query(
    queryRelays,
    { kinds: [3], authors: [myPk], limit: 3 },
    3500,
  );

  let baseEvent = ownContactsEvent?.pubkey.toLowerCase() === myPk.toLowerCase() ? ownContactsEvent : null;
  for (const ev of fetched) {
    if (ev.kind === 3 && ev.pubkey.toLowerCase() === myPk.toLowerCase()) {
      if (!baseEvent || ev.created_at > baseEvent.created_at) {
        baseEvent = ev;
      }
    }
  }

  const relayHint = relayListMap.get(targetLower)?.write[0];
  const { template, following: nextFollowing } = buildUpdatedContactsTemplate(
    baseEvent,
    following(),
    targetLower,
    action,
    relayHint,
  );

  const signed = await currentSigner.signEvent(template);
  const publishTargets = Array.from(
    new Set([
      ...getOwnWriteRelays(),
      ...cfg.bootstrapRelays,
      ...cfg.defaultRelays,
    ]),
  );
  const { succeeded } = await relayPool.publish(publishTargets, signed);
  if (succeeded.length === 0) {
    throw new Error(t('profile.followUpdateFailed'));
  }

  ownContactsEvent = signed;
  setFollowing(nextFollowing);
  await setAppState(FOLLOWING_KEY, nextFollowing);
  setUserFollowing((draft) => {
    draft[myPk] = nextFollowing;
  });

  const cachedTargetFollowers = userFollowers[targetLower];
  if (cachedTargetFollowers !== undefined) {
    const myLower = myPk.toLowerCase();
    const updatedFollowers =
      action === 'follow'
        ? [myLower, ...cachedTargetFollowers.filter((pk) => pk.toLowerCase() !== myLower)]
        : cachedTargetFollowers.filter((pk) => pk.toLowerCase() !== myLower);
    setUserFollowers((draft) => {
      draft[targetLower] = updatedFollowers;
    });
  }

  showToast(
    action === 'follow' ? t('profile.followedToast') : t('profile.unfollowedToast'),
    action === 'follow' ? 'success' : 'info',
  );

  if (action === 'follow') {
    void discoverRelayLists([targetLower]).finally(() => {
      if (userPubkey() === myPk) {
        void subscribeFollowingTimeline({ silent: true });
      }
    });
  } else {
    void subscribeFollowingTimeline({ silent: true });
  }

  return action === 'follow';
}

export { getTargetEventId } from '../nostr/repost';
export {
  events,
  fetchEventReplies,
  fetchHashtagNotes,
  fetchPollResponses,
  fetchUserFollowers,
  fetchUserFollowing,
  fetchUserNotes,
  indexReplyEvents,
  missingEvents,
  pollResponses,
  profiles,
  reactions,
  replyIds,
  requestEvent,
  requestEventReplies,
  requestProfile,
  userFollowers,
  userFollowing,
  type ReactionSummary,
} from './events';
export {
  addMuteHashtag,
  addMuteWord,
  isEventHiddenByMute,
  isPubkeyMuted,
  muteList,
  refreshMuteList,
  removeMuteHashtag,
  removeMuteWord,
  toggleMutePubkey,
} from './mute';
export {
  activeOutboxRelays,
  authLoading,
  following,
  getOwnReadRelays,
  getOwnWriteRelays,
  relayConnectionStatus,
  relayLists,
  runtimeConfig,
  signer,
  updateUploadConfig,
  uploadConfig,
  userPubkey,
} from './session';
export {
  flushPendingNewNotes,
  followingTimelineIds,
  getGroupedNotifications,
  getUnreadNotificationCount,
  globalTimelineIds,
  hasMoreFollowing,
  hasMoreGlobal,
  lastReadNotifAt,
  loadingOlder,
  loadOlderTimeline,
  markNotificationsRead,
  notificationIds,
  pendingNewIds,
  publishNote,
  publishOwnRelayList,
  publishPollVote,
  publishReaction,
  publishRepost,
  subscribeFollowingTimeline,
  subscribeGlobalTimeline,
  subscribeNotifications,
  timelineLoading,
  type NotificationGroup,
} from './timeline';
