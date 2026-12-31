import { useNavigate, useParams } from '@solidjs/router';
import * as nip19 from 'nostr-tools/nip19';
import { For, Show, createEffect, createMemo, createSignal } from 'solid-js';
import { Avatar } from '../../components/Avatar';
import { createWindowVirtualizer } from '../../components/createWindowVirtualizer';
import { ArrowLeft, RefreshCw } from '../../components/Icons';
import {
  fetchUserFollowers,
  fetchUserFollowing,
  following,
  profiles,
  requestProfile,
  userFollowers,
  userFollowing,
  userPubkey,
} from '../../stores/nostr';
import { t } from '../../stores/i18n';

interface FollowListViewProps {
  mode: 'following' | 'followers';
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

function FollowUserRow(props: { pubkey: string }) {
  createEffect(
    () => props.pubkey,
    (pk) => {
      if (pk) requestProfile(pk);
    },
  );

  const profile = () => profiles[props.pubkey];
  const href = createMemo(() => {
    try {
      return `/u/${nip19.npubEncode(props.pubkey)}`;
    } catch {
      return `/u/${props.pubkey}`;
    }
  });

  const displayName = () => {
    const p = profile();
    return p?.display_name || p?.name || `${props.pubkey.slice(0, 12)}...`;
  };

  const handle = () => {
    const p = profile();
    if (p?.nip05) return p.nip05;
    if (p?.name) return `@${p.name}`;
    return `${props.pubkey.slice(0, 12)}...`;
  };

  return (
    <a
      href={href()}
      class="flex items-start gap-3 px-4 py-3 border-b border-zinc-200 dark:border-zinc-800/80 hover:bg-zinc-50/80 dark:hover:bg-zinc-950/60 transition-colors"
    >
      <div class="shrink-0">
        <Avatar pubkey={props.pubkey} profile={profile()} />
      </div>
      <div class="min-w-0 flex-1">
        <div class="flex items-baseline gap-1.5 text-sm">
          <span class="font-semibold text-zinc-900 dark:text-zinc-100 truncate">
            {displayName()}
          </span>
          <span class="text-xs text-zinc-500 truncate">{handle()}</span>
        </div>
        <Show when={profile()?.about}>
          <p class="mt-0.5 text-xs text-zinc-600 dark:text-zinc-400 truncate">
            {profile()!.about}
          </p>
        </Show>
      </div>
    </a>
  );
}

export function FollowListView(props: FollowListViewProps) {
  const params = useParams<{ id: string }>();
  const navigate = useNavigate();
  let listRef: HTMLDivElement | undefined;

  const targetPubkey = createMemo(() => decodePubkeyParam(params.id) ?? '');
  const isOwn = () => targetPubkey() !== '' && targetPubkey() === userPubkey();

  const npub = createMemo(() => {
    const pk = targetPubkey();
    if (!pk) return '';
    try {
      return nip19.npubEncode(pk);
    } catch {
      return pk;
    }
  });

  const [loadingFollowing, setLoadingFollowing] = createSignal(false);
  const [loadingFollowers, setLoadingFollowers] = createSignal(false);

  async function loadLists(pk: string, force = false) {
    if (!pk) return;
    requestProfile(pk);
    setLoadingFollowing(true);
    setLoadingFollowers(true);
    await Promise.all([
      fetchUserFollowing(pk, force).finally(() => setLoadingFollowing(false)),
      fetchUserFollowers(pk, force).finally(() => setLoadingFollowers(false)),
    ]);
  }

  createEffect(
    () => targetPubkey(),
    (pk) => {
      if (pk) {
        if (typeof window !== 'undefined') window.scrollTo(0, 0);
        void loadLists(pk);
      }
    },
  );

  const followingList = createMemo(() => {
    const pk = targetPubkey();
    if (!pk) return [];
    const fetched = userFollowing[pk];
    if (fetched !== undefined) return fetched;
    return isOwn() ? following() : [];
  });

  const followersList = createMemo(() => {
    const pk = targetPubkey();
    if (!pk) return [];
    return userFollowers[pk] ?? [];
  });

  const activeList = () => (props.mode === 'following' ? followingList() : followersList());
  const isLoading = () => (props.mode === 'following' ? loadingFollowing() : loadingFollowers());

  const profile = () => profiles[targetPubkey()];
  const headerTitle = () =>
    profile()?.display_name ||
    profile()?.name ||
    (targetPubkey() ? `${targetPubkey().slice(0, 12)}...` : t('followList.userFallback'));

  const virtualizer = createWindowVirtualizer<string>({
    count: () => activeList().length,
    estimateSize: () => 68,
    overscan: 8,
    scrollMargin: () => listRef?.offsetTop ?? 0,
    getItemKey: (index) => activeList()[index] ?? String(index),
  });

  function switchTab(nextMode: 'following' | 'followers') {
    if (nextMode === props.mode || !npub()) return;
    navigate(`/u/${npub()}/${nextMode}`, { replace: true });
  }

  return (
    <div class="pb-20 max-w-xl mx-auto">
      <header class="sticky top-0 z-20 bg-white/85 dark:bg-black/85 backdrop-blur-md border-b border-zinc-200 dark:border-zinc-800/80 safe-top">
        <div class="px-4 h-12 flex items-center justify-between gap-3">
          <div class="flex items-center gap-3 min-w-0">
            <button
              type="button"
              onClick={() => navigate(-1)}
              class="p-1.5 -ml-1.5 rounded-full hover:bg-zinc-100 dark:hover:bg-zinc-900 text-zinc-700 dark:text-zinc-300"
              aria-label={t('common.back')}
            >
              <ArrowLeft size={18} />
            </button>
            <span class="font-bold text-base truncate">{headerTitle()}</span>
          </div>
          <button
            type="button"
            onClick={() => void loadLists(targetPubkey(), true)}
            class="p-1.5 rounded-full text-zinc-500 dark:text-zinc-400 hover:text-zinc-900 dark:hover:text-zinc-100 hover:bg-zinc-100 dark:hover:bg-zinc-900"
            aria-label={t('common.refresh')}
          >
            <RefreshCw size={16} class={isLoading() ? 'animate-spin' : ''} />
          </button>
        </div>

        <div class="grid grid-cols-2 text-xs font-medium">
          <button
            type="button"
            onClick={() => switchTab('following')}
            class={`py-2.5 border-b-2 transition ${
              props.mode === 'following'
                ? 'border-violet-500 text-zinc-900 dark:text-zinc-100'
                : 'border-transparent text-zinc-500 hover:text-zinc-700 dark:hover:text-zinc-300'
            }`}
          >
            {t('followList.followingTab', { count: followingList().length })}
          </button>
          <button
            type="button"
            onClick={() => switchTab('followers')}
            class={`py-2.5 border-b-2 transition ${
              props.mode === 'followers'
                ? 'border-violet-500 text-zinc-900 dark:text-zinc-100'
                : 'border-transparent text-zinc-500 hover:text-zinc-700 dark:hover:text-zinc-300'
            }`}
          >
            {t('followList.followersTab', { count: followersList().length })}
          </button>
        </div>
      </header>

      <Show
        when={targetPubkey()}
        fallback={
          <div class="py-16 text-center text-sm text-zinc-500">{t('profile.invalidUser')}</div>
        }
      >
        <div ref={listRef}>
          <Show
            when={activeList().length > 0}
            fallback={
              <div class="py-16 text-center text-sm text-zinc-500">
                {isLoading()
                  ? t('common.loading')
                  : props.mode === 'following'
                    ? t('followList.noFollowing')
                    : t('followList.noFollowers')}
              </div>
            }
          >
            <div
              style={{
                height: `${virtualizer.getTotalSize()}px`,
                width: '100%',
                position: 'relative',
              }}
            >
              <For each={virtualizer.getVirtualItems()} keyed={(vItem) => vItem.key}>
                {(vItem) => {
                  const pk = () => activeList()[vItem().index];
                  return (
                    <div
                      data-index={vItem().index}
                      ref={(el) => queueMicrotask(() => virtualizer.measureElement(el))}
                      style={{
                        position: 'absolute',
                        top: 0,
                        left: 0,
                        width: '100%',
                        transform: `translateY(${vItem().start - virtualizer.getScrollMargin()}px)`,
                      }}
                    >
                      <Show when={pk()}>{(pubkey) => <FollowUserRow pubkey={pubkey()} />}</Show>
                    </div>
                  );
                }}
              </For>
            </div>
          </Show>
        </div>
      </Show>
    </div>
  );
}
