import { useNavigate, useParams } from '@solidjs/router';
import type { Event } from 'nostr-tools/pure';
import { For, Show, createEffect, createMemo, createSignal } from 'solid-js';
import { ArrowLeft, RefreshCw } from '../../components/Icons';
import { t } from '../../stores/i18n';
import { fetchHashtagNotes, isEventHiddenByMute } from '../../stores/nostr';
import { NoteCard } from './NoteCard';

interface HashtagViewProps {
  onReply: (event: Event) => void;
}

export function HashtagView(props: HashtagViewProps) {
  const params = useParams<{ tag: string }>();
  const navigate = useNavigate();

  const tag = createMemo(() => {
    try {
      return decodeURIComponent(params.tag ?? '').replace(/^#/, '').trim();
    } catch {
      return (params.tag ?? '').replace(/^#/, '').trim();
    }
  });

  const [notes, setNotes] = createSignal<Event[]>([]);
  const [loading, setLoading] = createSignal(false);

  const visibleNotes = createMemo(() => notes().filter((ev) => !isEventHiddenByMute(ev)));

  async function load(currentTag: string) {
    if (!currentTag) return;
    setLoading(true);
    try {
      const list = await fetchHashtagNotes(currentTag);
      setNotes(list);
    } finally {
      setLoading(false);
    }
  }

  createEffect(
    () => tag(),
    (currentTag) => {
      if (currentTag) {
        if (typeof window !== 'undefined') window.scrollTo(0, 0);
        setNotes([]);
        void load(currentTag);
      }
    },
  );

  return (
    <div class="pb-20 max-w-xl mx-auto">
      <header class="sticky top-0 z-20 bg-white/85 dark:bg-black/85 backdrop-blur-md border-b border-zinc-200 dark:border-zinc-800/80 px-4 h-12 flex items-center justify-between gap-3 safe-top">
        <div class="flex items-center gap-3 min-w-0">
          <button
            type="button"
            onClick={() => navigate(-1)}
            class="p-1.5 -ml-1.5 rounded-full hover:bg-zinc-100 dark:hover:bg-zinc-900 text-zinc-700 dark:text-zinc-300"
            aria-label={t('common.back')}
          >
            <ArrowLeft size={18} />
          </button>
          <span class="font-bold text-base truncate">#{tag()}</span>
        </div>
        <button
          type="button"
          onClick={() => void load(tag())}
          class="p-1.5 rounded-full text-zinc-500 dark:text-zinc-400 hover:text-zinc-900 dark:hover:text-zinc-100 hover:bg-zinc-100 dark:hover:bg-zinc-900"
          aria-label={t('common.refresh')}
        >
          <RefreshCw size={16} class={loading() ? 'animate-spin' : ''} />
        </button>
      </header>

      <For
        each={visibleNotes()}
        fallback={
          <div class="py-16 text-center text-sm text-zinc-500 px-6">
            {loading()
              ? t('hashtag.loading', { tag: tag() })
              : t('hashtag.empty', { tag: tag() })}
          </div>
        }
      >
        {(note) => <NoteCard event={note} onReply={props.onReply} />}
      </For>
    </div>
  );
}
