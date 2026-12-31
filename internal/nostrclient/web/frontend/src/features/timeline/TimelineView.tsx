import { useNavigate } from '@solidjs/router';
import * as nip19 from 'nostr-tools/nip19';
import type { Event } from 'nostr-tools/pure';
import { For, Show, createEffect, createMemo, createSignal, onSettled } from 'solid-js';
import { createWindowVirtualizer } from '../../components/createWindowVirtualizer';
import { ArrowUp, Globe, Loader2, RefreshCw } from '../../components/Icons';
import { normalizeRelayUrl } from '../../nostr/outbox/relayList';
import { resolveRepostEvent } from '../../nostr/repost';
import {
  activeOutboxRelays,
  events,
  flushPendingNewNotes,
  followingTimelineIds,
  getOwnReadRelays,
  globalTimelineIds,
  hasMoreFollowing,
  hasMoreGlobal,
  isEventHiddenByMute,
  loadOlderTimeline,
  loadingOlder,
  pendingNewIds,
  publishReaction,
  publishRepost,
  relayConnectionStatus,
  relayLists,
  subscribeFollowingTimeline,
  subscribeGlobalTimeline,
  timelineLoading,
  userPubkey,
} from '../../stores/nostr';
import { feedTab, isEditableTarget, setFeedTab } from '../../stores/ui';
import { t } from '../../stores/i18n';
import { getScrollState, saveScrollState, scheduleScrollRestore } from '../../stores/scroll';
import { NoteCard } from './NoteCard';

interface TimelineViewProps {
  onReply: (event: Event) => void;
  modalOpen?: () => boolean;
}

function resolveActionEvent(ev: Event): Event {
  return resolveRepostEvent(ev, (id) => events[id]) ?? ev;
}

export function TimelineView(props: TimelineViewProps) {
  const navigate = useNavigate();
  const initialTab = feedTab();
  const initialSaved = getScrollState(`timeline:${initialTab}`);
  const [focusedIndex, setFocusedIndex] = createSignal<number>(initialSaved?.focusedIndex ?? -1);
  let headerRef: HTMLElement | undefined;
  let listRef: HTMLDivElement | undefined;
  let activeTab = initialTab;
  let lastScrollY = initialSaved?.scrollY ?? 0;

  createEffect(
    () => ({ tab: feedTab(), globalLen: globalTimelineIds().length }),
    ({ tab, globalLen }) => {
      if (tab === 'global' && globalLen === 0) {
        subscribeGlobalTimeline();
      }
    },
  );

  const ids = () => {
    const raw = feedTab() === 'following' ? followingTimelineIds() : globalTimelineIds();
    return raw.filter((id) => {
      const ev = events[id];
      return ev ? !isEventHiddenByMute(ev) : true;
    });
  };
  const hasMore = () => (feedTab() === 'following' ? hasMoreFollowing() : hasMoreGlobal());

  const relaySummary = createMemo(() => {
    const pk = userPubkey();
    if (pk) void relayLists[pk];
    const outbox = activeOutboxRelays();
    const rawRelays =
      feedTab() === 'following' && outbox.length > 0 ? outbox : getOwnReadRelays();
    const urls = Array.from(
      new Set(
        rawRelays.map((u) => normalizeRelayUrl(u) ?? u).filter(Boolean),
      ),
    );
    const status = relayConnectionStatus();
    const items = urls.map((url) => ({
      url,
      connected: Boolean(status[url]),
    }));
    const connected = items.filter((item) => item.connected).length;
    return {
      label: feedTab() === 'following' ? 'Outbox' : 'Relays',
      connected,
      total: items.length,
      items,
    };
  });

  const relayTooltip = () => {
    const { connected, total, items } = relaySummary();
    return [
      t('timeline.relayTooltipHeader', { connected, total }),
      ...items.map((item) => `${item.connected ? '●' : '○'} ${item.url}`),
    ].join('\n');
  };

  const relayStatusDotClass = () => {
    const { connected, total } = relaySummary();
    if (total > 0 && connected === total) return 'bg-emerald-500';
    if (connected > 0) return 'bg-amber-500';
    return 'bg-rose-500';
  };

  const virtualizer = createWindowVirtualizer<string>({
    count: () => ids().length,
    estimateSize: () => 160,
    overscan: 6,
    scrollMargin: () => listRef?.offsetTop ?? 0,
    scrollPaddingStart: () => headerRef?.offsetHeight ?? 0,
    getItemKey: (index) => ids()[index] ?? String(index),
    initialOffset: initialSaved?.scrollY ?? 0,
    initialMeasurementsCache: initialSaved?.measurements,
  });

  createEffect(
    () => feedTab(),
    (tab) => {
      if (tab === activeTab) return;
      saveScrollState(`timeline:${activeTab}`, {
        scrollY: lastScrollY,
        measurements: virtualizer.takeSnapshot(),
        focusedIndex: focusedIndex(),
      });
      activeTab = tab;
      const saved = getScrollState(`timeline:${tab}`);
      setFocusedIndex(saved?.focusedIndex ?? -1);
      lastScrollY = saved?.scrollY ?? 0;
      const cancelRestore = scheduleScrollRestore(lastScrollY);
      return cancelRestore;
    },
  );

  function handleRefresh() {
    if (feedTab() === 'following') {
      void subscribeFollowingTimeline();
    } else {
      subscribeGlobalTimeline();
    }
  }

  function handleShowNew() {
    flushPendingNewNotes();
    setFocusedIndex(0);
    lastScrollY = 0;
    requestAnimationFrame(() => {
      virtualizer.scrollToIndex(0, { align: 'start' });
      window.scrollTo({ top: 0, behavior: 'auto' });
    });
  }

  onSettled(() => {
    const cancelInitialRestore =
      initialSaved && initialSaved.scrollY > 0
        ? scheduleScrollRestore(initialSaved.scrollY)
        : () => {};

    const onScroll = () => {
      lastScrollY = window.scrollY;
    };

    const onKeyDown = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey) return;
      if (e.altKey && e.key !== '.') return;
      if (isEditableTarget(e.target)) return;
      if (props.modalOpen?.()) return;

      const list = ids();

      if (e.key === 'j') {
        if (list.length === 0) return;
        e.preventDefault();
        const next = Math.min(list.length - 1, focusedIndex() + 1);
        setFocusedIndex(next);
        virtualizer.scrollToIndex(next, { align: 'start' });
        return;
      }

      if (e.key === 'k') {
        if (list.length === 0) return;
        e.preventDefault();
        const prev = focusedIndex() <= 0 ? 0 : focusedIndex() - 1;
        setFocusedIndex(prev);
        virtualizer.scrollToIndex(prev, { align: 'start' });
        return;
      }

      if (e.key === 'Escape') {
        if (focusedIndex() !== -1) {
          setFocusedIndex(-1);
        }
        return;
      }

      if (e.key === '.') {
        e.preventDefault();
        if (feedTab() === 'following' && pendingNewIds().length > 0) {
          handleShowNew();
        } else {
          handleRefresh();
          window.scrollTo({ top: 0, behavior: 'smooth' });
        }
        return;
      }

      const idx = focusedIndex();
      if (idx < 0 || idx >= list.length) return;
      const rawEv = events[list[idx]];
      if (!rawEv) return;
      const targetEv = resolveActionEvent(rawEv);

      if (e.key === 'Enter' || e.key === 'o') {
        e.preventDefault();
        const nevent = nip19.neventEncode({ id: targetEv.id, author: targetEv.pubkey });
        navigate(`/e/${nevent}`);
      } else if (e.key === 'l') {
        e.preventDefault();
        void publishReaction(targetEv);
      } else if (e.key === 't') {
        e.preventDefault();
        void publishRepost(targetEv);
      } else if (e.key === 'r') {
        e.preventDefault();
        props.onReply(targetEv);
      } else if (e.key === 'u') {
        e.preventDefault();
        navigate(`/u/${nip19.npubEncode(targetEv.pubkey)}`);
      }
    };

    window.addEventListener('scroll', onScroll, { passive: true });
    window.addEventListener('keydown', onKeyDown);
    return () => {
      cancelInitialRestore();
      window.removeEventListener('scroll', onScroll);
      window.removeEventListener('keydown', onKeyDown);
      saveScrollState(`timeline:${activeTab}`, {
        scrollY: lastScrollY,
        measurements: virtualizer.takeSnapshot(),
        focusedIndex: focusedIndex(),
      });
    };
  });

  return (
    <div class="pb-20">
      <header
        ref={headerRef}
        class="sticky top-0 z-20 bg-white/85 dark:bg-black/85 backdrop-blur-md border-b border-zinc-200 dark:border-zinc-800/80 safe-top"
      >
        <div class="max-w-xl mx-auto">
          <div class="flex items-center justify-between px-4 h-12">
            <span class="font-bold text-base tracking-tight">
              {feedTab() === 'following' ? t('timeline.home') : t('timeline.global')}
            </span>
            <div class="flex items-center gap-1.5">
              <Show when={relaySummary().total > 0}>
                <span
                  class="inline-flex items-center gap-1.5 text-[11px] px-2 py-0.5 rounded-full bg-zinc-100 dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 text-zinc-600 dark:text-zinc-300"
                  title={relayTooltip()}
                >
                  <span class={`w-1.5 h-1.5 rounded-full ${relayStatusDotClass()}`} aria-hidden="true" />
                  <span>
                    {relaySummary().label} {relaySummary().connected}/{relaySummary().total}
                  </span>
                </span>
              </Show>
              <button
                type="button"
                onClick={() => setFeedTab((prev) => (prev === 'following' ? 'global' : 'following'))}
                class={`p-1.5 rounded-full transition ${
                  feedTab() === 'global'
                    ? 'text-violet-600 dark:text-violet-400 bg-violet-500/15'
                    : 'text-zinc-500 hover:text-zinc-900 dark:hover:text-zinc-200 hover:bg-zinc-100 dark:hover:bg-zinc-900'
                }`}
                aria-label={
                  feedTab() === 'global'
                    ? t('timeline.backToFollowing')
                    : t('timeline.showGlobal')
                }
                title={
                  feedTab() === 'global'
                    ? t('timeline.backToFollowing')
                    : t('timeline.globalTitle')
                }
              >
                <Globe size={16} />
              </button>
              <button
                type="button"
                onClick={handleRefresh}
                class="p-1.5 rounded-full text-zinc-500 dark:text-zinc-400 hover:text-zinc-900 dark:hover:text-zinc-100 hover:bg-zinc-100 dark:hover:bg-zinc-900"
                aria-label={t('common.refresh')}
              >
                <RefreshCw size={16} class={timelineLoading() ? 'animate-spin' : ''} />
              </button>
            </div>
          </div>
        </div>
      </header>

      <Show when={feedTab() === 'following' && pendingNewIds().length > 0}>
        <div class="sticky top-14 z-20 h-0 overflow-visible flex justify-center pointer-events-none">
          <button
            type="button"
            onClick={handleShowNew}
            class="pointer-events-auto mt-2 h-fit px-4 py-1.5 rounded-full bg-violet-600 hover:bg-violet-500 text-white text-xs font-semibold shadow-lg flex items-center gap-1.5"
          >
            <ArrowUp size={14} />
            <span>{t('timeline.newNotes', { count: pendingNewIds().length })}</span>
          </button>
        </div>
      </Show>

      <div ref={listRef} class="max-w-xl mx-auto">
        <Show
          when={ids().length > 0}
          fallback={
            <div class="py-16 text-center text-sm text-zinc-500 px-6">
              {timelineLoading() ? t('timeline.loadingOutbox') : t('timeline.empty')}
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
                const ev = () => events[vItem().key] ?? events[ids()[vItem().index]];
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
                    <Show when={ev()}>
                      {(note) => (
                        <NoteCard
                          event={note()}
                          focused={focusedIndex() === vItem().index}
                          onReply={props.onReply}
                        />
                      )}
                    </Show>
                  </div>
                );
              }}
            </For>
          </div>

          <div class="px-4 py-6 flex justify-center">
            <Show
              when={hasMore()}
              fallback={
                <p class="text-xs text-zinc-500">{t('timeline.noMoreOlder')}</p>
              }
            >
              <button
                type="button"
                disabled={loadingOlder()}
                onClick={() => void loadOlderTimeline(feedTab())}
                class="w-full max-w-xs py-2.5 px-4 rounded-xl bg-zinc-100 hover:bg-zinc-200 dark:bg-zinc-900 dark:hover:bg-zinc-800 border border-zinc-200 dark:border-zinc-800 text-xs font-semibold text-zinc-700 dark:text-zinc-200 disabled:opacity-50 flex items-center justify-center gap-2 transition"
              >
                <Show when={loadingOlder()}>
                  <Loader2 size={14} class="animate-spin" />
                </Show>
                <span>{loadingOlder() ? t('common.loading') : t('timeline.loadOlder')}</span>
              </button>
            </Show>
          </div>
        </Show>
      </div>
    </div>
  );
}
