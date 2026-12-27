import type { Event } from 'nostr-tools';
import { createSignal } from 'solid-js';
import { getAppState, setAppState } from '../nostr/db';
import {
  buildEncryptedMuteListTemplate,
  decryptMuteListEvent,
  EMPTY_MUTE_LIST,
  isEventMuted,
  withAddedMuteTag,
  withRemovedMuteTag,
  type MuteList,
  type MuteVisibility,
} from '../nostr/mute';
import { relayPool } from '../nostr/pool';
import { resolveRepostEvent } from '../nostr/repost';
import { events, requestProfile } from './events';
import {
  getOwnReadRelays,
  getOwnWriteRelays,
  MUTE_LIST_KEY,
  runtimeConfig,
  signer,
  userPubkey,
} from './session';
import { t } from './i18n';
import { showToast } from './toast';

const [muteList, setMuteList] = createSignal<MuteList>(EMPTY_MUTE_LIST);

export async function loadSavedMuteList(): Promise<void> {
  const savedMute = await getAppState<Partial<MuteList>>(MUTE_LIST_KEY);
  if (savedMute) {
    setMuteList({
      ...EMPTY_MUTE_LIST,
      ...savedMute,
      publicTags: Array.isArray(savedMute.publicTags) ? savedMute.publicTags : [],
      privateTags: Array.isArray(savedMute.privateTags) ? savedMute.privateTags : [],
    });
  }
}

export function resetMuteList(): void {
  setMuteList(EMPTY_MUTE_LIST);
}

export async function applyMuteEvent(muteEv: Event, force = false): Promise<void> {
  const pk = userPubkey() ?? muteEv.pubkey;
  const current = muteList();
  if (!force && current.updated_at > muteEv.created_at) return;
  if (
    !force &&
    current.updated_at === muteEv.created_at &&
    !current.hasUndecryptedPrivateContent &&
    (current.privateTags.length > 0 || !muteEv.content.trim())
  ) {
    return;
  }

  const parsed = await decryptMuteListEvent(muteEv, pk, signer());
  setMuteList(parsed);
  await setAppState(MUTE_LIST_KEY, parsed);
  for (const mutedPk of parsed.pubkeys) {
    requestProfile(mutedPk);
  }
}

export async function refreshMuteList(pubkeyOverride?: string, force = false): Promise<MuteList> {
  const pk = pubkeyOverride ?? userPubkey();
  if (!pk) return EMPTY_MUTE_LIST;

  const cfg = runtimeConfig();
  const relays = Array.from(
    new Set([...getOwnWriteRelays(), ...getOwnReadRelays(), ...cfg.defaultRelays]),
  );

  const [k10000, k30000] = await Promise.all([
    relayPool.query(relays, { authors: [pk], kinds: [10000], limit: 5 }, 4500),
    relayPool.query(relays, { authors: [pk], kinds: [30000], '#d': ['mute'], limit: 5 }, 4500),
  ]);

  let latest10000: Event | null = null;
  for (const ev of k10000) {
    if (!latest10000 || ev.created_at > latest10000.created_at) latest10000 = ev;
  }

  let latest30000: Event | null = null;
  for (const ev of k30000) {
    if (!latest30000 || ev.created_at > latest30000.created_at) latest30000 = ev;
  }

  const chosen =
    latest10000 && latest30000
      ? latest10000.created_at >= latest30000.created_at
        ? latest10000
        : latest30000
      : (latest10000 ?? latest30000);

  if (chosen) {
    await applyMuteEvent(chosen, force);
  }
  return muteList();
}

export function isEventHiddenByMute(ev: Event): boolean {
  const inner = resolveRepostEvent(ev, (id) => events[id]);
  return isEventMuted(ev, muteList(), inner);
}

export function isPubkeyMuted(pubkey: string): boolean {
  return muteList().pubkeys.includes(pubkey.toLowerCase());
}

async function saveAndPublishMuteList(next: MuteList): Promise<void> {
  const currentSigner = signer();
  const pk = userPubkey();
  if (!currentSigner || !pk) throw new Error(t('auth.loginRequired'));

  const prev = muteList();
  const updated: MuteList = {
    ...next,
    updated_at: Math.floor(Date.now() / 1000),
  };
  setMuteList(updated);

  try {
    const template = await buildEncryptedMuteListTemplate(updated, pk, currentSigner);
    const signed = await currentSigner.signEvent(template);
    await setAppState(MUTE_LIST_KEY, updated);
    const targets = Array.from(
      new Set([...getOwnWriteRelays(), ...runtimeConfig().bootstrapRelays]),
    );
    await relayPool.publish(targets, signed);
  } catch (err) {
    setMuteList(prev);
    throw err;
  }
}

export async function toggleMutePubkey(
  pubkey: string,
  visibility: MuteVisibility = 'private',
): Promise<void> {
  const pk = pubkey.toLowerCase();
  const cur = muteList();
  const exists = cur.pubkeys.includes(pk);
  const next = exists
    ? withRemovedMuteTag(cur, 'p', pk)
    : withAddedMuteTag(cur, 'p', pk, visibility);
  await saveAndPublishMuteList(next);
  showToast(
    exists
      ? t('mute.unmutedToast')
      : visibility === 'private'
        ? t('mute.userAddedPrivate')
        : t('mute.userAddedPublic'),
    'info',
  );
}

export async function addMuteWord(
  rawWord: string,
  visibility: MuteVisibility = 'private',
): Promise<void> {
  const word = rawWord.trim().toLowerCase();
  if (!word) return;
  const cur = muteList();
  if (cur.words.includes(word)) return;
  await saveAndPublishMuteList(withAddedMuteTag(cur, 'word', word, visibility));
  showToast(
    visibility === 'private'
      ? t('mute.wordAddedPrivate', { word })
      : t('mute.wordAddedPublic', { word }),
    'success',
  );
}

export async function removeMuteWord(word: string): Promise<void> {
  const cur = muteList();
  await saveAndPublishMuteList(withRemovedMuteTag(cur, 'word', word));
  showToast(t('mute.wordRemoved', { word }), 'info');
}

export async function addMuteHashtag(
  rawTag: string,
  visibility: MuteVisibility = 'private',
): Promise<void> {
  const tag = rawTag.trim().replace(/^#/, '').toLowerCase();
  if (!tag) return;
  const cur = muteList();
  if (cur.hashtags.includes(tag)) return;
  await saveAndPublishMuteList(withAddedMuteTag(cur, 't', tag, visibility));
  showToast(
    visibility === 'private'
      ? t('mute.tagAddedPrivate', { tag })
      : t('mute.tagAddedPublic', { tag }),
    'success',
  );
}

export async function removeMuteHashtag(tag: string): Promise<void> {
  const cur = muteList();
  await saveAndPublishMuteList(withRemovedMuteTag(cur, 't', tag));
  showToast(t('mute.tagRemoved', { tag }), 'info');
}

export { muteList };
