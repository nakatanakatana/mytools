import { useNavigate, useParams } from '@solidjs/router';
import * as nip19 from 'nostr-tools/nip19';
import type { Event } from 'nostr-tools/pure';
import { For, Show, createEffect, createMemo, createSignal, onSettled } from 'solid-js';
import { Avatar } from '../../components/Avatar';
import {
  ArrowLeft,
  Copy,
  ExternalLink,
  Globe,
  Lock,
  RefreshCw,
  UserCheck,
  UserPlus,
  Volume2,
  VolumeX,
} from '../../components/Icons';
import { RichText } from '../../components/RichText';
import {
  extractExternalUrls,
  extractMentionedProfiles,
  extractYouTubeVideos,
  formatProxyProtocol,
} from '../../nostr/content';
import type { MuteVisibility } from '../../nostr/mute';
import {
  events,
  fetchUserFollowers,
  fetchUserFollowing,
  fetchUserNotes,
  following,
  followingTimelineIds,
  isFollowingPubkey,
  isPubkeyMuted,
  profiles,
  relayLists,
  signer,
  toggleFollowPubkey,
  toggleMutePubkey,
  userFollowers,
  userFollowing,
  userPubkey,
} from '../../stores/nostr';
import { t } from '../../stores/i18n';
import { getScrollState, saveScrollState, scheduleScrollRestore } from '../../stores/scroll';
import { showToast } from '../../stores/toast';
import { NoteCard } from '../timeline/NoteCard';
import { OgpCard } from '../timeline/OgpCard';
import { ProfilePreviewCard } from '../timeline/ProfilePreviewCard';
import { YouTubeCard } from '../timeline/YouTubeCard';

interface ProfileViewProps {
  onReply: (event: Event) => void;
}

function decodePubkeyParam(raw?: string): string | null {
  if (!raw) return null;
  const trimmed = raw.trim();
  if (/^[0-9a-f]{64}$/i.test(trimmed)) return trimmed.toLowerCase();
  try {
    const decoded = nip19.decode(trimmed);
    if (decoded.type === 'npub') return decoded.data;
    if (decoded.type === 'nprofile') return decoded.data.pubkey;
  } catch {
    // invalid param
  }
  return null;
}

export function ProfileView(props: ProfileViewProps) {
  const params = useParams<{ id?: string }>();
  const navigate = useNavigate();

  const targetPubkey = createMemo(() => {
    if (params.id) return decodePubkeyParam(params.id) ?? '';
    return userPubkey() ?? '';
  });

  const isOwnProfile = () => !params.id || targetPubkey() === userPubkey();
  const profile = () => profiles[targetPubkey()];
  const userRelayList = () => relayLists[targetPubkey()];

  const npub = createMemo(() => {
    const pk = targetPubkey();
    if (!pk) return '';
    try {
      return nip19.npubEncode(pk);
    } catch {
      return pk;
    }
  });

  const [fetchedNotes, setFetchedNotes] = createSignal<Event[]>([]);
  const [loadingNotes, setLoadingNotes] = createSignal(false);
  const [loadingFollowCounts, setLoadingFollowCounts] = createSignal(false);
  const [muting, setMuting] = createSignal(false);
  const [muteMenuOpen, setMuteMenuOpen] = createSignal(false);
  const [updatingFollow, setUpdatingFollow] = createSignal(false);

  const isFollowingTarget = () => !isOwnProfile() && isFollowingPubkey(targetPubkey());

  const followsMe = createMemo(() => {
    const myPk = userPubkey()?.toLowerCase();
    const pk = targetPubkey();
    if (!myPk || !pk || isOwnProfile()) return false;
    const theirFollowing = userFollowing[pk];
    if (!theirFollowing) return false;
    return theirFollowing.some((p) => p.toLowerCase() === myPk);
  });

  async function handleToggleFollow() {
    const pk = targetPubkey();
    if (!pk || updatingFollow()) return;
    setUpdatingFollow(true);
    try {
      await toggleFollowPubkey(pk);
    } catch (err) {
      showToast(err instanceof Error ? err.message : t('profile.followUpdateFailed'), 'error');
    } finally {
      setUpdatingFollow(false);
    }
  }

  const followingCount = createMemo<number | null>(() => {
    const pk = targetPubkey();
    if (!pk) return null;
    const cached = userFollowing[pk];
    if (cached !== undefined) return cached.length;
    if (isOwnProfile()) return following().length;
    return null;
  });

  const followerCount = createMemo<number | null>(() => {
    const pk = targetPubkey();
    if (!pk) return null;
    const cached = userFollowers[pk];
    if (cached !== undefined) return cached.length;
    return null;
  });

  let activePubkey = '';
  let lastScrollY = 0;
  let pendingRestoreY: number | null = null;
  let userScrolled = false;

  async function handleMuteAction(visibility: MuteVisibility = 'private') {
    const pk = targetPubkey();
    if (!pk || muting()) return;
    setMuteMenuOpen(false);
    setMuting(true);
    try {
      await toggleMutePubkey(pk, visibility);
    } catch (err) {
      showToast(err instanceof Error ? err.message : t('profile.muteUpdateFailed'), 'error');
    } finally {
      setMuting(false);
    }
  }

  async function loadNotes(pk: string, forceFollows = false) {
    if (!pk) return;
    setLoadingNotes(true);
    setLoadingFollowCounts(true);
    try {
      const [list] = await Promise.all([
        fetchUserNotes(pk),
        fetchUserFollowing(pk, forceFollows),
        fetchUserFollowers(pk, forceFollows),
      ]);
      setFetchedNotes(list);
      if (pendingRestoreY !== null && !userScrolled && activePubkey === pk) {
        const y = pendingRestoreY;
        pendingRestoreY = null;
        scheduleScrollRestore(y);
      }
    } finally {
      setLoadingNotes(false);
      setLoadingFollowCounts(false);
    }
  }

  onSettled(() => {
    const onScroll = () => {
      lastScrollY = window.scrollY;
      if (pendingRestoreY !== null && Math.abs(window.scrollY - pendingRestoreY) > 40) {
        userScrolled = true;
      }
    };
    window.addEventListener('scroll', onScroll, { passive: true });
    return () => {
      window.removeEventListener('scroll', onScroll);
      if (activePubkey) {
        saveScrollState(`profile:${activePubkey}`, { scrollY: lastScrollY });
      }
    };
  });

  createEffect(
    () => targetPubkey(),
    (pk) => {
      if (activePubkey && activePubkey !== pk) {
        saveScrollState(`profile:${activePubkey}`, { scrollY: lastScrollY });
      }
      activePubkey = pk;
      userScrolled = false;
      if (pk) {
        const saved = getScrollState(`profile:${pk}`);
        lastScrollY = saved?.scrollY ?? 0;
        pendingRestoreY = saved && saved.scrollY > 0 ? saved.scrollY : null;
        const cancelRestore = scheduleScrollRestore(lastScrollY);
        setFetchedNotes([]);
        void loadNotes(pk);
        return cancelRestore;
      }
    },
  );

  const displayNotes = createMemo(() => {
    const pk = targetPubkey();
    if (!pk) return [];
    const byId = new Map<string, Event>();
    for (const ev of fetchedNotes()) byId.set(ev.id, ev);
    if (isOwnProfile()) {
      for (const id of followingTimelineIds()) {
        const ev = events[id];
        if (ev && ev.pubkey === pk && (ev.kind === 1 || ev.kind === 6 || ev.kind === 16 || ev.kind === 1068)) {
          byId.set(ev.id, ev);
        }
      }
    }
    return Array.from(byId.values()).sort((a, b) => b.created_at - a.created_at);
  });

  const aboutText = () => profile()?.about ?? '';
  const aboutMentions = createMemo(() =>
    extractMentionedProfiles(aboutText()).filter((m) => m.pubkey !== targetPubkey()),
  );
  const aboutYouTube = createMemo(() => extractYouTubeVideos(aboutText()));
  const aboutUrls = createMemo(() =>
    extractExternalUrls(
      aboutText(),
      aboutYouTube().map((y) => y.url),
    ),
  );

  async function copyNpub() {
    if (!npub()) return;
    await navigator.clipboard.writeText(npub());
    showToast(t('profile.npubCopied'), 'success');
  }

  return (
    <div class="pb-20 max-w-xl mx-auto">
      <header class="sticky top-0 z-20 bg-white/85 dark:bg-black/85 backdrop-blur-md border-b border-zinc-200 dark:border-zinc-800/80 px-4 h-12 flex items-center justify-between safe-top">
        <div class="flex items-center gap-3 min-w-0">
          <Show when={!isOwnProfile()}>
            <button
              type="button"
              onClick={() => navigate(-1)}
              class="p-1.5 -ml-1.5 rounded-full hover:bg-zinc-100 dark:hover:bg-zinc-900 text-zinc-700 dark:text-zinc-300"
              aria-label={t('common.back')}
            >
              <ArrowLeft size={18} />
            </button>
          </Show>
          <span class="font-bold text-base truncate">
            {profile()?.display_name || profile()?.name || t('profile.title')}
          </span>
        </div>
        <button
          type="button"
          onClick={() => void loadNotes(targetPubkey(), true)}
          class="p-1.5 rounded-full text-zinc-500 dark:text-zinc-400 hover:text-zinc-900 dark:hover:text-zinc-100 hover:bg-zinc-100 dark:hover:bg-zinc-900"
          aria-label={t('common.refresh')}
        >
          <RefreshCw size={16} class={loadingNotes() ? 'animate-spin' : ''} />
        </button>
      </header>

      <Show
        when={targetPubkey()}
        fallback={
          <div class="py-16 text-center text-sm text-zinc-500">
            {t('profile.invalidUser')}
          </div>
        }
      >
        <div class="h-28 bg-gradient-to-r from-violet-100 via-zinc-100 to-zinc-200 dark:from-violet-950 dark:via-zinc-900 dark:to-zinc-950 overflow-hidden">
          <Show when={profile()?.banner}>
            <img src={profile()!.banner} alt="" class="w-full h-full object-cover" />
          </Show>
        </div>

        <div class="px-4 pb-4 border-b border-zinc-200 dark:border-zinc-800/80">
          <div class="-mt-8 mb-3 flex items-end justify-between">
            <div class="rounded-full ring-4 ring-white dark:ring-black">
              <Avatar pubkey={targetPubkey()} profile={profile()} size="lg" />
            </div>
            <Show when={isOwnProfile()}>
              <span class="text-xs px-2.5 py-1 rounded-full bg-zinc-100 dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 text-zinc-700 dark:text-zinc-300">
                {signer()?.method === 'nip46' ? t('profile.nip46Connected') : t('profile.readOnly')}
              </span>
            </Show>
            <Show when={!isOwnProfile() && signer()?.method !== 'nip46' && isFollowingTarget()}>
              <span class="text-xs px-2.5 py-1 rounded-full bg-zinc-100 dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 text-zinc-700 dark:text-zinc-300 inline-flex items-center gap-1">
                <UserCheck size={13} />
                <span>{t('profile.following')}</span>
              </span>
            </Show>
            <Show when={!isOwnProfile() && signer()?.method === 'nip46'}>
              <div class="flex items-center gap-2">
                <button
                  type="button"
                  disabled={updatingFollow()}
                  onClick={() => void handleToggleFollow()}
                  title={isFollowingTarget() ? t('profile.unfollow') : t('profile.follow')}
                  class={`text-xs px-3 py-1.5 rounded-full border font-medium flex items-center gap-1.5 transition disabled:opacity-50 ${
                    isFollowingTarget()
                      ? 'bg-zinc-100 dark:bg-zinc-900 border-zinc-200 dark:border-zinc-800 text-zinc-800 dark:text-zinc-200 hover:bg-rose-50 hover:border-rose-300 hover:text-rose-700 dark:hover:bg-rose-950/60 dark:hover:border-rose-800 dark:hover:text-rose-200'
                      : 'bg-violet-600 border-violet-600 text-white hover:bg-violet-500'
                  }`}
                >
                  {isFollowingTarget() ? <UserCheck size={14} /> : <UserPlus size={14} />}
                  <span>
                    {updatingFollow()
                      ? t('common.loading')
                      : isFollowingTarget()
                        ? t('profile.following')
                        : t('profile.follow')}
                  </span>
                </button>
                <div class="relative">
                  <button
                    type="button"
                    disabled={muting()}
                    onClick={() => {
                      if (isPubkeyMuted(targetPubkey())) {
                        void handleMuteAction();
                      } else {
                        setMuteMenuOpen((v) => !v);
                      }
                    }}
                    class={`text-xs px-3 py-1.5 rounded-full border font-medium flex items-center gap-1.5 transition disabled:opacity-50 ${
                      isPubkeyMuted(targetPubkey())
                        ? 'bg-rose-50 dark:bg-rose-950/60 border-rose-300 dark:border-rose-800 text-rose-700 dark:text-rose-200'
                        : 'bg-zinc-100 dark:bg-zinc-900 border-zinc-200 dark:border-zinc-800 text-zinc-700 dark:text-zinc-300 hover:bg-zinc-200 dark:hover:bg-zinc-800'
                    }`}
                  >
                    {isPubkeyMuted(targetPubkey()) ? <Volume2 size={14} /> : <VolumeX size={14} />}
                    <span>{isPubkeyMuted(targetPubkey()) ? t('profile.unmute') : t('profile.mute')}</span>
                  </button>
                  <Show when={muteMenuOpen()}>
                    <div class="absolute right-0 mt-1.5 w-48 rounded-xl bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-800 shadow-xl py-1 z-30 text-xs">
                      <button
                        type="button"
                        onClick={() => void handleMuteAction('private')}
                        class="w-full px-3 py-2 text-left hover:bg-zinc-100 dark:hover:bg-zinc-900 flex items-center gap-2 text-zinc-800 dark:text-zinc-200"
                      >
                        <Lock size={13} class="text-violet-500" />
                        <span>{t('profile.mutePrivate')}</span>
                      </button>
                      <button
                        type="button"
                        onClick={() => void handleMuteAction('public')}
                        class="w-full px-3 py-2 text-left hover:bg-zinc-100 dark:hover:bg-zinc-900 flex items-center gap-2 text-zinc-800 dark:text-zinc-200"
                      >
                        <Globe size={13} class="text-zinc-400" />
                        <span>{t('profile.mutePublic')}</span>
                      </button>
                    </div>
                  </Show>
                </div>
              </div>
            </Show>
          </div>

          <div class="flex items-center flex-wrap gap-2">
            <h2 class="text-lg font-bold text-zinc-900 dark:text-zinc-100">
              {profile()?.display_name || profile()?.name || `${targetPubkey().slice(0, 12)}...`}
            </h2>
            <Show when={followsMe()}>
              <span class="text-[11px] px-2 py-0.5 rounded-md bg-zinc-100 dark:bg-zinc-900 text-zinc-500 dark:text-zinc-400">
                {t('profile.followsYou')}
              </span>
            </Show>
            <Show when={profile()?.proxy}>
              {(proxy) => {
                const label = () => formatProxyProtocol(proxy().protocol);
                return (
                  <Show
                    when={proxy().url}
                    fallback={
                      <span
                        class="text-[11px] px-2 py-0.5 rounded-md bg-zinc-100 dark:bg-zinc-900 border border-zinc-200/80 dark:border-zinc-800 text-zinc-600 dark:text-zinc-400"
                        title={t('profile.bridgedFrom', { protocol: label() })}
                      >
                        {label()}
                      </span>
                    }
                  >
                    {(url) => (
                      <a
                        href={url()}
                        target="_blank"
                        rel="noopener noreferrer"
                        title={t('profile.bridgedFrom', { protocol: label() })}
                        class="inline-flex items-center gap-1 text-[11px] px-2 py-0.5 rounded-md bg-zinc-100 dark:bg-zinc-900 border border-zinc-200/80 dark:border-zinc-800 text-zinc-600 dark:text-zinc-400 hover:text-violet-600 dark:hover:text-violet-400 hover:border-violet-300 dark:hover:border-violet-700 transition"
                      >
                        <span>{label()}</span>
                        <ExternalLink size={11} />
                      </a>
                    )}
                  </Show>
                );
              }}
            </Show>
          </div>
          <Show when={profile()?.nip05}>
            <p class="text-xs text-violet-600 dark:text-violet-400">{profile()!.nip05}</p>
          </Show>

          <button
            type="button"
            onClick={copyNpub}
            class="mt-2 inline-flex items-center gap-1.5 text-xs text-zinc-600 dark:text-zinc-400 hover:text-zinc-900 dark:hover:text-zinc-200 bg-zinc-100 dark:bg-zinc-900 px-2.5 py-1 rounded-lg border border-zinc-200 dark:border-zinc-800"
          >
            <span class="font-mono">
              {npub().slice(0, 18)}...{npub().slice(-6)}
            </span>
            <Copy size={12} />
          </button>

          <Show when={aboutText()}>
            <RichText
              text={aboutText()}
              class="mt-3 text-sm text-zinc-700 dark:text-zinc-300 whitespace-pre-wrap break-words"
            />
            <For each={aboutMentions().slice(0, 3)}>
              {(m) => <ProfilePreviewCard profileRef={m} />}
            </For>
            <For each={aboutYouTube().slice(0, 1)}>
              {(yt) => <YouTubeCard video={yt} />}
            </For>
            <For each={aboutUrls().slice(0, 2)}>
              {(u) => <OgpCard url={u} />}
            </For>
          </Show>

          <div class="mt-3 flex flex-wrap gap-4 text-xs text-zinc-500 dark:text-zinc-400">
            <a
              href={`/u/${npub()}/following`}
              class="hover:underline"
            >
              <strong class="text-zinc-900 dark:text-zinc-100">
                {followingCount() !== null ? followingCount() : loadingFollowCounts() ? '...' : 0}
              </strong>{' '}
              {t('profile.following')}
            </a>
            <a
              href={`/u/${npub()}/followers`}
              class="hover:underline"
            >
              <strong class="text-zinc-900 dark:text-zinc-100">
                {followerCount() !== null ? followerCount() : loadingFollowCounts() ? '...' : 0}
              </strong>{' '}
              {t('profile.followers')}
            </a>
            <Show when={userRelayList()}>
              {(rl) => (
                <span>
                  NIP-65: Read {rl().read.length} / Write {rl().write.length}
                </span>
              )}
            </Show>
          </div>
        </div>

        <div>
          <For
            each={displayNotes()}
            fallback={
              <div class="py-12 text-center text-sm text-zinc-500">
                {loadingNotes() ? t('profile.loadingNotes') : t('profile.noNotes')}
              </div>
            }
          >
            {(note) => <NoteCard event={note} onReply={props.onReply} />}
          </For>
        </div>
      </Show>
    </div>
  );
}
