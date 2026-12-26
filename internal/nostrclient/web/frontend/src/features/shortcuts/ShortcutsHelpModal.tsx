import { For, Show } from 'solid-js';
import { Keyboard, X } from '../../components/Icons';
import { setShortcutsHelpOpen, shortcutsHelpOpen } from '../../stores/ui';

interface ShortcutGroup {
  title: string;
  items: { keys: string[]; label: string }[];
}

const GROUPS: ShortcutGroup[] = [
  {
    title: 'タイムライン操作',
    items: [
      { keys: ['j', 'k'], label: '次 / 前の投稿へフォーカス移動' },
      { keys: ['Enter', 'o'], label: 'フォーカス中の投稿を開く' },
      { keys: ['l'], label: 'いいね' },
      { keys: ['t'], label: 'リポスト' },
      { keys: ['r'], label: '返信' },
      { keys: ['u'], label: '投稿者のプロフィールを開く' },
      { keys: ['.'], label: '新着投稿を表示 / 更新' },
    ],
  },
  {
    title: '投稿・モーダル',
    items: [
      { keys: ['n'], label: '新規投稿コンポーザを開く' },
      { keys: ['Ctrl / ⌘', 'Enter'], label: '投稿を送信' },
      { keys: ['Esc'], label: 'モーダルを閉じる / フォーカス解除' },
    ],
  },
  {
    title: '画面移動',
    items: [
      { keys: ['g', 'h'], label: 'ホーム（タイムライン）' },
      { keys: ['g', 'n'], label: '通知' },
      { keys: ['g', 'p'], label: 'プロフィール' },
      { keys: ['g', 's'], label: '設定' },
      { keys: ['g', 'a'], label: 'グローバルタイムライン切替' },
      { keys: ['?'], label: 'このヘルプを開閉' },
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
              <span>キーボードショートカット</span>
            </div>
            <button
              type="button"
              onClick={() => setShortcutsHelpOpen(false)}
              class="p-1 rounded-full text-zinc-500 hover:text-zinc-900 dark:hover:text-zinc-100"
              aria-label="閉じる"
            >
              <X size={16} />
            </button>
          </div>

          <div class="p-4 overflow-y-auto space-y-5">
            <For each={GROUPS}>
              {(group) => (
                <section>
                  <h3 class="text-xs font-semibold text-zinc-500 mb-2">{group.title}</h3>
                  <div class="space-y-1.5">
                    <For each={group.items}>
                      {(item) => (
                        <div class="flex items-center justify-between gap-3 text-xs py-1">
                          <span class="text-zinc-700 dark:text-zinc-300">{item.label}</span>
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
