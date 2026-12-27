import { For, Show } from 'solid-js';
import { t } from '../stores/i18n';
import { dismissToast, toasts } from '../stores/toast';

export function ToastContainer() {
  return (
    <div class="fixed top-4 inset-x-0 z-50 flex flex-col items-center gap-2 px-4 pointer-events-none">
      <For each={toasts()}>
        {(toast) => (
          <div
            class={`pointer-events-auto max-w-md w-full rounded-xl px-4 py-3 text-sm shadow-lg border backdrop-blur-md flex items-center justify-between gap-3 ${
              toast.tone === 'error'
                ? 'bg-red-50/95 border-red-300 text-red-900 dark:bg-red-950/90 dark:border-red-700/70 dark:text-red-100'
                : toast.tone === 'success'
                  ? 'bg-emerald-50/95 border-emerald-300 text-emerald-900 dark:bg-emerald-950/90 dark:border-emerald-700/70 dark:text-emerald-100'
                  : 'bg-white/95 border-zinc-200 text-zinc-900 dark:bg-zinc-900/95 dark:border-zinc-700 dark:text-zinc-100'
            }`}
          >
            <span class="leading-snug">{toast.message}</span>
            <div class="flex items-center gap-2 shrink-0">
              <Show when={toast.actionUrl}>
                <a
                  href={toast.actionUrl}
                  target="_blank"
                  rel="noopener noreferrer"
                  class="px-2.5 py-1 rounded-lg bg-violet-600 text-white text-xs font-medium"
                >
                  {toast.actionLabel ?? t('common.open')}
                </a>
              </Show>
              <button
                type="button"
                onClick={() => dismissToast(toast.id)}
                class="text-xs opacity-70 hover:opacity-100"
              >
                ✕
              </button>
            </div>
          </div>
        )}
      </For>
    </div>
  );
}
