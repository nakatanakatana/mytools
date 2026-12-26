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
        showToast('非公開ミュートの復号に失敗しました（サイナーで復号権限を確認してください）', 'error');
      } else {
        showToast(
          `ミュートリストを同期しました (ユーザー ${latest.pubkeys.length} / ワード ${latest.words.length} / タグ ${latest.hashtags.length})`,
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
      showToast(err instanceof Error ? err.message : 'ミュートワードの追加に失敗しました', 'error');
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
      showToast(err instanceof Error ? err.message : 'ハッシュタグの追加に失敗しました', 'error');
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
      showToast('wss:// で始まる有効なリレー URL を入力してください', 'error');
      return;
    }
    if (relays().some((r) => r.url === normalized)) {
      showToast('すでに追加済みのリレーです', 'info');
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
      showToast(err instanceof Error ? err.message : 'リレー更新に失敗しました', 'error');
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
    showToast('画像アップロード設定を保存しました', 'success');
  }

  async function handleLogout() {
    await logout();
    showToast('ログアウトしました', 'info');
  }

  const themeOptions: { value: ThemeMode; label: string; icon: () => ReturnType<typeof Monitor> }[] =
    [
      { value: 'system', label: 'OS に合わせる', icon: () => <Monitor size={14} /> },
      { value: 'light', label: 'ライト', icon: () => <Sun size={14} /> },
      { value: 'dark', label: 'ダーク', icon: () => <Moon size={14} /> },
    ];

  return (
    <div class="pb-24 max-w-xl mx-auto">
      <header class="sticky top-0 z-20 bg-white/85 dark:bg-black/85 backdrop-blur-md border-b border-zinc-200 dark:border-zinc-800/80 px-4 h-12 flex items-center safe-top">
        <span class="font-bold text-base">設定</span>
      </header>

      <div class="p-4 flex flex-col gap-6">
        {/* Theme */}
        <section class="rounded-2xl bg-zinc-50 dark:bg-zinc-900/70 border border-zinc-200 dark:border-zinc-800 p-4">
          <h2 class="font-semibold text-sm mb-1">テーマ</h2>
          <p class="text-xs text-zinc-500 dark:text-zinc-400 mb-3">
            デフォルトでは OS のダーク/ライト設定に連動します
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
                  <span>{opt.label}</span>
                </button>
              )}
            </For>
          </div>
        </section>

        {/* NIP-65 Relay List */}
        <section class="rounded-2xl bg-zinc-50 dark:bg-zinc-900/70 border border-zinc-200 dark:border-zinc-800 p-4">
          <div class="flex items-center justify-between mb-3">
            <div>
              <h2 class="font-semibold text-sm">NIP-65 リレーリスト (kind:10002)</h2>
              <p class="text-xs text-zinc-500 dark:text-zinc-400">
                Outbox モデルの Read / Write リレーを設定します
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
                    aria-label="削除"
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
              <span>追加</span>
            </button>
          </div>

          <button
            type="button"
            disabled={savingRelays() || signer()?.method !== 'nip46'}
            onClick={saveRelays}
            class="w-full py-2.5 rounded-xl bg-violet-600 hover:bg-violet-500 disabled:opacity-40 text-white text-xs font-semibold flex items-center justify-center gap-1.5"
          >
            <Save size={14} />
            <span>{savingRelays() ? '署名・送信中...' : 'NIP-65 リレーリストを公開'}</span>
          </button>
        </section>

        {/* Image Upload Settings */}
        <form
          onSubmit={saveUploadSettings}
          class="rounded-2xl bg-zinc-50 dark:bg-zinc-900/70 border border-zinc-200 dark:border-zinc-800 p-4 flex flex-col gap-3"
        >
          <div>
            <h2 class="font-semibold text-sm">画像アップロード</h2>
            <p class="text-xs text-zinc-500 dark:text-zinc-400">
              Blossom (BUD-02) または NIP-96 サーバーを選択します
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
              Blossom (推奨)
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
                Blossom サーバー URL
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
                NIP-96 アップロード URL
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
            アップロード設定を保存
          </button>
        </form>

        {/* NIP-51 Public Mute List */}
        <section class="rounded-2xl bg-zinc-50 dark:bg-zinc-900/70 border border-zinc-200 dark:border-zinc-800 p-4 flex flex-col gap-4">
          <div class="flex items-center justify-between gap-2">
            <div class="flex items-center gap-2">
              <VolumeX size={16} class="text-zinc-500" />
              <div>
                <h2 class="font-semibold text-sm">ミュート設定 (NIP-51 kind:10000)</h2>
                <p class="text-xs text-zinc-500 dark:text-zinc-400">
                  Nostter 互換の暗号化ミュート（NIP-44 / NIP-04）と公開ミュートに対応
                </p>
              </div>
            </div>
            <button
              type="button"
              disabled={refreshingMute()}
              onClick={handleRefreshMute}
              class="p-1.5 rounded-full text-zinc-500 hover:text-zinc-900 dark:hover:text-zinc-100 hover:bg-zinc-200 dark:hover:bg-zinc-800 shrink-0"
              title="リレーからミュートリストを再取得"
              aria-label="ミュートリストを再取得"
            >
              <RefreshCw size={15} class={refreshingMute() ? 'animate-spin' : ''} />
            </button>
          </div>

          {/* Visibility selector for new mute entries */}
          <div>
            <span class="block text-xs font-medium text-zinc-500 mb-1.5">追加時の保存先</span>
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
                <span>非公開（暗号化・推奨）</span>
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
                <span>公開</span>
              </button>
            </div>
          </div>

          {/* Muted users */}
          <div>
            <h3 class="text-xs font-medium text-zinc-500 mb-1.5">
              ミュート中のユーザー ({muteList().pubkeys.length})
            </h3>
            <Show
              when={muteList().pubkeys.length > 0}
              fallback={<p class="text-xs text-zinc-400">なし</p>}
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
                            title={vis() === 'public' ? '公開ミュート' : '非公開ミュート'}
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
                          解除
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
              ミュートワード ({muteList().words.length})
            </h3>
            <div class="flex flex-wrap gap-1.5 mb-2">
              <For each={muteList().words}>
                {(w) => {
                  const vis = () => getMuteTagVisibility(muteList(), 'word', w);
                  return (
                    <span class="inline-flex items-center gap-1 px-2.5 py-1 rounded-full bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-800 text-xs">
                      <span
                        class="text-zinc-400"
                        title={vis() === 'public' ? '公開ミュート' : '非公開ミュート'}
                      >
                        {vis() === 'public' ? <Globe size={11} /> : <Lock size={11} />}
                      </span>
                      <span>{w}</span>
                      <button
                        type="button"
                        disabled={signer()?.method !== 'nip46'}
                        onClick={() => void removeMuteWord(w)}
                        class="text-zinc-400 hover:text-rose-500"
                        aria-label="削除"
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
                placeholder="NGワードを入力"
                class="flex-1 rounded-xl bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-800 px-3 py-2 text-xs text-zinc-900 dark:text-zinc-100 focus:outline-none focus:border-violet-500"
              />
              <button
                type="button"
                disabled={updatingMute() || signer()?.method !== 'nip46'}
                onClick={handleAddMuteWord}
                class="px-3 py-2 rounded-xl bg-zinc-200 dark:bg-zinc-800 hover:bg-zinc-300 dark:hover:bg-zinc-700 disabled:opacity-40 text-xs font-medium"
              >
                追加
              </button>
            </div>
          </div>

          {/* Muted hashtags */}
          <div>
            <h3 class="text-xs font-medium text-zinc-500 mb-1.5">
              ミュートハッシュタグ ({muteList().hashtags.length})
            </h3>
            <div class="flex flex-wrap gap-1.5 mb-2">
              <For each={muteList().hashtags}>
                {(tag) => {
                  const vis = () => getMuteTagVisibility(muteList(), 't', tag);
                  return (
                    <span class="inline-flex items-center gap-1 px-2.5 py-1 rounded-full bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-800 text-xs">
                      <span
                        class="text-zinc-400"
                        title={vis() === 'public' ? '公開ミュート' : '非公開ミュート'}
                      >
                        {vis() === 'public' ? <Globe size={11} /> : <Lock size={11} />}
                      </span>
                      <span>#{tag}</span>
                      <button
                        type="button"
                        disabled={signer()?.method !== 'nip46'}
                        onClick={() => void removeMuteHashtag(tag)}
                        class="text-zinc-400 hover:text-rose-500"
                        aria-label="削除"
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
                placeholder="#タグを入力"
                class="flex-1 rounded-xl bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-800 px-3 py-2 text-xs text-zinc-900 dark:text-zinc-100 focus:outline-none focus:border-violet-500"
              />
              <button
                type="button"
                disabled={updatingMute() || signer()?.method !== 'nip46'}
                onClick={handleAddMuteTag}
                class="px-3 py-2 rounded-xl bg-zinc-200 dark:bg-zinc-800 hover:bg-zinc-300 dark:hover:bg-zinc-700 disabled:opacity-40 text-xs font-medium"
              >
                追加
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
            <span>ログアウト</span>
          </button>
        </section>
      </div>
    </div>
  );
}
