import * as nip19 from 'nostr-tools/nip19';
import { For, Show, createEffect, createSignal } from 'solid-js';
import {
  Globe,
  Lock,
  LogOut,
  Monitor,
  Moon,
  Plus,
  RefreshCw,
  Save,
  Sun,
  Trash2,
  VolumeX,
} from '../../components/Icons';
import type { UploadProvider } from '../../nostr/media/uploader';
import { getMuteTagVisibility, type MuteVisibility } from '../../nostr/mute';
import {
  normalizeRelayUrl,
  toRelayEntries,
  type RelayEntry,
} from '../../nostr/outbox/relayList';
import {
  addMuteHashtag,
  addMuteWord,
  getOwnReadRelays,
  getOwnWriteRelays,
  logout,
  muteList,
  profiles,
  publishOwnRelayList,
  refreshMuteList,
  relayLists,
  removeMuteHashtag,
  removeMuteWord,
  runtimeConfig,
  signer,
  toggleMutePubkey,
  updateUploadConfig,
  uploadConfig,
  userPubkey,
} from '../../stores/nostr';
import { languageMode, setLanguageMode, t, type LanguageMode, type MessageKey } from '../../stores/i18n';
import { setThemeMode, themeMode, type ThemeMode } from '../../stores/theme';
import { showToast } from '../../stores/toast';

export function SettingsView() {
  const [relays, setRelays] = createSignal<RelayEntry[]>([]);
  const [newRelayUrl, setNewRelayUrl] = createSignal('');
  const [savingRelays, setSavingRelays] = createSignal(false);

  const [provider, setProvider] = createSignal<UploadProvider>(() => uploadConfig().provider);
  const [blossomServer, setBlossomServer] = createSignal(() => uploadConfig().blossomServer);
  const [nip96Endpoint, setNip96Endpoint] = createSignal(() => uploadConfig().nip96Endpoint);

  const [newMuteWord, setNewMuteWord] = createSignal('');
  const [newMuteTag, setNewMuteTag] = createSignal('');
  const [muteVisibility, setMuteVisibility] = createSignal<MuteVisibility>('private');
  const [updatingMute, setUpdatingMute] = createSignal(false);
  const [refreshingMute, setRefreshingMute] = createSignal(false);

  async function handleRefreshMute() {
    if (refreshingMute()) return;
    setRefreshingMute(true);
    try {
      const latest = await refreshMuteList(undefined, true);
      if (latest.hasUndecryptedPrivateContent) {
        showToast(t('settings.muteDecryptFailed'), 'error');
      } else {
        showToast(
          t('settings.muteSynced', {
            users: latest.pubkeys.length,
            words: latest.words.length,
            tags: latest.hashtags.length,
          }),
          'success',
        );
      }
    } finally {
      setRefreshingMute(false);
    }
  }

  async function handleAddMuteWord() {
    if (!newMuteWord().trim() || updatingMute()) return;
    setUpdatingMute(true);
    try {
      await addMuteWord(newMuteWord(), muteVisibility());
      setNewMuteWord('');
    } catch (err) {
      showToast(err instanceof Error ? err.message : t('mute.addWordFailed'), 'error');
    } finally {
      setUpdatingMute(false);
    }
  }

  async function handleAddMuteTag() {
    if (!newMuteTag().trim() || updatingMute()) return;
    setUpdatingMute(true);
    try {
      await addMuteHashtag(newMuteTag(), muteVisibility());
      setNewMuteTag('');
    } catch (err) {
      showToast(err instanceof Error ? err.message : t('mute.addTagFailed'), 'error');
    } finally {
      setUpdatingMute(false);
    }
  }

  createEffect(
    () => {
      const pk = userPubkey();
      const own = pk ? relayLists[pk] : undefined;
      return toRelayEntries({
        read: own?.read ?? getOwnReadRelays(),
        write: own?.write ?? getOwnWriteRelays(),
      });
    },
    (entries) => {
      setRelays(entries);
    },
  );

  function addRelay() {
    const normalized = normalizeRelayUrl(newRelayUrl());
    if (!normalized) {
      showToast(t('settings.invalidRelayUrl'), 'error');
      return;
    }
    if (relays().some((r) => r.url === normalized)) {
      showToast(t('settings.relayAlreadyAdded'), 'info');
      return;
    }
    setRelays((prev) => [...prev, { url: normalized, read: true, write: true }]);
    setNewRelayUrl('');
  }

  function toggleRelay(idx: number, field: 'read' | 'write') {
    setRelays((prev) =>
      prev.map((item, i) => (i === idx ? { ...item, [field]: !item[field] } : item)),
    );
  }

  function removeRelay(idx: number) {
    setRelays((prev) => prev.filter((_, i) => i !== idx));
  }

  async function saveRelays() {
    setSavingRelays(true);
    try {
      await publishOwnRelayList(relays());
    } catch (err) {
      showToast(err instanceof Error ? err.message : t('settings.relayUpdateFailed'), 'error');
    } finally {
      setSavingRelays(false);
    }
  }

  async function saveUploadSettings(e: SubmitEvent) {
    e.preventDefault();
    await updateUploadConfig({
      provider: provider(),
      blossomServer: blossomServer().trim(),
      nip96Endpoint: nip96Endpoint().trim(),
    });
    showToast(t('settings.uploadSaved'), 'success');
  }

  async function handleLogout() {
    await logout();
    showToast(t('settings.loggedOut'), 'info');
  }

  const themeOptions: { value: ThemeMode; labelKey: MessageKey; icon: () => ReturnType<typeof Monitor> }[] =
    [
      { value: 'system', labelKey: 'settings.themeSystem', icon: () => <Monitor size={14} /> },
      { value: 'light', labelKey: 'settings.themeLight', icon: () => <Sun size={14} /> },
      { value: 'dark', labelKey: 'settings.themeDark', icon: () => <Moon size={14} /> },
    ];

  const languageOptions: { value: LanguageMode; labelKey: MessageKey }[] = [
    { value: 'system', labelKey: 'settings.langSystem' },
    { value: 'ja', labelKey: 'settings.langJa' },
    { value: 'en', labelKey: 'settings.langEn' },
  ];

  return (
    <div class="pb-24 max-w-xl mx-auto">
      <header class="sticky top-0 z-20 bg-white/85 dark:bg-black/85 backdrop-blur-md border-b border-zinc-200 dark:border-zinc-800/80 px-4 h-12 flex items-center safe-top">
        <span class="font-bold text-base">{t('settings.title')}</span>
      </header>

      <div class="p-4 flex flex-col gap-6">
        {/* Theme */}
        <section class="rounded-2xl bg-zinc-50 dark:bg-zinc-900/70 border border-zinc-200 dark:border-zinc-800 p-4">
          <h2 class="font-semibold text-sm mb-1">{t('settings.themeTitle')}</h2>
          <p class="text-xs text-zinc-500 dark:text-zinc-400 mb-3">
            {t('settings.themeDesc')}
          </p>
          <div class="grid grid-cols-3 gap-2 text-xs">
            <For each={themeOptions}>
              {(opt) => (
                <button
                  type="button"
                  onClick={() => setThemeMode(opt.value)}
                  class={`py-2 px-2 rounded-xl border font-medium flex items-center justify-center gap-1.5 transition ${
                    themeMode() === opt.value
                      ? 'border-violet-500 bg-violet-500/15 text-violet-700 dark:text-violet-200'
                      : 'border-zinc-200 dark:border-zinc-800 bg-white dark:bg-zinc-950 text-zinc-600 dark:text-zinc-400'
                  }`}
                >
                  {opt.icon()}
                  <span>{t(opt.labelKey)}</span>
                </button>
              )}
            </For>
          </div>
        </section>

        {/* Language */}
        <section class="rounded-2xl bg-zinc-50 dark:bg-zinc-900/70 border border-zinc-200 dark:border-zinc-800 p-4">
          <h2 class="font-semibold text-sm mb-1">{t('settings.langTitle')}</h2>
          <p class="text-xs text-zinc-500 dark:text-zinc-400 mb-3">
            {t('settings.langDesc')}
          </p>
          <div class="grid grid-cols-3 gap-2 text-xs">
            <For each={languageOptions}>
              {(opt) => (
                <button
                  type="button"
                  onClick={() => setLanguageMode(opt.value)}
                  class={`py-2 px-2 rounded-xl border font-medium flex items-center justify-center gap-1.5 transition ${
                    languageMode() === opt.value
                      ? 'border-violet-500 bg-violet-500/15 text-violet-700 dark:text-violet-200'
                      : 'border-zinc-200 dark:border-zinc-800 bg-white dark:bg-zinc-950 text-zinc-600 dark:text-zinc-400'
                  }`}
                >
                  <span>{t(opt.labelKey)}</span>
                </button>
              )}
            </For>
          </div>
        </section>

        {/* NIP-65 Relay List */}
        <section class="rounded-2xl bg-zinc-50 dark:bg-zinc-900/70 border border-zinc-200 dark:border-zinc-800 p-4">
          <div class="flex items-center justify-between mb-3">
            <div>
              <h2 class="font-semibold text-sm">{t('settings.relaysTitle')}</h2>
              <p class="text-xs text-zinc-500 dark:text-zinc-400">
                {t('settings.relaysDesc')}
              </p>
            </div>
          </div>

          <div class="flex flex-col gap-2 mb-3">
            <For each={relays()}>
              {(item, idx) => (
                <div class="flex items-center gap-2 rounded-xl bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-800 px-3 py-2 text-xs">
                  <span class="flex-1 truncate font-mono text-zinc-800 dark:text-zinc-200">
                    {item.url}
                  </span>
                  <button
                    type="button"
                    onClick={() => toggleRelay(idx(), 'read')}
                    class={`px-2 py-1 rounded-md font-medium ${
                      item.read
                        ? 'bg-sky-500/15 text-sky-700 dark:text-sky-300'
                        : 'bg-zinc-100 dark:bg-zinc-900 text-zinc-400 dark:text-zinc-500'
                    }`}
                  >
                    R
                  </button>
                  <button
                    type="button"
                    onClick={() => toggleRelay(idx(), 'write')}
                    class={`px-2 py-1 rounded-md font-medium ${
                      item.write
                        ? 'bg-emerald-500/15 text-emerald-700 dark:text-emerald-300'
                        : 'bg-zinc-100 dark:bg-zinc-900 text-zinc-400 dark:text-zinc-500'
                    }`}
                  >
                    W
                  </button>
                  <button
                    type="button"
                    onClick={() => removeRelay(idx())}
                    class="p-1 text-zinc-400 hover:text-rose-500"
                    aria-label={t('common.delete')}
                  >
                    <Trash2 size={14} />
                  </button>
                </div>
              )}
            </For>
          </div>

          <div class="flex gap-2 mb-3">
            <input
              type="url"
              value={newRelayUrl()}
              onInput={(e) => setNewRelayUrl(e.currentTarget.value)}
              placeholder="wss://relay.example.com"
              class="flex-1 rounded-xl bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-800 px-3 py-2 text-xs text-zinc-900 dark:text-zinc-100 placeholder:text-zinc-400 dark:placeholder:text-zinc-600 focus:outline-none focus:border-violet-500"
            />
            <button
              type="button"
              onClick={addRelay}
              class="px-3 py-2 rounded-xl bg-zinc-200 dark:bg-zinc-800 hover:bg-zinc-300 dark:hover:bg-zinc-700 text-xs font-medium flex items-center gap-1"
            >
              <Plus size={14} />
              <span>{t('common.add')}</span>
            </button>
          </div>

          <button
            type="button"
            disabled={savingRelays() || signer()?.method !== 'nip46'}
            onClick={saveRelays}
            class="w-full py-2.5 rounded-xl bg-violet-600 hover:bg-violet-500 disabled:opacity-40 text-white text-xs font-semibold flex items-center justify-center gap-1.5"
          >
            <Save size={14} />
            <span>{savingRelays() ? t('settings.relaySigning') : t('settings.relayPublish')}</span>
          </button>
        </section>

        {/* Image Upload Settings */}
        <form
          onSubmit={saveUploadSettings}
          class="rounded-2xl bg-zinc-50 dark:bg-zinc-900/70 border border-zinc-200 dark:border-zinc-800 p-4 flex flex-col gap-3"
        >
          <div>
            <h2 class="font-semibold text-sm">{t('settings.uploadTitle')}</h2>
            <p class="text-xs text-zinc-500 dark:text-zinc-400">
              {t('settings.uploadDesc')}
            </p>
          </div>

          <div class="grid grid-cols-2 gap-2 text-xs">
            <button
              type="button"
              onClick={() => setProvider('blossom')}
              class={`py-2 rounded-xl border font-medium ${
                provider() === 'blossom'
                  ? 'border-violet-500 bg-violet-500/15 text-violet-700 dark:text-violet-200'
                  : 'border-zinc-200 dark:border-zinc-800 bg-white dark:bg-zinc-950 text-zinc-600 dark:text-zinc-400'
              }`}
            >
              {t('settings.blossomRecommended')}
            </button>
            <button
              type="button"
              onClick={() => setProvider('nip96')}
              class={`py-2 rounded-xl border font-medium ${
                provider() === 'nip96'
                  ? 'border-violet-500 bg-violet-500/15 text-violet-700 dark:text-violet-200'
                  : 'border-zinc-200 dark:border-zinc-800 bg-white dark:bg-zinc-950 text-zinc-600 dark:text-zinc-400'
              }`}
            >
              NIP-96
            </button>
          </div>

          <Show when={provider() === 'blossom'}>
            <div>
              <label class="block text-xs text-zinc-500 dark:text-zinc-400 mb-1">
                {t('settings.blossomUrlLabel')}
              </label>
              <input
                type="url"
                value={blossomServer()}
                onInput={(e) => setBlossomServer(e.currentTarget.value)}
                placeholder={runtimeConfig().blossomServers[0]}
                class="w-full rounded-xl bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-800 px-3 py-2 text-xs text-zinc-900 dark:text-zinc-100 focus:outline-none focus:border-violet-500"
              />
            </div>
          </Show>

          <Show when={provider() === 'nip96'}>
            <div>
              <label class="block text-xs text-zinc-500 dark:text-zinc-400 mb-1">
                {t('settings.nip96UrlLabel')}
              </label>
              <input
                type="url"
                value={nip96Endpoint()}
                onInput={(e) => setNip96Endpoint(e.currentTarget.value)}
                placeholder={runtimeConfig().defaultNip96Url}
                class="w-full rounded-xl bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-800 px-3 py-2 text-xs text-zinc-900 dark:text-zinc-100 focus:outline-none focus:border-violet-500"
              />
            </div>
          </Show>

          <button
            type="submit"
            class="w-full py-2.5 rounded-xl bg-zinc-200 dark:bg-zinc-800 hover:bg-zinc-300 dark:hover:bg-zinc-700 text-xs font-semibold"
          >
            {t('settings.saveUpload')}
          </button>
        </form>

        {/* NIP-51 Public Mute List */}
        <section class="rounded-2xl bg-zinc-50 dark:bg-zinc-900/70 border border-zinc-200 dark:border-zinc-800 p-4 flex flex-col gap-4">
          <div class="flex items-center justify-between gap-2">
            <div class="flex items-center gap-2">
              <VolumeX size={16} class="text-zinc-500" />
              <div>
                <h2 class="font-semibold text-sm">{t('settings.muteTitle')}</h2>
                <p class="text-xs text-zinc-500 dark:text-zinc-400">
                  {t('settings.muteDesc')}
                </p>
              </div>
            </div>
            <button
              type="button"
              disabled={refreshingMute()}
              onClick={handleRefreshMute}
              class="p-1.5 rounded-full text-zinc-500 hover:text-zinc-900 dark:hover:text-zinc-100 hover:bg-zinc-200 dark:hover:bg-zinc-800 shrink-0"
              title={t('settings.refreshMuteTitle')}
              aria-label={t('settings.refreshMuteAria')}
            >
              <RefreshCw size={15} class={refreshingMute() ? 'animate-spin' : ''} />
            </button>
          </div>

          {/* Visibility selector for new mute entries */}
          <div>
            <span class="block text-xs font-medium text-zinc-500 mb-1.5">{t('settings.muteVisibilityLabel')}</span>
            <div class="grid grid-cols-2 gap-2 text-xs">
              <button
                type="button"
                onClick={() => setMuteVisibility('private')}
                class={`py-1.5 px-2 rounded-xl border font-medium flex items-center justify-center gap-1.5 transition ${
                  muteVisibility() === 'private'
                    ? 'border-violet-500 bg-violet-500/15 text-violet-700 dark:text-violet-200'
                    : 'border-zinc-200 dark:border-zinc-800 bg-white dark:bg-zinc-950 text-zinc-600 dark:text-zinc-400'
                }`}
              >
                <Lock size={13} />
                <span>{t('settings.mutePrivateOption')}</span>
              </button>
              <button
                type="button"
                onClick={() => setMuteVisibility('public')}
                class={`py-1.5 px-2 rounded-xl border font-medium flex items-center justify-center gap-1.5 transition ${
                  muteVisibility() === 'public'
                    ? 'border-violet-500 bg-violet-500/15 text-violet-700 dark:text-violet-200'
                    : 'border-zinc-200 dark:border-zinc-800 bg-white dark:bg-zinc-950 text-zinc-600 dark:text-zinc-400'
                }`}
              >
                <Globe size={13} />
                <span>{t('settings.mutePublicOption')}</span>
              </button>
            </div>
          </div>

          {/* Muted users */}
          <div>
            <h3 class="text-xs font-medium text-zinc-500 mb-1.5">
              {t('settings.mutedUsers', { count: muteList().pubkeys.length })}
            </h3>
            <Show
              when={muteList().pubkeys.length > 0}
              fallback={<p class="text-xs text-zinc-400">{t('common.none')}</p>}
            >
              <div class="flex flex-col gap-1.5">
                <For each={muteList().pubkeys}>
                  {(pk) => {
                    const vis = () => getMuteTagVisibility(muteList(), 'p', pk);
                    return (
                      <div class="flex items-center justify-between gap-2 rounded-xl bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-800 px-3 py-2 text-xs">
                        <div class="flex items-center gap-1.5 min-w-0">
                          <span
                            class="shrink-0 text-zinc-400"
                            title={vis() === 'public' ? t('settings.publicMute') : t('settings.privateMute')}
                          >
                            {vis() === 'public' ? <Globe size={12} /> : <Lock size={12} />}
                          </span>
                          <a
                            href={`/u/${nip19.npubEncode(pk)}`}
                            class="truncate font-medium text-zinc-800 dark:text-zinc-200 hover:underline"
                          >
                            {profiles[pk]?.display_name ||
                              profiles[pk]?.name ||
                              `${nip19.npubEncode(pk).slice(0, 18)}...`}
                          </a>
                        </div>
                        <button
                          type="button"
                          disabled={signer()?.method !== 'nip46'}
                          onClick={() => void toggleMutePubkey(pk)}
                          class="shrink-0 text-xs text-rose-600 dark:text-rose-400 hover:underline disabled:opacity-40"
                        >
                          {t('settings.unmuteShort')}
                        </button>
                      </div>
                    );
                  }}
                </For>
              </div>
            </Show>
          </div>

          {/* Muted words */}
          <div>
            <h3 class="text-xs font-medium text-zinc-500 mb-1.5">
              {t('settings.mutedWords', { count: muteList().words.length })}
            </h3>
            <div class="flex flex-wrap gap-1.5 mb-2">
              <For each={muteList().words}>
                {(w) => {
                  const vis = () => getMuteTagVisibility(muteList(), 'word', w);
                  return (
                    <span class="inline-flex items-center gap-1 px-2.5 py-1 rounded-full bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-800 text-xs">
                      <span
                        class="text-zinc-400"
                        title={vis() === 'public' ? t('settings.publicMute') : t('settings.privateMute')}
                      >
                        {vis() === 'public' ? <Globe size={11} /> : <Lock size={11} />}
                      </span>
                      <span>{w}</span>
                      <button
                        type="button"
                        disabled={signer()?.method !== 'nip46'}
                        onClick={() => void removeMuteWord(w)}
                        class="text-zinc-400 hover:text-rose-500"
                        aria-label={t('common.delete')}
                      >
                        ✕
                      </button>
                    </span>
                  );
                }}
              </For>
            </div>
            <div class="flex gap-2">
              <input
                type="text"
                value={newMuteWord()}
                onInput={(e) => setNewMuteWord(e.currentTarget.value)}
                placeholder={t('settings.muteWordPlaceholder')}
                class="flex-1 rounded-xl bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-800 px-3 py-2 text-xs text-zinc-900 dark:text-zinc-100 focus:outline-none focus:border-violet-500"
              />
              <button
                type="button"
                disabled={updatingMute() || signer()?.method !== 'nip46'}
                onClick={handleAddMuteWord}
                class="px-3 py-2 rounded-xl bg-zinc-200 dark:bg-zinc-800 hover:bg-zinc-300 dark:hover:bg-zinc-700 disabled:opacity-40 text-xs font-medium"
              >
                {t('common.add')}
              </button>
            </div>
          </div>

          {/* Muted hashtags */}
          <div>
            <h3 class="text-xs font-medium text-zinc-500 mb-1.5">
              {t('settings.mutedHashtags', { count: muteList().hashtags.length })}
            </h3>
            <div class="flex flex-wrap gap-1.5 mb-2">
              <For each={muteList().hashtags}>
                {(tag) => {
                  const vis = () => getMuteTagVisibility(muteList(), 't', tag);
                  return (
                    <span class="inline-flex items-center gap-1 px-2.5 py-1 rounded-full bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-800 text-xs">
                      <span
                        class="text-zinc-400"
                        title={vis() === 'public' ? t('settings.publicMute') : t('settings.privateMute')}
                      >
                        {vis() === 'public' ? <Globe size={11} /> : <Lock size={11} />}
                      </span>
                      <span>#{tag}</span>
                      <button
                        type="button"
                        disabled={signer()?.method !== 'nip46'}
                        onClick={() => void removeMuteHashtag(tag)}
                        class="text-zinc-400 hover:text-rose-500"
                        aria-label={t('common.delete')}
                      >
                        ✕
                      </button>
                    </span>
                  );
                }}
              </For>
            </div>
            <div class="flex gap-2">
              <input
                type="text"
                value={newMuteTag()}
                onInput={(e) => setNewMuteTag(e.currentTarget.value)}
                placeholder={t('settings.muteTagPlaceholder')}
                class="flex-1 rounded-xl bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-800 px-3 py-2 text-xs text-zinc-900 dark:text-zinc-100 focus:outline-none focus:border-violet-500"
              />
              <button
                type="button"
                disabled={updatingMute() || signer()?.method !== 'nip46'}
                onClick={handleAddMuteTag}
                class="px-3 py-2 rounded-xl bg-zinc-200 dark:bg-zinc-800 hover:bg-zinc-300 dark:hover:bg-zinc-700 disabled:opacity-40 text-xs font-medium"
              >
                {t('common.add')}
              </button>
            </div>
          </div>
        </section>

        {/* Account */}
        <section class="rounded-2xl bg-zinc-50 dark:bg-zinc-900/70 border border-zinc-200 dark:border-zinc-800 p-4">
          <button
            type="button"
            onClick={handleLogout}
            class="w-full py-2.5 rounded-xl bg-rose-50 hover:bg-rose-100 dark:bg-rose-950/60 dark:hover:bg-rose-900/60 border border-rose-200 dark:border-rose-800/50 text-rose-700 dark:text-rose-200 text-xs font-semibold flex items-center justify-center gap-1.5"
          >
            <LogOut size={14} />
            <span>{t('settings.logout')}</span>
          </button>
        </section>
      </div>
    </div>
  );
}
