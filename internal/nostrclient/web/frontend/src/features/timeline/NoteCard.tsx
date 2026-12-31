import * as nip19 from 'nostr-tools/nip19';
import type { Event } from 'nostr-tools/pure';
import { Show, createEffect, createMemo } from 'solid-js';
import { Avatar } from '../../components/Avatar';
import { CornerUpLeft, ExternalLink, Heart, MessageCircle, Repeat2 } from '../../components/Icons';
import { extractProxyInfo, formatProxyProtocol, formatRelativeTime } from '../../nostr/content';
import { getReplyTargetInfo } from '../../nostr/reply';
import {
  getTargetEventId,
  getTargetRelayHint,
  isRepostEvent,
  resolveRepostEvent,
} from '../../nostr/repost';
import {
  events,
  isEventHiddenByMute,
  profiles,
  publishReaction,
  publishRepost,
  reactions,
  replyIds,
  requestEvent,
  requestEventReplies,
  requestProfile,
} from '../../stores/nostr';
import { t } from '../../stores/i18n';
import { nowSec } from '../../stores/clock';
import { NoteContent } from './NoteContent';

interface NoteCardProps {
  event: Event;
  focused?: boolean;
  hideReplyContext?: boolean;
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

  createEffect(
    () => {
      if (isLoadingRepost()) return null;
      const ev = displayEvent();
      return ev.kind === 1 || ev.kind === 1068 ? { id: ev.id, pubkey: ev.pubkey } : null;
    },
    (target) => {
      if (target) {
        requestEventReplies(target.id, target.pubkey);
      }
    },
  );

  const replyCount = createMemo(() => {
    const ids = replyIds[displayEvent().id];
    if (!ids || ids.length === 0) return 0;
    let count = 0;
    for (const id of ids) {
      const ev = events[id];
      if (!ev || !isEventHiddenByMute(ev)) count++;
    }
    return count;
  });

  const replyTarget = createMemo(() => {
    if (props.hideReplyContext || isLoadingRepost()) return undefined;
    return getReplyTargetInfo(displayEvent());
  });

  const replyTargetPubkey = () => {
    const target = replyTarget();
    if (!target) return undefined;
    return events[target.eventId]?.pubkey ?? target.authorPubkey;
  };

  createEffect(
    () => replyTargetPubkey(),
    (pk) => {
      if (pk) requestProfile(pk);
    },
  );

  const replyTargetHref = createMemo(() => {
    const target = replyTarget();
    if (!target) return '#';
    try {
      return `/e/${nip19.neventEncode({
        id: target.eventId,
        author: replyTargetPubkey(),
        relays: target.relayHint ? [target.relayHint] : undefined,
      })}`;
    } catch {
      return `/e/${target.eventId}`;
    }
  });

  const replyTargetLabel = () => {
    const pk = replyTargetPubkey();
    if (!pk) return t('note.replyToOriginal');
    const p = profiles[pk];
    const name = p?.display_name || p?.name || `${pk.slice(0, 8)}...`;
    return t('note.replyToUser', { name });
  };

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

  const proxyInfo = createMemo(() => extractProxyInfo(displayEvent()));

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
            {t('note.reposted')}
          </a>
        </div>
      </Show>

      <Show
        when={!isLoadingRepost()}
        fallback={
          <div class="ml-8 py-2 text-xs text-zinc-500 animate-pulse">
            {t('note.loadingRepost')}
          </div>
        }
      >
        <Show when={replyTarget()}>
          <div class="flex items-center gap-1.5 text-xs text-zinc-500 dark:text-zinc-400 mb-1.5 ml-8 min-w-0">
            <CornerUpLeft size={13} class="shrink-0 text-sky-500 dark:text-sky-400" />
            <a href={replyTargetHref()} class="hover:underline truncate">
              {replyTargetLabel()}
            </a>
          </div>
        </Show>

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
                title={t('note.openPost')}
              >
                {formatRelativeTime(displayEvent().created_at, nowSec())}
              </a>
              <Show when={proxyInfo()}>
                {(proxy) => {
                  const label = () => formatProxyProtocol(proxy().protocol);
                  return (
                    <Show
                      when={proxy().url}
                      fallback={
                        <span
                          class="shrink-0 inline-flex items-center px-1.5 py-0.5 rounded bg-zinc-100 dark:bg-zinc-900 border border-zinc-200/80 dark:border-zinc-800 text-[10px] leading-none text-zinc-500 dark:text-zinc-400"
                          title={t('note.bridgedFrom', { protocol: label() })}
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
                          onClick={(e) => e.stopPropagation()}
                          title={t('note.openOriginalPost', { protocol: label() })}
                          class="shrink-0 inline-flex items-center gap-0.5 px-1.5 py-0.5 rounded bg-zinc-100 dark:bg-zinc-900 border border-zinc-200/80 dark:border-zinc-800 text-[10px] leading-none text-zinc-600 dark:text-zinc-400 hover:text-violet-600 dark:hover:text-violet-400 hover:border-violet-300 dark:hover:border-violet-700 transition"
                        >
                          <span>{label()}</span>
                          <ExternalLink size={10} />
                        </a>
                      )}
                    </Show>
                  );
                }}
              </Show>
            </div>

            <NoteContent event={displayEvent()} />

            <div class="mt-2.5 flex items-center justify-between max-w-xs text-zinc-500">
              <button
                type="button"
                onClick={() => props.onReply?.(displayEvent())}
                class="flex items-center gap-1.5 py-1 pr-3 hover:text-sky-400 transition"
                aria-label={t('note.reply')}
              >
                <MessageCircle size={17} />
                <Show when={replyCount() > 0}>
                  <span class="text-xs">{replyCount()}</span>
                </Show>
              </button>

              <button
                type="button"
                onClick={() => void publishRepost(displayEvent())}
                class={`flex items-center gap-1.5 py-1 px-2 transition ${
                  reaction().repostedByMe ? 'text-emerald-500 dark:text-emerald-400' : 'hover:text-emerald-500 dark:hover:text-emerald-400'
                }`}
                aria-label={reaction().repostedByMe ? t('note.undoRepost') : t('note.repost')}
                title={reaction().repostedByMe ? t('note.undoRepost') : t('note.repost')}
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
                aria-label={reaction().likedByMe ? t('note.unlike') : t('note.like')}
                title={reaction().likedByMe ? t('note.unlike') : t('note.like')}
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
