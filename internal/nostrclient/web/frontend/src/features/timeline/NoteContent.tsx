import type { Event } from 'nostr-tools';
import { For, Show, createEffect, createMemo, createSignal, onCleanup } from 'solid-js';
import { X } from '../../components/Icons';
import { RichText } from '../../components/RichText';
import { t } from '../../stores/i18n';
import {
  extractExternalUrls,
  extractMediaImages,
  extractMediaVideos,
  extractMentionedProfiles,
  extractQuotedEvents,
  extractYouTubeVideos,
  stripImageUrlsFromText,
} from '../../nostr/content';
import { isPollEvent } from '../../nostr/poll';
import { OgpCard } from './OgpCard';
import { PollCard } from './PollCard';
import { ProfilePreviewCard } from './ProfilePreviewCard';
import { QuotedEventCard } from './QuotedEventCard';
import { YouTubeCard } from './YouTubeCard';

interface NoteContentProps {
  event: Event;
  size?: 'normal' | 'large';
}

export function NoteContent(props: NoteContentProps) {
  const [lightboxUrl, setLightboxUrl] = createSignal<string | null>(null);
  const [lightboxDialog, setLightboxDialog] = createSignal<HTMLDialogElement | null>(null);

  createEffect(
    () => lightboxDialog(),
    (dialog) => {
      if (!dialog) return;

      if (!dialog.open) {
        dialog.showModal();
      }

      if (!('closedBy' in HTMLDialogElement.prototype)) {
        const isOutside = (e: PointerEvent) => {
          const r = dialog.getBoundingClientRect();
          return (
            e.clientX < r.left ||
            e.clientX > r.right ||
            e.clientY < r.top ||
            e.clientY > r.bottom
          );
        };
        let pressedOutside = false;
        const onPointerDown = (e: PointerEvent) => {
          pressedOutside = isOutside(e);
        };
        const onPointerUp = (e: PointerEvent) => {
          if (pressedOutside && isOutside(e)) dialog.close();
          pressedOutside = false;
        };
        dialog.addEventListener('pointerdown', onPointerDown);
        dialog.addEventListener('pointerup', onPointerUp);
        onCleanup(() => {
          dialog.removeEventListener('pointerdown', onPointerDown);
          dialog.removeEventListener('pointerup', onPointerUp);
        });
      }

      onCleanup(() => {
        if (dialog.open) dialog.close();
      });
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

      <Show when={isPollEvent(props.event)}>
        <PollCard event={props.event} />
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
        {(url) => (
          <dialog
            ref={(el) => {
              setLightboxDialog(el);
              onCleanup(() => setLightboxDialog(null));
            }}
            aria-label={t('note.lightboxLabel')}
            {...({ closedby: 'any' } as Record<string, string>)}
            onClose={() => setLightboxUrl(null)}
            class="m-auto max-w-[calc(100vw-2rem)] max-h-[calc(100dvh-2rem)] bg-transparent p-0 border-0 overflow-hidden backdrop:bg-black/90"
          >
            <div class="relative flex items-center justify-center">
              <button
                type="button"
                autofocus
                onClick={() => lightboxDialog()?.close()}
                aria-label={t('common.close')}
                class="absolute top-2 right-2 z-10 p-2 rounded-full bg-black/70 text-white hover:bg-black/90 transition"
              >
                <X size={20} />
              </button>
              <img
                src={url()}
                alt=""
                class="block max-w-[calc(100vw-2rem)] max-h-[calc(100dvh-2rem)] object-contain rounded-lg"
              />
            </div>
          </dialog>
        )}
      </Show>
    </>
  );
}
