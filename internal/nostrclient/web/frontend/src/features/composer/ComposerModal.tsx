import type { Event as NostrEvent } from 'nostr-tools';
import { For, Show, createSignal, onSettled } from 'solid-js';
import { ImagePlus, Loader2, X } from '../../components/Icons';
import { processImageForUpload, type ProcessedImage } from '../../nostr/media/processor';
import { profiles, publishNote, uploadConfig } from '../../stores/nostr';
import { t } from '../../stores/i18n';
import { showToast } from '../../stores/toast';

interface ComposerModalProps {
  open: boolean;
  replyTo?: NostrEvent | null;
  onClose: () => void;
}

interface PendingImage {
  previewUrl: string;
  processed: ProcessedImage;
}

export function ComposerModal(props: ComposerModalProps) {
  const [content, setContent] = createSignal('');
  const [images, setImages] = createSignal<PendingImage[]>([]);
  const [submitting, setSubmitting] = createSignal(false);
  const [statusText, setStatusText] = createSignal('');

  let fileInputRef: HTMLInputElement | undefined;

  onSettled(() => () => {
    for (const img of images()) URL.revokeObjectURL(img.previewUrl);
  });

  function resetAndClose() {
    for (const img of images()) URL.revokeObjectURL(img.previewUrl);
    setImages([]);
    setContent('');
    setStatusText('');
    props.onClose();
  }

  async function handleFileSelect(e: Event & { currentTarget: HTMLInputElement }) {
    const files = Array.from(e.currentTarget.files ?? []);
    e.currentTarget.value = '';
    if (files.length === 0) return;

    for (const file of files.slice(0, 4 - images().length)) {
      try {
        const processed = await processImageForUpload(file);
        const previewUrl = URL.createObjectURL(processed.blob);
        setImages((prev) => [...prev, { previewUrl, processed }]);
      } catch (err) {
        showToast(err instanceof Error ? err.message : t('composer.imageProcessFailed'), 'error');
      }
    }
  }

  function removeImage(idx: number) {
    setImages((prev) => {
      const target = prev[idx];
      if (target) URL.revokeObjectURL(target.previewUrl);
      return prev.filter((_, i) => i !== idx);
    });
  }

  async function handleSubmit() {
    if (submitting()) return;
    if (!content().trim() && images().length === 0) return;

    setSubmitting(true);
    try {
      await publishNote(content(), {
        replyTo: props.replyTo ?? undefined,
        images: images().map((i) => ({ processed: i.processed })),
        onProgress: setStatusText,
      });
      resetAndClose();
    } catch (err) {
      showToast(err instanceof Error ? err.message : t('composer.postFailed'), 'error');
    } finally {
      setSubmitting(false);
      setStatusText('');
    }
  }

  return (
    <Show when={props.open}>
      <div class="fixed inset-0 z-40 bg-black/50 dark:bg-black/80 backdrop-blur-sm flex items-end sm:items-center justify-center">
        <div class="w-full max-w-xl bg-white dark:bg-zinc-950 border-t sm:border border-zinc-200 dark:border-zinc-800 sm:rounded-2xl flex flex-col max-h-[92dvh] safe-bottom">
          <div class="flex items-center justify-between px-4 py-3 border-b border-zinc-200 dark:border-zinc-800">
            <button
              type="button"
              onClick={resetAndClose}
              class="text-sm text-zinc-500 dark:text-zinc-400 hover:text-zinc-900 dark:hover:text-zinc-100"
            >
              {t('common.cancel')}
            </button>
            <button
              type="button"
              disabled={submitting() || (!content().trim() && images().length === 0)}
              onClick={handleSubmit}
              class="px-4 py-1.5 rounded-full bg-violet-600 hover:bg-violet-500 disabled:opacity-40 text-white text-sm font-semibold flex items-center gap-1.5"
            >
              <Show when={submitting()}>
                <Loader2 size={14} class="animate-spin" />
              </Show>
              <span>{props.replyTo ? t('composer.reply') : t('composer.post')}</span>
            </button>
          </div>

          <Show when={props.replyTo}>
            {(target) => (
              <div class="px-4 py-2.5 bg-zinc-50 dark:bg-zinc-900/60 border-b border-zinc-200 dark:border-zinc-800/70 text-xs text-zinc-500 dark:text-zinc-400">
                <span class="text-violet-600 dark:text-violet-400 font-medium">
                  {profiles[target().pubkey]?.display_name ||
                    profiles[target().pubkey]?.name ||
                    target().pubkey.slice(0, 8)}
                </span>{' '}
                {t('composer.replyingTo')}
                <p class="mt-0.5 line-clamp-2 text-zinc-700 dark:text-zinc-300">{target().content}</p>
              </div>
            )}
          </Show>

          <div class="p-4 flex-1 overflow-y-auto">
            <textarea
              rows={5}
              autofocus
              value={content()}
              onInput={(e) => setContent(e.currentTarget.value)}
              onKeyDown={(e) => {
                if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
                  e.preventDefault();
                  void handleSubmit();
                } else if (e.key === 'Escape') {
                  e.preventDefault();
                  resetAndClose();
                }
              }}
              placeholder={t('composer.placeholder')}
              class="w-full bg-transparent text-base text-zinc-900 dark:text-zinc-100 placeholder:text-zinc-400 dark:placeholder:text-zinc-600 focus:outline-none resize-none"
            />

            <Show when={images().length > 0}>
              <div class="mt-3 grid grid-cols-2 gap-2">
                <For each={images()}>
                  {(img, idx) => (
                    <div class="relative rounded-xl overflow-hidden border border-zinc-800 aspect-square bg-zinc-900">
                      <img src={img.previewUrl} alt="" class="w-full h-full object-cover" />
                      <button
                        type="button"
                        onClick={() => removeImage(idx())}
                        class="absolute top-1.5 right-1.5 w-6 h-6 rounded-full bg-black/75 text-white flex items-center justify-center"
                      >
                        <X size={14} />
                      </button>
                      <span class="absolute bottom-1.5 left-1.5 px-1.5 py-0.5 rounded bg-black/70 text-[10px] text-zinc-300">
                        {img.processed.width}×{img.processed.height}
                      </span>
                    </div>
                  )}
                </For>
              </div>
            </Show>

            <Show when={statusText()}>
              <p class="mt-3 text-xs text-violet-300 flex items-center gap-1.5">
                <Loader2 size={13} class="animate-spin" />
                <span>{statusText()}</span>
              </p>
            </Show>
          </div>

          <div class="px-4 py-2.5 border-t border-zinc-200 dark:border-zinc-800 flex items-center justify-between">
            <div class="flex items-center gap-3">
              <input
                ref={fileInputRef}
                type="file"
                accept="image/*"
                multiple
                class="hidden"
                onChange={handleFileSelect}
              />
              <button
                type="button"
                disabled={images().length >= 4 || submitting()}
                onClick={() => fileInputRef?.click()}
                class="p-2 rounded-full text-violet-400 hover:bg-violet-500/10 disabled:opacity-40"
                title={t('composer.addImageTitle')}
              >
                <ImagePlus size={20} />
              </button>
              <span class="text-[11px] text-zinc-500">
                {uploadConfig().provider === 'blossom' ? 'Blossom' : 'NIP-96'} · {t('composer.exifStripped')}
              </span>
            </div>
            <span class="text-xs text-zinc-500">{content().length}</span>
          </div>
        </div>
      </div>
    </Show>
  );
}
