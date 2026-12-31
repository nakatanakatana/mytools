import type { Event } from 'nostr-tools';
import { For, Show, createEffect, createMemo, createSignal, onCleanup } from 'solid-js';
import { X } from '../../components/Icons';
import { RichText } from '../../components/RichText';
import { t } from '../../stores/i18n';
import {
  extractContentWarning,
  extractCustomEmojis,
  extractExternalUrls,
  extractMediaImages,
  extractMediaVideos,
  extractMentionedProfiles,
  extractQuotedEvents,
  extractSubject,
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
  const [cwRevealed, setCwRevealed] = createSignal(false);
  const [openAltUrl, setOpenAltUrl] = createSignal<string | null>(null);

  createEffect(
    () => props.event.id,
    () => {
      setCwRevealed(false);
      setOpenAltUrl(null);
    },
  );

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
  const mediaMaxHeightClass = () => (isLarge() ? 'max-h-[28rem]' : 'max-h-96');

  const emojis = createMemo(() => extractCustomEmojis(props.event));
  const contentWarning = createMemo(() => extractContentWarning(props.event));
  const subject = createMemo(() => extractSubject(props.event));
  const isContentHidden = () => contentWarning() !== null && !cwRevealed();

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
      <Show when={contentWarning()}>
        {(cw) => (
          <div class="mt-1.5 rounded-xl border border-amber-300/80 dark:border-amber-700/60 bg-amber-50/80 dark:bg-amber-950/30 px-3 py-2 flex items-center justify-between gap-2 text-xs">
            <span class="text-amber-900 dark:text-amber-200 font-medium break-words">
              {cw().reason ? t('note.cwWithReason', { reason: cw().reason }) : t('note.cwDefault')}
            </span>
            <button
              type="button"
              onClick={() => setCwRevealed((v) => !v)}
              class="shrink-0 px-2.5 py-1 rounded-lg bg-amber-200/80 hover:bg-amber-200 dark:bg-amber-900/60 dark:hover:bg-amber-900 text-amber-950 dark:text-amber-100 font-semibold transition"
            >
              {cwRevealed() ? t('note.cwHide') : t('note.cwShow')}
            </button>
          </div>
        )}
      </Show>

      <Show when={!isContentHidden()}>
        <Show when={subject()}>
          {(title) => (
            <h3
              class={
                isLarge()
                  ? 'mt-1 mb-1.5 text-base font-bold text-zinc-900 dark:text-zinc-100 break-words'
                  : 'mt-1 text-[15px] font-bold text-zinc-900 dark:text-zinc-100 break-words'
              }
            >
              {title()}
            </h3>
          )}
        </Show>

        <Show when={textBody()}>
          <RichText
            text={textBody()}
            emojis={emojis()}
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
                <div
                  class={`relative overflow-hidden rounded-xl border border-zinc-200 dark:border-zinc-800 bg-zinc-100 dark:bg-zinc-900 ${mediaMaxHeightClass()}`}
                >
                  <button
                    type="button"
                    onClick={() => setLightboxUrl(img.url)}
                    class={`block w-full h-full text-left ${mediaMaxHeightClass()}`}
                    style={
                      img.dim
                        ? { 'aspect-ratio': `${img.dim.width} / ${img.dim.height}` }
                        : undefined
                    }
                  >
                    <img
                      src={img.url}
                      alt={img.alt ?? ''}
                      loading="lazy"
                      decoding="async"
                      onError={(e) => {
                        if (img.fallback && e.currentTarget.src !== img.fallback) {
                          e.currentTarget.src = img.fallback;
                        }
                      }}
                      class={`w-full h-full object-cover ${mediaMaxHeightClass()}`}
                    />
                  </button>
                  <Show when={img.alt}>
                    <button
                      type="button"
                      onClick={(e) => {
                        e.stopPropagation();
                        setOpenAltUrl((prev) => (prev === img.url ? null : img.url));
                      }}
                      title={img.alt}
                      class="absolute bottom-2 left-2 px-1.5 py-0.5 rounded bg-black/75 text-white text-[10px] font-bold tracking-wide hover:bg-black/90 transition"
                    >
                      ALT
                    </button>
                    <Show when={openAltUrl() === img.url}>
                      <div
                        onClick={(e) => {
                          e.stopPropagation();
                          setOpenAltUrl(null);
                        }}
                        class="absolute inset-x-0 bottom-0 p-2.5 bg-black/85 text-white text-xs leading-snug max-h-32 overflow-y-auto"
                      >
                        {img.alt}
                      </div>
                    </Show>
                  </Show>
                </div>
              )}
            </For>
          </div>
        </Show>

        <Show when={videos().length > 0}>
          <div class={`${isLarge() ? 'mt-3' : 'mt-2.5'} flex flex-col gap-2`}>
            <For each={videos()}>
              {(video) => (
                <div
                  class={`overflow-hidden rounded-xl border border-zinc-200 dark:border-zinc-800 bg-black ${mediaMaxHeightClass()}`}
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
                    class={`w-full h-full bg-black ${mediaMaxHeightClass()}`}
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
