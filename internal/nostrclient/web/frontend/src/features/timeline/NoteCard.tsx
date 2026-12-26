import * as nip19 from 'nostr-tools/nip19';
import type { Event } from 'nostr-tools/pure';
import { Show, createMemo } from 'solid-js';
import { Avatar } from '../../components/Avatar';
import { Heart, MessageCircle, Repeat2 } from '../../components/Icons';
import { formatRelativeTime } from '../../nostr/content';
import {
  getTargetEventId,
  getTargetRelayHint,
  isRepostEvent,
  resolveRepostEvent,
} from '../../nostr/repost';
import {
  events,
  profiles,
  publishReaction,
  publishRepost,
  reactions,
  requestEvent,
  requestProfile,
} from '../../stores/nostr';
import { NoteContent } from './NoteContent';

interface NoteCardProps {
  event: Event;
  focused?: boolean;
  onReply?: (event: Event) => void;
}

export function NoteCard(props: NoteCardProps) {
  const isRepost = () => isRepostEvent(props.event);

  const resolvedRepost = createMemo<Event | null>(() => {
    if (!isRepost()) return null;
    const found = resolveRepostEvent(props.event, (id) => events[id]);
    if (found) {
      requestProfile(found.pubkey);
      return found;
    }
    const tid = getTargetEventId(props.event);
    if (tid) {
      requestEvent(tid, getTargetRelayHint(props.event, tid));
    }
    return null;
  });

  const displayEvent = createMemo<Event>(() => {
    if (isRepost()) {
      return resolvedRepost() ?? props.event;
    }
    return props.event;
  });

  const isLoadingRepost = () => isRepost() && resolvedRepost() === null;
  const reposterProfile = () => profiles[props.event.pubkey];
  const authorProfile = () => profiles[displayEvent().pubkey];

  const reposterHref = createMemo(() => {
    try {
      return `/u/${nip19.npubEncode(props.event.pubkey)}`;
    } catch {
      return `/u/${props.event.pubkey}`;
    }
  });

  const authorHref = createMemo(() => {
    try {
      return `/u/${nip19.npubEncode(displayEvent().pubkey)}`;
    } catch {
      return `/u/${displayEvent().pubkey}`;
    }
  });

  const noteHref = createMemo(() => {
    try {
      return `/e/${nip19.neventEncode({ id: displayEvent().id, author: displayEvent().pubkey })}`;
    } catch {
      return `/e/${displayEvent().id}`;
    }
  });

  const authorName = () => {
    const p = authorProfile();
    return p?.display_name || p?.name || `${displayEvent().pubkey.slice(0, 8)}...`;
  };

  const authorHandle = () => {
    const p = authorProfile();
    if (p?.nip05) return p.nip05;
    if (p?.name) return `@${p.name}`;
    return `${displayEvent().pubkey.slice(0, 8)}`;
  };

  const reaction = () =>
    reactions[displayEvent().id] ?? {
      likes: 0,
      likedByMe: false,
      reposts: 0,
      repostedByMe: false,
    };

  return (
    <article
      class={`border-b border-zinc-200 dark:border-zinc-800/80 px-4 py-3 transition-colors ${
        props.focused
          ? 'bg-violet-50/70 dark:bg-violet-950/25 ring-2 ring-inset ring-violet-500/70'
          : 'hover:bg-zinc-50/80 dark:hover:bg-zinc-950/60'
      }`}
    >
      <Show when={isRepost()}>
        <div class="flex items-center gap-1.5 text-xs text-zinc-500 dark:text-zinc-400 mb-1.5 ml-8">
          <Repeat2 size={13} class="text-emerald-600 dark:text-emerald-400" />
          <a href={reposterHref()} class="hover:underline">
            {reposterProfile()?.display_name ||
              reposterProfile()?.name ||
              props.event.pubkey.slice(0, 8)}{' '}
            がリポスト
          </a>
        </div>
      </Show>

      <Show
        when={!isLoadingRepost()}
        fallback={
          <div class="ml-8 py-2 text-xs text-zinc-500 animate-pulse">
            リポスト元の投稿を読み込み中...
          </div>
        }
      >
        <div class="flex gap-3">
          <a href={authorHref()} class="shrink-0">
            <Avatar pubkey={displayEvent().pubkey} profile={authorProfile()} />
          </a>
          <div class="flex-1 min-w-0">
            <div class="flex items-baseline gap-1.5 text-sm">
              <a href={authorHref()} class="font-semibold text-zinc-900 dark:text-zinc-100 truncate hover:underline">
                {authorName()}
              </a>
              <span class="text-zinc-500 text-xs truncate">{authorHandle()}</span>
              <span class="text-zinc-400 dark:text-zinc-600 text-xs">·</span>
              <a
                href={noteHref()}
                class="text-zinc-500 hover:text-zinc-700 dark:hover:text-zinc-300 hover:underline text-xs shrink-0"
                title="投稿を開く"
              >
                {formatRelativeTime(displayEvent().created_at)}
              </a>
            </div>

            <NoteContent event={displayEvent()} />

            <div class="mt-2.5 flex items-center justify-between max-w-xs text-zinc-500">
              <button
                type="button"
                onClick={() => props.onReply?.(displayEvent())}
                class="flex items-center gap-1.5 py-1 pr-3 hover:text-sky-400 transition"
                aria-label="返信"
              >
                <MessageCircle size={17} />
              </button>

              <button
                type="button"
                onClick={() => void publishRepost(displayEvent())}
                class={`flex items-center gap-1.5 py-1 px-2 transition ${
                  reaction().repostedByMe ? 'text-emerald-500 dark:text-emerald-400' : 'hover:text-emerald-500 dark:hover:text-emerald-400'
                }`}
                aria-label={reaction().repostedByMe ? 'リポストを取り消す' : 'リポスト'}
                title={reaction().repostedByMe ? 'リポストを取り消す' : 'リポスト'}
              >
                <Repeat2 size={17} />
                <Show when={reaction().reposts > 0}>
                  <span class="text-xs">{reaction().reposts}</span>
                </Show>
              </button>

              <button
                type="button"
                onClick={() => void publishReaction(displayEvent())}
                class={`flex items-center gap-1.5 py-1 px-2 transition ${
                  reaction().likedByMe ? 'text-rose-500' : 'hover:text-rose-400'
                }`}
                aria-label={reaction().likedByMe ? 'いいねを取り消す' : 'いいね'}
                title={reaction().likedByMe ? 'いいねを取り消す' : 'いいね'}
              >
                <Heart size={17} fill={reaction().likedByMe ? 'currentColor' : 'none'} />
                <Show when={reaction().likes > 0}>
                  <span class="text-xs">{reaction().likes}</span>
                </Show>
              </button>
            </div>
          </div>
        </div>
      </Show>
    </article>
  );
}
