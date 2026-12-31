import * as nip19 from 'nostr-tools/nip19';
import type { Event } from 'nostr-tools/pure';
import { For, Show, createSignal, onSettled } from 'solid-js';
import { Avatar } from '../../components/Avatar';
import { Heart, MessageCircle, Repeat2 } from '../../components/Icons';
import { formatRelativeTime } from '../../nostr/content';
import {
  events,
  getGroupedNotifications,
  lastReadNotifAt,
  markNotificationsRead,
  profiles,
} from '../../stores/nostr';
import { t } from '../../stores/i18n';
import { getScrollState, saveScrollState, scheduleScrollRestore } from '../../stores/scroll';
import { nowSec } from '../../stores/clock';
import { NoteCard } from '../timeline/NoteCard';

interface NotificationsViewProps {
  onReply: (event: Event) => void;
}

export function NotificationsView(props: NotificationsViewProps) {
  const [filter, setFilter] = createSignal<'all' | 'replies' | 'reactions'>('all');
  const [prevReadAt, setPrevReadAt] = createSignal(0);

  onSettled(() => {
    setPrevReadAt(lastReadNotifAt());
    void markNotificationsRead();

    const saved = getScrollState('notifications');
    let lastScrollY = saved?.scrollY ?? 0;
    const cancelRestore = saved && saved.scrollY > 0 ? scheduleScrollRestore(saved.scrollY) : () => {};

    const onScroll = () => {
      lastScrollY = window.scrollY;
    };
    window.addEventListener('scroll', onScroll, { passive: true });
    return () => {
      cancelRestore();
      window.removeEventListener('scroll', onScroll);
      saveScrollState('notifications', { scrollY: lastScrollY });
    };
  });

  const groups = () => getGroupedNotifications(filter());

  return (
    <div class="pb-20">
      <header class="sticky top-0 z-20 bg-white/85 dark:bg-black/85 backdrop-blur-md border-b border-zinc-200 dark:border-zinc-800/80 safe-top">
        <div class="max-w-xl mx-auto">
          <div class="px-4 h-12 flex items-center justify-between">
            <span class="font-bold text-base">{t('notifications.title')}</span>
          </div>
          <div class="grid grid-cols-3 text-xs font-medium">
            <button
              type="button"
              onClick={() => setFilter('all')}
              class={`py-2.5 border-b-2 ${
                filter() === 'all' ? 'border-violet-500 text-zinc-900 dark:text-zinc-100' : 'border-transparent text-zinc-500'
              }`}
            >
              {t('notifications.tabAll')}
            </button>
            <button
              type="button"
              onClick={() => setFilter('replies')}
              class={`py-2.5 border-b-2 ${
                filter() === 'replies'
                  ? 'border-violet-500 text-zinc-900 dark:text-zinc-100'
                  : 'border-transparent text-zinc-500'
              }`}
            >
              {t('notifications.tabReplies')}
            </button>
            <button
              type="button"
              onClick={() => setFilter('reactions')}
              class={`py-2.5 border-b-2 ${
                filter() === 'reactions'
                  ? 'border-violet-500 text-zinc-900 dark:text-zinc-100'
                  : 'border-transparent text-zinc-500'
              }`}
            >
              {t('notifications.tabReactions')}
            </button>
          </div>
        </div>
      </header>

      <div class="max-w-xl mx-auto">
        <Show
          when={groups().length > 0}
          fallback={
            <div class="py-16 text-center text-sm text-zinc-500">
              {t('notifications.empty')}
            </div>
          }
        >
          <For each={groups()}>
            {(group) => {
              const isUnread = () => group.latestAt > prevReadAt();
              if (group.kind === 1) {
                return (
                  <div class={isUnread() ? 'bg-violet-50/70 dark:bg-violet-950/15' : ''}>
                    <NoteCard event={group.events[0]} onReply={props.onReply} />
                  </div>
                );
              }

              const firstActor = () => group.events[0].pubkey;
              const firstName = () =>
                profiles[firstActor()]?.display_name ||
                profiles[firstActor()]?.name ||
                `${firstActor().slice(0, 8)}...`;
              const targetNote = () => (group.targetEventId ? events[group.targetEventId] : undefined);

              return (
                <div
                  class={`border-b border-zinc-200 dark:border-zinc-800/80 px-4 py-3 flex gap-3 ${
                    isUnread() ? 'bg-violet-50/70 dark:bg-violet-950/15' : ''
                  }`}
                >
                  <div class="w-10 flex justify-end pt-1 shrink-0">
                    {group.kind === 7 ? (
                      <Heart size={20} class="text-rose-500" fill="currentColor" />
                    ) : group.kind === 6 ? (
                      <Repeat2 size={20} class="text-emerald-400" />
                    ) : (
                      <MessageCircle size={20} class="text-sky-400" />
                    )}
                  </div>
                  <div class="flex-1 min-w-0">
                    <div class="flex items-center gap-1.5 mb-1.5">
                      <For each={group.events.slice(0, 5)}>
                        {(ev) => (
                          <a href={`/u/${nip19.npubEncode(ev.pubkey)}`}>
                            <Avatar pubkey={ev.pubkey} profile={profiles[ev.pubkey]} size="sm" />
                          </a>
                        )}
                      </For>
                      <span class="ml-auto text-xs text-zinc-500">
                        {formatRelativeTime(group.latestAt, nowSec())}
                      </span>
                    </div>
                    <p class="text-sm text-zinc-800 dark:text-zinc-200">
                      <a href={`/u/${nip19.npubEncode(firstActor())}`} class="font-semibold hover:underline">
                        {firstName()}
                      </a>
                      <Show when={group.events.length > 1}>
                        <span>{t('notifications.andOthers', { count: group.events.length - 1 })}</span>
                      </Show>
                      <span>
                        {group.kind === 7 ? t('notifications.liked') : t('notifications.reposted')}
                      </span>
                    </p>
                    <Show when={targetNote()}>
                      {(note) => (
                        <a
                          href={`/e/${nip19.neventEncode({ id: note().id, author: note().pubkey })}`}
                          class="mt-1.5 block text-xs text-zinc-500 dark:text-zinc-400 hover:text-zinc-900 dark:hover:text-zinc-200 line-clamp-2 border-l-2 border-zinc-300 dark:border-zinc-700 pl-2"
                        >
                          {note().content}
                        </a>
                      )}
                    </Show>
                  </div>
                </div>
              );
            }}
          </For>
        </Show>
      </div>
    </div>
  );
}
