import type { Event } from 'nostr-tools';
import { createSignal, createStore } from 'solid-js';
import { getRuntimeConfig, type RuntimeConfig } from '../nostr/config';
import { db, setAppState, type StoredRelayList } from '../nostr/db';
import type { UploadConfig } from '../nostr/media/uploader';
import { normalizeRelayUrl, parseRelayListEvent } from '../nostr/outbox/relayList';
import type { NostrSigner } from '../nostr/signer/types';
import { t } from './i18n';
import { showToast } from './toast';

export const UPLOAD_CONFIG_KEY = 'upload_config';
export const LAST_READ_NOTIF_KEY = 'last_read_notif_at';
export const READONLY_PUBKEY_KEY = 'readonly_pubkey';
export const MUTE_LIST_KEY = 'mute_list';
export const FOLLOWING_KEY = 'following_pubkeys';

const [runtimeConfig, setRuntimeConfig] = createSignal<RuntimeConfig>(getRuntimeConfig());
const [signer, setSigner] = createSignal<NostrSigner | null>(null);
const [userPubkey, setUserPubkey] = createSignal<string | null>(null);
const [authLoading, setAuthLoading] = createSignal<boolean>(true);
const [following, setFollowing] = createSignal<string[]>([]);
const [activeOutboxRelays, setActiveOutboxRelays] = createSignal<string[]>([]);
const [relayConnectionStatus, setRelayConnectionStatus] = createSignal<Record<string, boolean>>({});

const [relayLists, setRelayLists] = createStore<Record<string, StoredRelayList>>({});
export const relayListMap = new Map<string, StoredRelayList>();

const [uploadConfig, setUploadConfigState] = createSignal<UploadConfig>({
  provider: 'blossom',
  blossomServer: getRuntimeConfig().blossomServers[0] ?? 'https://blossom.primal.net',
  nip96Endpoint: getRuntimeConfig().defaultNip96Url,
});

export function handleAuthUrl(url: string): void {
  showToast(t('auth.signerApprovalNeeded'), 'info', {
    durationMs: 10000,
    actionLabel: t('login.openAuthScreen'),
    actionUrl: url,
  });
}

function normalizeRelays(relays: string[]): string[] {
  return Array.from(
    new Set(
      relays.map((u) => normalizeRelayUrl(u)).filter((u): u is string => u !== null),
    ),
  );
}

export function getOwnReadRelays(): string[] {
  const pk = userPubkey();
  const own = pk ? relayListMap.get(pk)?.read : undefined;
  return normalizeRelays(own && own.length > 0 ? own : runtimeConfig().defaultRelays);
}

export function getOwnWriteRelays(): string[] {
  const pk = userPubkey();
  const own = pk ? relayListMap.get(pk)?.write : undefined;
  return normalizeRelays(own && own.length > 0 ? own : runtimeConfig().defaultRelays);
}

export async function ingestRelayListEvent(ev: Event): Promise<void> {
  const parsed = parseRelayListEvent(ev);
  const prev = relayListMap.get(parsed.pubkey);
  if (prev && prev.updated_at >= parsed.updated_at) return;
  relayListMap.set(parsed.pubkey, parsed);
  setRelayLists((draft) => {
    draft[parsed.pubkey] = parsed;
  });
  await db.relayLists.put(parsed);
}

export async function updateUploadConfig(next: UploadConfig): Promise<void> {
  setUploadConfigState(next);
  await setAppState(UPLOAD_CONFIG_KEY, next);
}

export {
  activeOutboxRelays,
  authLoading,
  following,
  relayConnectionStatus,
  relayLists,
  runtimeConfig,
  setActiveOutboxRelays,
  setAuthLoading,
  setFollowing,
  setRelayConnectionStatus,
  setRelayLists,
  setRuntimeConfig,
  setSigner,
  setUploadConfigState,
  setUserPubkey,
  signer,
  uploadConfig,
  userPubkey,
};
