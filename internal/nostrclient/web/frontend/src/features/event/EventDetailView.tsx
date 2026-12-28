import { useNavigate, useParams } from '@solidjs/router';
import * as nip19 from 'nostr-tools/nip19';
import type { Event } from 'nostr-tools/pure';
import { For, Show, createEffect, createMemo, createSignal } from 'solid-js';
import { Avatar } from '../../components/Avatar';
import { ArrowLeft, Code, Copy, ExternalLink, Heart, MessageCircle, RefreshCw, Repeat2 } from '../../components/Icons';
import {
  extractClientName,
  extractProxyInfo,
  formatFullDateTime,
  formatProxyProtocol,
} from '../../nostr/content';
import { getReplyTargetEventId } from '../../nostr/reply';
import { getTargetRelayHint } from '../../nostr/repost';
import {
  events,
  fetchEventReplies,
  isEventHiddenByMute,
  missingEvents,
  profiles,
  publishReaction,
  publishRepost,
  reactions,
  replyIds,
  requestEvent,
  requestProfile,
} from '../../stores/nostr';
import { t } from '../../stores/i18n';
import { showToast } from '../../stores/toast';
import { NoteCard } from '../timeline/NoteCard';
import { NoteContent } from '../timeline/NoteContent';
import { RawEventModal } from './RawEventModal';

interface EventDetailViewProps {
  onReply: (event: Event) => void;
}

function decodeEventParam(raw?: string): { id: string; relays: string[]; author?: string } | null {
  if (!raw) return null;
  const trimmed = raw.trim();
  if (/^[0-9a-f]{64}$/i.test(trimmed)) {
    return { id: trimmed.toLowerCase(), relays: [] };
  }
  try {
    const decoded = nip19.decode(trimmed);
    if (decoded.type === 'note') {
      return { id: decoded.data, relays: [] };
    }
    if (decoded.type === 'nevent') {
      return {
        id: decoded.data.id,
        relays: decoded.data.relays ?? [],
        author: decoded.data.author,
      };
    }
  } catch {
    // invalid event id
  }
  return null;
}

export function EventDetailView(props: EventDetailViewProps) {
  const params = useParams<{ id: string }>();
  const navigate = useNavigate();

  const decoded = createMemo(() => decodeEventParam(params.id));
  const event = () => {
    const d = decoded();
    return d ? events[d.id] : undefined;
  };
  const isMissing = () => {
    const d = decoded();
    return d ? Boolean(missingEvents[d.id]) && !events[d.id] : false;
  };

  const parentId = createMemo(() => {
    const ev = event();
    if (!ev) return undefined;
    return getReplyTargetEventId(ev);
  });
  const parentEvent = () => {
    const pid = parentId();
    return pid ? events[pid] : undefined;
  };

  const [replies, setReplies] = createSignal<Event[]>([]);
  const visibleReplies = createMemo(() => {
    const ev = event();
    const byId = new Map<string, Event>();
    if (ev) {
      for (const id of replyIds[ev.id] ?? []) {
        const cached = events[id];
        if (cached && cached.id !== ev.id) {
          byId.set(cached.id, cached);
        }
      }
    }
    for (const r of replies()) {
      if (!ev || r.id !== ev.id) {
        byId.set(r.id, r);
      }
    }
    return Array.from(byId.values())
      .filter((r) => !isEventHiddenByMute(r))
      .sort((a, b) => a.created_at - b.created_at);
  });
  const [loadingReplies, setLoadingReplies] = createSignal(false);
  const [rawEventOpen, setRawEventOpen] = createSignal(false);

  createEffect(
    () => decoded()?.id,
    (id) => {
      setRawEventOpen(false);
      if (id && typeof window !== 'undefined') {
        window.scrollTo(0, 0);
      }
    },
  );

  createEffect(
    () => {
      const d = decoded();
      return d
        ? {
            id: d.id,
            relays: d.relays,
            hasEvent: Boolean(events[d.id]),
            isMissing: Boolean(missingEvents[d.id]),
          }
        : null;
    },
    (state) => {
      if (!state) return;
      if (!state.hasEvent && !state.isMissing) {
        requestEvent(state.id, state.relays);
      }
    },
  );

  createEffect(
    () => {
      const ev = event();
      const d = decoded();
      const pid = parentId();
      return ev && d
        ? {
            ev,
            relays: d.relays,
            pid,
            hasParent: pid ? Boolean(events[pid]) : true,
          }
        : null;
    },
    (state) => {
      if (!state) return;
      requestProfile(state.ev.pubkey);

      if (state.pid && !state.hasParent) {
        requestEvent(state.pid, getTargetRelayHint(state.ev, state.pid));
      }

      for (const id of replyIds[state.ev.id] ?? []) {
        const cachedReply = events[id];
        if (cachedReply) requestProfile(cachedReply.pubkey);
      }

      setLoadingReplies(true);
      void fetchEventReplies(state.ev.id, state.ev.pubkey, state.relays)
        .then(setReplies)
        .finally(() => setLoadingReplies(false));
    },
  );

  const clientName = createMemo(() => {
    const ev = event();
    return ev ? extractClientName(ev) : undefined;
  });

  const proxyInfo = createMemo(() => {
    const ev = event();
    return ev ? extractProxyInfo(ev) : null;
  });

  const authorProfile = () => {
    const ev = event();
    return ev ? profiles[ev.pubkey] : undefined;
  };

  const authorHref = createMemo(() => {
    const ev = event();
    if (!ev) return '#';
    try {
      return `/u/${nip19.npubEncode(ev.pubkey)}`;
    } catch {
      return `/u/${ev.pubkey}`;
    }
  });

  const reaction = () => {
    const ev = event();
    if (!ev) return { likes: 0, likedByMe: false, reposts: 0, repostedByMe: false };
    return (
      reactions[ev.id] ?? {
        likes: 0,
        likedByMe: false,
        reposts: 0,
        repostedByMe: false,
      }
    );
  };

  async function copyNevent() {
    const ev = event();
    if (!ev) return;
    const nevent = nip19.neventEncode({ id: ev.id, author: ev.pubkey });
    await navigator.clipboard.writeText(nevent);
    showToast(t('event.neventCopied'), 'success');
  }

  return (
    <div class="pb-24 max-w-xl mx-auto">
      <header class="sticky top-0 z-20 bg-white/85 dark:bg-black/85 backdrop-blur-md border-b border-zinc-200 dark:border-zinc-800/80 px-4 h-12 flex items-center gap-3 safe-top">
        <button
          type="button"
          onClick={() => navigate(-1)}
          class="p-1.5 -ml-1.5 rounded-full hover:bg-zinc-100 dark:hover:bg-zinc-900 text-zinc-700 dark:text-zinc-300"
          aria-label={t('common.back')}
        >
          <ArrowLeft size={18} />
        </button>
        <span class="font-bold text-base">{t('event.title')}</span>
      </header>

      <Show
        when={decoded()}
        fallback={
          <div class="py-16 text-center text-sm text-zinc-500">{t('event.invalidId')}</div>
        }
      >
        {(d) => (
          <Show
            when={event()}
            fallback={
              <Show
                when={isMissing()}
                fallback={
                  <div class="p-4 animate-pulse space-y-3">
                    <div class="flex items-center gap-3">
                      <div class="w-10 h-10 rounded-full bg-zinc-200 dark:bg-zinc-800" />
                      <div class="space-y-1.5">
                        <div class="h-3.5 w-32 rounded bg-zinc-200 dark:bg-zinc-800" />
                        <div class="h-3 w-20 rounded bg-zinc-200/70 dark:bg-zinc-800/70" />
                      </div>
                    </div>
                    <div class="space-y-2 pt-2">
                      <div class="h-4 w-full rounded bg-zinc-200/80 dark:bg-zinc-800/80" />
                      <div class="h-4 w-5/6 rounded bg-zinc-200/60 dark:bg-zinc-800/60" />
                    </div>
                    <p class="text-xs text-zinc-500 pt-2">{t('event.fetching')}</p>
                  </div>
                }
              >
                <div class="py-16 px-6 text-center flex flex-col items-center gap-3">
                  <p class="text-sm text-zinc-500 dark:text-zinc-400">{t('event.notFound')}</p>
                  <button
                    type="button"
                    onClick={() => requestEvent(d().id, d().relays, true)}
                    class="inline-flex items-center gap-1.5 px-4 py-2 rounded-xl bg-zinc-100 dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 hover:bg-zinc-200 dark:hover:bg-zinc-800 text-xs font-medium text-zinc-800 dark:text-zinc-200"
                  >
                    <RefreshCw size={14} />
                    <span>{t('event.refetch')}</span>
                  </button>
                </div>
              </Show>
            }
          >
            {(ev) => (
              <div>
                <Show when={parentEvent()}>
                  {(parent) => (
                    <div class="opacity-85 border-l-2 border-violet-500/40 ml-4">
                      <NoteCard event={parent()} onReply={props.onReply} />
                    </div>
                  )}
                </Show>

                <article class="px-4 py-4 border-b border-zinc-200 dark:border-zinc-800">
                  <div class="flex items-center gap-3 mb-3">
                    <a href={authorHref()} class="shrink-0">
                      <Avatar pubkey={ev().pubkey} profile={authorProfile()} />
                    </a>
                    <div class="min-w-0 flex-1">
                      <a href={authorHref()} class="block font-bold text-sm text-zinc-900 dark:text-zinc-100 hover:underline truncate">
                        {authorProfile()?.display_name ||
                          authorProfile()?.name ||
                          `${ev().pubkey.slice(0, 12)}...`}
                      </a>
                      <span class="block text-xs text-zinc-500 truncate">
                        {authorProfile()?.nip05 ||
                          (authorProfile()?.name ? `@${authorProfile()!.name}` : ev().pubkey.slice(0, 12))}
                      </span>
                    </div>
                    <div class="flex items-center gap-1 shrink-0">
                      <button
                        type="button"
                        onClick={() => setRawEventOpen(true)}
                        class="p-2 rounded-full text-zinc-500 dark:text-zinc-400 hover:text-zinc-900 dark:hover:text-zinc-100 hover:bg-zinc-100 dark:hover:bg-zinc-900"
                        aria-label={t('event.showRawJson')}
                        title={t('event.showRawJson')}
                      >
                        <Code size={16} />
                      </button>
                      <button
                        type="button"
                        onClick={copyNevent}
                        class="p-2 rounded-full text-zinc-500 dark:text-zinc-400 hover:text-zinc-900 dark:hover:text-zinc-100 hover:bg-zinc-100 dark:hover:bg-zinc-900"
                        aria-label={t('event.copyNevent')}
                        title={t('event.copyNevent')}
                      >
                        <Copy size={16} />
                      </button>
                    </div>
                  </div>

                  <NoteContent event={ev()} size="large" />

                  <div class="mt-4 pt-3 border-t border-zinc-200 dark:border-zinc-800/80 text-xs text-zinc-500 flex items-center flex-wrap gap-x-2 gap-y-1">
                    <span>{formatFullDateTime(ev().created_at)}</span>
                    <Show when={clientName()}>
                      {(client) => <span>· via {client()}</span>}
                    </Show>
                    <Show when={proxyInfo()}>
                      {(proxy) => {
                        const label = () => formatProxyProtocol(proxy().protocol);
                        return (
                          <Show
                            when={proxy().url}
                            fallback={<span>· {t('note.bridgedFrom', { protocol: label() })}</span>}
                          >
                            {(url) => (
                              <a
                                href={url()}
                                target="_blank"
                                rel="noopener noreferrer"
                                title={t('note.openOriginalPost', { protocol: label() })}
                                class="inline-flex items-center gap-1 text-violet-600 dark:text-violet-400 hover:underline"
                              >
                                <span>· {t('note.bridgedFrom', { protocol: label() })}</span>
                                <ExternalLink size={11} />
                              </a>
                            )}
                          </Show>
                        );
                      }}
                    </Show>
                  </div>

                  <div class="mt-3 pt-3 border-t border-zinc-200 dark:border-zinc-800/80 flex items-center justify-around text-zinc-500 dark:text-zinc-400">
                    <button
                      type="button"
                      onClick={() => props.onReply(ev())}
                      class="flex items-center gap-1.5 py-1 px-3 hover:text-sky-400 transition"
                    >
                      <MessageCircle size={19} />
                      <Show when={visibleReplies().length > 0}>
                        <span class="text-xs">{visibleReplies().length}</span>
                      </Show>
                    </button>

                    <button
                      type="button"
                      onClick={() => void publishRepost(ev())}
                      class={`flex items-center gap-1.5 py-1 px-3 transition ${
                        reaction().repostedByMe ? 'text-emerald-500 dark:text-emerald-400' : 'hover:text-emerald-500 dark:hover:text-emerald-400'
                      }`}
                      aria-label={reaction().repostedByMe ? t('note.undoRepost') : t('note.repost')}
                      title={reaction().repostedByMe ? t('note.undoRepost') : t('note.repost')}
                    >
                      <Repeat2 size={19} />
                      <Show when={reaction().reposts > 0}>
                        <span class="text-xs">{reaction().reposts}</span>
                      </Show>
                    </button>

                    <button
                      type="button"
                      onClick={() => void publishReaction(ev())}
                      class={`flex items-center gap-1.5 py-1 px-3 transition ${
                        reaction().likedByMe ? 'text-rose-500' : 'hover:text-rose-400'
                      }`}
                      aria-label={reaction().likedByMe ? t('note.unlike') : t('note.like')}
                      title={reaction().likedByMe ? t('note.unlike') : t('note.like')}
                    >
                      <Heart size={19} fill={reaction().likedByMe ? 'currentColor' : 'none'} />
                      <Show when={reaction().likes > 0}>
                        <span class="text-xs">{reaction().likes}</span>
                      </Show>
                    </button>
                  </div>
                </article>

                <section>
                  <div class="px-4 py-2.5 text-xs font-semibold text-zinc-500 border-b border-zinc-200 dark:border-zinc-800/60">
                    {t('event.repliesHeader', { count: visibleReplies().length })}
                  </div>
                  <For
                    each={visibleReplies()}
                    fallback={
                      <div class="py-10 text-center text-xs text-zinc-500">
                        {loadingReplies() ? t('event.loadingReplies') : t('event.noReplies')}
                      </div>
                    }
                  >
                    {(reply) => <NoteCard event={reply} onReply={props.onReply} hideReplyContext />}
                  </For>
                </section>
                <RawEventModal
                  event={rawEventOpen() ? ev() : null}
                  onClose={() => setRawEventOpen(false)}
                />
              </div>
            )}
          </Show>
        )}
      </Show>
    </div>
  );
}
