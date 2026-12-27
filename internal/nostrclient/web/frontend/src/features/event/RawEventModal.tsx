import type { Event } from 'nostr-tools/pure';
import { Show, createEffect, createMemo, createSignal, onCleanup } from 'solid-js';
import { Copy, X } from '../../components/Icons';
import { t } from '../../stores/i18n';
import { showToast } from '../../stores/toast';

interface RawEventModalProps {
  event: Event | null;
  onClose: () => void;
}

export function RawEventModal(props: RawEventModalProps) {
  const [dialogEl, setDialogEl] = createSignal<HTMLDialogElement | null>(null);

  const formattedJson = createMemo(() => {
    const ev = props.event;
    return ev ? JSON.stringify(ev, null, 2) : '';
  });

  createEffect(
    () => dialogEl(),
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

  async function copyJson() {
    const json = formattedJson();
    if (!json) return;
    try {
      await navigator.clipboard.writeText(json);
      showToast(t('event.jsonCopied'), 'success');
    } catch {
      showToast(t('common.copyFailed'), 'error');
    }
  }

  return (
    <Show when={props.event}>
      {(ev) => (
        <dialog
          ref={(el) => {
            setDialogEl(el);
            onCleanup(() => setDialogEl(null));
          }}
          aria-labelledby="raw-event-dialog-title"
          {...({ closedby: 'any' } as Record<string, string>)}
          onClose={() => props.onClose()}
          class="m-auto w-[min(40rem,calc(100vw-2rem))] max-h-[calc(100dvh-2rem)] p-0 border border-zinc-200 dark:border-zinc-800 rounded-2xl bg-white dark:bg-zinc-950 text-zinc-900 dark:text-zinc-100 shadow-2xl overflow-hidden backdrop:bg-black/60 backdrop:backdrop-blur-xs open:flex open:flex-col"
        >
          <div class="flex items-center justify-between gap-2 px-4 py-3 border-b border-zinc-200 dark:border-zinc-800 shrink-0">
            <h1 id="raw-event-dialog-title" class="text-sm font-bold truncate">
              {t('event.rawModalTitle', { kind: ev().kind })}
            </h1>
            <div class="flex items-center gap-1.5 shrink-0">
              <button
                type="button"
                onClick={() => void copyJson()}
                class="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg text-xs font-medium bg-zinc-100 hover:bg-zinc-200 dark:bg-zinc-900 dark:hover:bg-zinc-800 text-zinc-700 dark:text-zinc-200 transition"
              >
                <Copy size={14} />
                <span>{t('event.copyJson')}</span>
              </button>
              <button
                type="button"
                autofocus
                onClick={() => dialogEl()?.close()}
                aria-label={t('common.close')}
                class="p-1.5 rounded-full text-zinc-500 dark:text-zinc-400 hover:text-zinc-900 dark:hover:text-zinc-100 hover:bg-zinc-100 dark:hover:bg-zinc-900 transition"
              >
                <X size={18} />
              </button>
            </div>
          </div>

          <pre class="p-4 overflow-auto text-xs leading-relaxed font-mono text-zinc-800 dark:text-zinc-200 bg-zinc-50 dark:bg-black/60 whitespace-pre-wrap break-all select-text">
            {formattedJson()}
          </pre>
        </dialog>
      )}
    </Show>
  );
}
