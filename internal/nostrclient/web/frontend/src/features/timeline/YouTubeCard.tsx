import { Show, createSignal } from 'solid-js';
import { ExternalLink, Play } from '../../components/Icons';
import type { YouTubeVideoRef } from '../../nostr/content';
import { t } from '../../stores/i18n';

interface YouTubeCardProps {
  video: YouTubeVideoRef;
}

export function YouTubeCard(props: YouTubeCardProps) {
  const [playing, setPlaying] = createSignal(false);
  const thumbUrl = () => `https://i.ytimg.com/vi/${props.video.videoId}/hqdefault.jpg`;
  const embedUrl = () =>
    `https://www.youtube-nocookie.com/embed/${props.video.videoId}?autoplay=1&rel=0`;

  return (
    <div class="mt-2.5 rounded-xl overflow-hidden border border-zinc-200 dark:border-zinc-800 bg-black">
      <div class="relative w-full aspect-video bg-black">
        <Show
          when={playing()}
          fallback={
            <button
              type="button"
              onClick={() => setPlaying(true)}
              class="group relative w-full h-full block text-left"
              aria-label={t('note.playYouTube')}
            >
              <img
                src={thumbUrl()}
                alt="YouTube thumbnail"
                loading="lazy"
                decoding="async"
                class="w-full h-full object-cover opacity-90 group-hover:opacity-100 transition"
              />
              <div class="absolute inset-0 flex items-center justify-center bg-black/25 group-hover:bg-black/15 transition">
                <div class="w-14 h-10 rounded-xl bg-red-600 group-hover:bg-red-500 text-white flex items-center justify-center shadow-lg transition">
                  <Play size={22} fill="currentColor" class="ml-0.5" />
                </div>
              </div>
            </button>
          }
        >
          <iframe
            src={embedUrl()}
            title="YouTube video player"
            class="w-full h-full border-0"
            allow="accelerometer; autoplay; clipboard-write; encrypted-media; gyroscope; picture-in-picture"
            allowfullscreen
          />
        </Show>
      </div>
      <div class="px-3 py-1.5 bg-zinc-50 dark:bg-zinc-950 flex items-center justify-between text-[11px] text-zinc-500">
        <span>YouTube</span>
        <a
          href={props.video.url}
          target="_blank"
          rel="noopener noreferrer"
          class="inline-flex items-center gap-1 hover:text-zinc-800 dark:hover:text-zinc-200"
        >
          <span>{t('note.openOnYouTube')}</span>
          <ExternalLink size={11} />
        </a>
      </div>
    </div>
  );
}
