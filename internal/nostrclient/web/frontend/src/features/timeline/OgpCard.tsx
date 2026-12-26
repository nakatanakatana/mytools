import { ExternalLink } from 'lucide-solid';
import { Show, createSignal, onCleanup, onMount } from 'solid-js';
import { fetchOgp, getCachedOgp, type OgpMetadata } from '../../nostr/ogp';

interface OgpCardProps {
  url: string;
}

export function OgpCard(props: OgpCardProps) {
  const initial = getCachedOgp(props.url);
  const [meta, setMeta] = createSignal<OgpMetadata | null | undefined>(initial);
  const [imgFailed, setImgFailed] = createSignal(false);
  let containerRef: HTMLDivElement | undefined;

  onMount(() => {
    if (meta() !== undefined) return;
    if (typeof IntersectionObserver === 'undefined' || !containerRef) {
      void fetchOgp(props.url).then(setMeta);
      return;
    }

    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) {
          observer.disconnect();
          void fetchOgp(props.url).then(setMeta);
        }
      },
      { rootMargin: '200px' },
    );
    observer.observe(containerRef);
    onCleanup(() => observer.disconnect());
  });

  const hostname = () => {
    try {
      return new URL(props.url).hostname;
    } catch {
      return props.url;
    }
  };

  return (
    <div ref={containerRef}>
      <Show when={meta()}>
        {(data) => (
          <a
            href={data().url || props.url}
            target="_blank"
            rel="noopener noreferrer"
            class="mt-2.5 block rounded-xl border border-zinc-200 dark:border-zinc-800 bg-zinc-50 dark:bg-zinc-950 overflow-hidden hover:border-zinc-300 dark:hover:border-zinc-700 transition-colors"
          >
            <Show when={data().image && !imgFailed()}>
              <div class="w-full aspect-[1.91/1] bg-zinc-100 dark:bg-zinc-900 overflow-hidden border-b border-zinc-200 dark:border-zinc-800/80">
                <img
                  src={data().image}
                  alt={data().title || ''}
                  loading="lazy"
                  decoding="async"
                  class="w-full h-full object-cover"
                  onError={() => setImgFailed(true)}
                />
              </div>
            </Show>
            <div class="p-3">
              <div class="flex items-center gap-1 text-[11px] text-zinc-500 mb-0.5">
                <span class="truncate">{data().siteName || hostname()}</span>
                <ExternalLink size={11} class="shrink-0" />
              </div>
              <Show when={data().title}>
                <p class="text-sm font-semibold text-zinc-900 dark:text-zinc-100 line-clamp-2 leading-snug">
                  {data().title}
                </p>
              </Show>
              <Show when={data().description}>
                <p class="mt-1 text-xs text-zinc-600 dark:text-zinc-400 line-clamp-4 whitespace-pre-line leading-relaxed">
                  {data().description}
                </p>
              </Show>
            </div>
          </a>
        )}
      </Show>
    </div>
  );
}
