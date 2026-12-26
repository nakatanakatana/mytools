import type { Event } from 'nostr-tools';
import { For, Show, createEffect, createMemo, createSignal } from 'solid-js';
import { RichText } from '../../components/RichText';
import {
  extractExternalUrls,
  extractMediaImages,
  extractMediaVideos,
  extractMentionedProfiles,
  extractQuotedEvents,
  extractYouTubeVideos,
  stripImageUrlsFromText,
} from '../../nostr/content';
import { OgpCard } from './OgpCard';
import { ProfilePreviewCard } from './ProfilePreviewCard';
import { QuotedEventCard } from './QuotedEventCard';
import { YouTubeCard } from './YouTubeCard';

interface NoteContentProps {
  event: Event;
  size?: 'normal' | 'large';
}

export function NoteContent(props: NoteContentProps) {
  const [lightboxUrl, setLightboxUrl] = createSignal<string | null>(null);

  createEffect(
    () => Boolean(lightboxUrl()),
    (open) => {
      if (!open) return;
      const onKeyDown = (e: KeyboardEvent) => {
        if (e.key === 'Escape') {
          e.preventDefault();
          e.stopPropagation();
          setLightboxUrl(null);
        }
      };
      window.addEventListener('keydown', onKeyDown, true);
      return () => window.removeEventListener('keydown', onKeyDown, true);
    },
  );

  const isLarge = () => props.size === 'large';

  const images = createMemo(() => extractMediaImages(props.event));
  const videos = createMemo(() => extractMediaVideos(props.event));
  const youtubeVideos = createMemo(() => extractYouTubeVideos(props.event.content));
  const mentionedProfiles = createMemo(() => extractMentionedProfiles(props.event.content));
  const quotes = createMemo(() => extractQuotedEvents(props.event));
  const externalUrls = createMemo(() =>
    extractExternalUrls(props.event.content, [
      ...images().map((i) => i.url),
      ...videos().map((v) => v.url),
      ...youtubeVideos().map((y) => y.url),
    ]),
  );

  const textBody = createMemo(() => {
    const urlsToStrip = [
      ...images().map((i) => i.url),
      ...videos().map((v) => v.url),
      ...youtubeVideos().map((y) => y.url),
      ...quotes()
        .map((q) => q.rawMatch)
        .filter((s): s is string => Boolean(s)),
    ];
    return stripImageUrlsFromText(props.event.content, urlsToStrip);
  });

  return (
    <>
      <Show when={textBody()}>
        <RichText
          text={textBody()}
          class={
            isLarge()
              ? 'text-base leading-relaxed text-zinc-900 dark:text-zinc-100 whitespace-pre-wrap break-words'
              : 'mt-1 text-[15px] leading-relaxed text-zinc-900 dark:text-zinc-100 whitespace-pre-wrap break-words'
          }
        />
      </Show>

      <Show when={images().length > 0}>
        <div
          class={`${isLarge() ? 'mt-3 gap-2' : 'mt-2.5 gap-1.5'} grid ${
            images().length === 1 ? 'grid-cols-1' : 'grid-cols-2'
          }`}
        >
          <For each={images()}>
            {(img) => (
              <button
                type="button"
                onClick={() => setLightboxUrl(img.url)}
                class="block overflow-hidden rounded-xl border border-zinc-200 dark:border-zinc-800 bg-zinc-100 dark:bg-zinc-900 text-left"
                style={
                  img.dim
                    ? { 'aspect-ratio': `${img.dim.width} / ${img.dim.height}` }
                    : undefined
                }
              >
                <img
                  src={img.url}
                  alt=""
                  loading="lazy"
                  decoding="async"
                  class={`w-full h-full object-cover ${isLarge() ? 'max-h-[28rem]' : 'max-h-96'}`}
                />
              </button>
            )}
          </For>
        </div>
      </Show>

      <Show when={videos().length > 0}>
        <div class={`${isLarge() ? 'mt-3' : 'mt-2.5'} flex flex-col gap-2`}>
          <For each={videos()}>
            {(video) => (
              <div
                class="overflow-hidden rounded-xl border border-zinc-200 dark:border-zinc-800 bg-black"
                style={
                  video.dim
                    ? { 'aspect-ratio': `${video.dim.width} / ${video.dim.height}` }
                    : undefined
                }
              >
                <video
                  src={video.url}
                  controls
                  playsinline
                  preload="metadata"
                  class={`w-full bg-black ${isLarge() ? 'max-h-[28rem]' : 'max-h-96'}`}
                />
              </div>
            )}
          </For>
        </div>
      </Show>

      <For each={youtubeVideos()}>{(yt) => <YouTubeCard video={yt} />}</For>

      <For each={quotes()}>{(quote) => <QuotedEventCard quote={quote} />}</For>

      <For each={mentionedProfiles().slice(0, 2)}>
        {(prof) => <ProfilePreviewCard profileRef={prof} />}
      </For>

      <Show when={externalUrls().length > 0}>
        <OgpCard url={externalUrls()[0]} />
      </Show>

      <Show when={lightboxUrl()}>
        <div
          class="fixed inset-0 z-50 bg-black/95 flex items-center justify-center p-4"
          onClick={() => setLightboxUrl(null)}
        >
          <img
            src={lightboxUrl()!}
            alt=""
            class="max-w-full max-h-full object-contain rounded-lg"
          />
        </div>
      </Show>
    </>
  );
}
