import { For, Show } from 'solid-js';
import { Keyboard, X } from '../../components/Icons';
import { t, type MessageKey } from '../../stores/i18n';
import { setShortcutsHelpOpen, shortcutsHelpOpen } from '../../stores/ui';

interface ShortcutGroup {
  titleKey: MessageKey;
  items: { keys: string[]; labelKey: MessageKey }[];
}

const GROUPS: ShortcutGroup[] = [
  {
    titleKey: 'shortcuts.groupTimeline',
    items: [
      { keys: ['j', 'k'], labelKey: 'shortcuts.moveFocus' },
      { keys: ['Enter', 'o'], labelKey: 'shortcuts.openFocused' },
      { keys: ['l'], labelKey: 'shortcuts.like' },
      { keys: ['t'], labelKey: 'shortcuts.repost' },
      { keys: ['r'], labelKey: 'shortcuts.reply' },
      { keys: ['u'], labelKey: 'shortcuts.openAuthor' },
      { keys: ['.'], labelKey: 'shortcuts.refresh' },
    ],
  },
  {
    titleKey: 'shortcuts.groupComposer',
    items: [
      { keys: ['n'], labelKey: 'shortcuts.newPost' },
      { keys: ['Ctrl / ⌘', 'Enter'], labelKey: 'shortcuts.submitPost' },
      { keys: ['Esc'], labelKey: 'shortcuts.closeModal' },
    ],
  },
  {
    titleKey: 'shortcuts.groupNav',
    items: [
      { keys: ['g', 'h'], labelKey: 'shortcuts.goHome' },
      { keys: ['g', 'n'], labelKey: 'shortcuts.goNotifications' },
      { keys: ['g', 'p'], labelKey: 'shortcuts.goProfile' },
      { keys: ['g', 's'], labelKey: 'shortcuts.goSettings' },
      { keys: ['g', 'a'], labelKey: 'shortcuts.toggleGlobal' },
      { keys: ['?'], labelKey: 'shortcuts.toggleHelp' },
    ],
  },
];

export function ShortcutsHelpModal() {
  return (
    <Show when={shortcutsHelpOpen()}>
      <div
        class="fixed inset-0 z-50 bg-black/50 dark:bg-black/80 backdrop-blur-sm flex items-center justify-center p-4"
        onClick={() => setShortcutsHelpOpen(false)}
      >
        <div
          class="w-full max-w-md rounded-2xl bg-white dark:bg-zinc-950 border border-zinc-200 dark:border-zinc-800 shadow-2xl overflow-hidden max-h-[85dvh] flex flex-col"
          onClick={(e) => e.stopPropagation()}
        >
          <div class="px-4 py-3 border-b border-zinc-200 dark:border-zinc-800 flex items-center justify-between">
            <div class="flex items-center gap-2 font-bold text-sm">
              <Keyboard size={17} class="text-violet-600 dark:text-violet-400" />
              <span>{t('shortcuts.title')}</span>
            </div>
            <button
              type="button"
              onClick={() => setShortcutsHelpOpen(false)}
              class="p-1 rounded-full text-zinc-500 hover:text-zinc-900 dark:hover:text-zinc-100"
              aria-label={t('common.close')}
            >
              <X size={16} />
            </button>
          </div>

          <div class="p-4 overflow-y-auto space-y-5">
            <For each={GROUPS}>
              {(group) => (
                <section>
                  <h3 class="text-xs font-semibold text-zinc-500 mb-2">{t(group.titleKey)}</h3>
                  <div class="space-y-1.5">
                    <For each={group.items}>
                      {(item) => (
                        <div class="flex items-center justify-between gap-3 text-xs py-1">
                          <span class="text-zinc-700 dark:text-zinc-300">{t(item.labelKey)}</span>
                          <div class="flex items-center gap-1 shrink-0">
                            <For each={item.keys}>
                              {(k) => (
                                <kbd class="px-1.5 py-0.5 rounded bg-zinc-100 dark:bg-zinc-900 border border-zinc-300 dark:border-zinc-700 font-mono text-[11px] text-zinc-800 dark:text-zinc-200">
                                  {k}
                                </kbd>
                              )}
                            </For>
                          </div>
                        </div>
                      )}
                    </For>
                  </div>
                </section>
              )}
            </For>
          </div>
        </div>
      </div>
    </Show>
  );
}
