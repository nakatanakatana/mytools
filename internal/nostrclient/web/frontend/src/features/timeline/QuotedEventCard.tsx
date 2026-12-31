import * as nip19 from 'nostr-tools/nip19';
import { Show, createEffect, createMemo } from 'solid-js';
import { Avatar } from '../../components/Avatar';
import { RefreshCw } from '../../components/Icons';
import { RichText } from '../../components/RichText';
import {
  extractCustomEmojis,
  extractMediaImages,
  extractMediaVideos,
  formatRelativeTime,
  stripImageUrlsFromText,
  type QuotedEventRef,
} from '../../nostr/content';
import {
  events,
  missingEvents,
  profiles,
  requestEvent,
  requestProfile,
} from '../../stores/nostr';
import { t } from '../../stores/i18n';
import { nowSec } from '../../stores/clock';

interface QuotedEventCardProps {
  quote: QuotedEventRef;
}

export function QuotedEventCard(props: QuotedEventCardProps) {
  const event = () => events[props.quote.id];
  const isMissing = () => Boolean(missingEvents[props.quote.id]) && !event();

  createEffect(
    () => ({
      ev: event(),
      id: props.quote.id,
      relays: props.quote.relays,
      missing: Boolean(missingEvents[props.quote.id]),
    }),
    ({ ev, id, relays, missing }) => {
      if (!ev && !missing) {
        requestEvent(id, relays);
      } else if (ev) {
        requestProfile(ev.pubkey);
      }
    },
  );

  const eventHref = createMemo(() => {
    if (props.quote.bech32) return `/e/${props.quote.bech32}`;
    try {
      return `/e/${nip19.neventEncode({ id: props.quote.id, relays: props.quote.relays })}`;
    } catch {
      return `/e/${props.quote.id}`;
    }
  });

  const authorProfile = () => {
    const ev = event();
    return ev ? profiles[ev.pubkey] : undefined;
  };

  const authorName = () => {
    const ev = event();
    if (!ev) return '';
    const p = authorProfile();
    return p?.display_name || p?.name || `${ev.pubkey.slice(0, 8)}...`;
  };

  const authorHref = () => {
    const ev = event();
    if (!ev) return '#';
    try {
      return `/u/${nip19.npubEncode(ev.pubkey)}`;
    } catch {
      return `/u/${ev.pubkey}`;
    }
  };

  const images = createMemo(() => {
    const ev = event();
    return ev ? extractMediaImages(ev) : [];
  });

  const videos = createMemo(() => {
    const ev = event();
    return ev ? extractMediaVideos(ev) : [];
  });

  const textBody = createMemo(() => {
    const ev = event();
    if (!ev) return '';
    return stripImageUrlsFromText(ev.content, [
      ...images().map((i) => i.url),
      ...videos().map((v) => v.url),
    ]);
  });

  return (
    <div class="mt-2.5 rounded-xl border border-zinc-200 dark:border-zinc-800 bg-zinc-50/90 dark:bg-zinc-950/80 overflow-hidden hover:border-zinc-300 dark:hover:border-zinc-700 transition-colors">
      <Show
        when={event()}
        fallback={
          <Show
            when={isMissing()}
            fallback={
              <div class="p-3 animate-pulse">
                <div class="flex items-center gap-2 mb-2">
                  <div class="w-5 h-5 rounded-full bg-zinc-200 dark:bg-zinc-800" />
                  <div class="h-3 w-24 rounded bg-zinc-200 dark:bg-zinc-800" />
                  <div class="h-3 w-10 rounded bg-zinc-200/70 dark:bg-zinc-800/70" />
                </div>
                <div class="space-y-1.5">
                  <div class="h-3 w-full rounded bg-zinc-200/80 dark:bg-zinc-800/80" />
                  <div class="h-3 w-4/5 rounded bg-zinc-200/60 dark:bg-zinc-800/60" />
                </div>
                <div class="mt-2 text-[11px] text-zinc-500">{t('note.loadingQuote')}</div>
              </div>
            }
          >
            <div class="p-3 flex items-center justify-between gap-2 text-xs text-zinc-500 dark:text-zinc-400">
              <a href={eventHref()} class="hover:text-zinc-800 dark:hover:text-zinc-200 truncate">
                {t('note.quoteNotFound', { id: props.quote.id.slice(0, 10) })}
              </a>
              <button
                type="button"
                onClick={() => requestEvent(props.quote.id, props.quote.relays, true)}
                class="shrink-0 inline-flex items-center gap-1 px-2 py-1 rounded-lg bg-white dark:bg-zinc-900 border border-zinc-200 dark:border-zinc-800 hover:bg-zinc-100 dark:hover:bg-zinc-800 text-zinc-700 dark:text-zinc-300"
              >
                <RefreshCw size={12} />
                <span>{t('common.retry')}</span>
              </button>
            </div>
          </Show>
        }
      >
        {(ev) => (
          <div class="p-3">
            <div class="flex items-center gap-2 text-xs mb-1.5">
              <a href={authorHref()} class="flex items-center gap-1.5 min-w-0 hover:underline">
                <Avatar pubkey={ev().pubkey} profile={authorProfile()} size="sm" />
                <span class="font-semibold text-zinc-800 dark:text-zinc-200 truncate">{authorName()}</span>
              </a>
              <span class="text-zinc-400 dark:text-zinc-600">·</span>
              <a href={eventHref()} class="text-zinc-500 hover:underline shrink-0">
                {formatRelativeTime(ev().created_at, nowSec())}
              </a>
            </div>

            <a href={eventHref()} class="block">
              <Show when={textBody()}>
                <RichText
                  text={textBody()}
                  emojis={extractCustomEmojis(ev())}
                  class="text-sm text-zinc-800 dark:text-zinc-200 leading-relaxed whitespace-pre-wrap break-words line-clamp-6"
                />
              </Show>

              <Show when={images().length > 0}>
                <div class="mt-2 rounded-lg overflow-hidden border border-zinc-200 dark:border-zinc-800 bg-zinc-100 dark:bg-zinc-900">
                  <img
                    src={images()[0].url}
                    alt=""
                    loading="lazy"
                    decoding="async"
                    class="w-full max-h-52 object-cover"
                  />
                </div>
              </Show>
            </a>

            <Show when={videos().length > 0}>
              <div class="mt-2 rounded-lg overflow-hidden border border-zinc-200 dark:border-zinc-800 bg-black">
                <video
                  src={videos()[0].url}
                  controls
                  playsinline
                  preload="metadata"
                  class="w-full max-h-56 bg-black"
                />
              </div>
            </Show>
          </div>
        )}
      </Show>
    </div>
  );
}
