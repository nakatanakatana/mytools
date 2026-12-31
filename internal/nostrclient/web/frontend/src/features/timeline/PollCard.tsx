import type { Event } from 'nostr-tools/pure';
import { For, Show, createEffect, createMemo, createSignal } from 'solid-js';
import { Check, Loader2, RefreshCw } from '../../components/Icons';
import { formatFullDateTime } from '../../nostr/content';
import { parsePollEvent, tallyPollResponses } from '../../nostr/poll';
import { t } from '../../stores/i18n';
import { nowSec } from '../../stores/clock';
import {
  fetchPollResponses,
  pollResponses,
  publishPollVote,
  signer,
  userPubkey,
} from '../../stores/nostr';
import { showToast } from '../../stores/toast';

interface PollCardProps {
  event: Event;
}

export function PollCard(props: PollCardProps) {
  const poll = createMemo(() => parsePollEvent(props.event));
  const [loading, setLoading] = createSignal(false);
  const [voting, setVoting] = createSignal(false);
  const [selectedIds, setSelectedIds] = createSignal<string[]>([]);
  const [forceShowResults, setForceShowResults] = createSignal(false);

  createEffect(
    () => props.event.id,
    () => {
      setSelectedIds([]);
      setForceShowResults(false);
      setLoading(true);
      void fetchPollResponses(props.event).finally(() => setLoading(false));
    },
  );

  const tally = createMemo(() => {
    const p = poll();
    if (!p) {
      return { counts: {}, totalVoters: 0, myVotes: [] as string[], ended: false };
    }
    return tallyPollResponses(p, pollResponses[p.id] ?? [], userPubkey());
  });

  const isEnded = createMemo(() => {
    const endsAt = poll()?.endsAt;
    return endsAt !== undefined && nowSec() >= endsAt;
  });

  const canVote = () => signer()?.method === 'nip46' && !isEnded();
  const hasVoted = () => tally().myVotes.length > 0;
  const showResults = () => hasVoted() || isEnded() || !canVote() || forceShowResults();

  function toggleMultiOption(optionId: string) {
    setSelectedIds((prev) =>
      prev.includes(optionId) ? prev.filter((id) => id !== optionId) : [...prev, optionId],
    );
  }

  async function submitVote(optionIds: string[]) {
    if (voting() || optionIds.length === 0) return;
    setVoting(true);
    try {
      await publishPollVote(props.event, optionIds);
      setSelectedIds([]);
      setForceShowResults(false);
    } catch (err) {
      showToast(err instanceof Error ? err.message : t('poll.voteFailed'), 'error');
    } finally {
      setVoting(false);
    }
  }

  async function refreshResults() {
    if (loading()) return;
    setLoading(true);
    try {
      await fetchPollResponses(props.event, true);
    } finally {
      setLoading(false);
    }
  }

  return (
    <Show when={poll()}>
      {(p) => (
        <div class="mt-2.5 rounded-xl border border-zinc-200 dark:border-zinc-800 bg-zinc-50/80 dark:bg-zinc-950/70 p-3">
          <Show
            when={showResults()}
            fallback={
              <div class="flex flex-col gap-2">
                <For each={p().options}>
                  {(opt) => {
                    const isSelected = () => selectedIds().includes(opt.id);
                    return (
                      <button
                        type="button"
                        disabled={voting()}
                        onClick={() => {
                          if (p().pollType === 'multiplechoice') {
                            toggleMultiOption(opt.id);
                          } else {
                            void submitVote([opt.id]);
                          }
                        }}
                        class={`w-full text-left px-3 py-2 rounded-lg border text-sm font-medium transition flex items-center justify-between gap-2 disabled:opacity-50 ${
                          isSelected()
                            ? 'border-violet-500 bg-violet-500/15 text-violet-700 dark:text-violet-200'
                            : 'border-zinc-200 dark:border-zinc-800 bg-white dark:bg-zinc-900 text-zinc-800 dark:text-zinc-200 hover:border-violet-400 dark:hover:border-violet-500/70'
                        }`}
                      >
                        <span class="break-words">{opt.label}</span>
                        <Show when={p().pollType === 'multiplechoice'}>
                          <span
                            class={`w-4 h-4 rounded border shrink-0 flex items-center justify-center ${
                              isSelected()
                                ? 'bg-violet-600 border-violet-600 text-white'
                                : 'border-zinc-300 dark:border-zinc-700'
                            }`}
                          >
                            <Show when={isSelected()}>
                              <Check size={12} />
                            </Show>
                          </span>
                        </Show>
                      </button>
                    );
                  }}
                </For>

                <Show when={p().pollType === 'multiplechoice'}>
                  <button
                    type="button"
                    disabled={voting() || selectedIds().length === 0}
                    onClick={() => void submitVote(selectedIds())}
                    class="mt-1 w-full py-2 rounded-lg bg-violet-600 hover:bg-violet-500 disabled:opacity-40 text-white text-xs font-semibold flex items-center justify-center gap-1.5 transition"
                  >
                    <Show when={voting()}>
                      <Loader2 size={13} class="animate-spin" />
                    </Show>
                    <span>{voting() ? t('poll.voting') : t('poll.submitVote')}</span>
                  </button>
                </Show>
              </div>
            }
          >
            <div class="flex flex-col gap-2">
              <For each={p().options}>
                {(opt) => {
                  const count = () => tally().counts[opt.id] ?? 0;
                  const pct = () => {
                    const total = tally().totalVoters;
                    return total > 0 ? Math.round((count() / total) * 100) : 0;
                  };
                  const votedForThis = () => tally().myVotes.includes(opt.id);

                  return (
                    <div
                      class={`relative overflow-hidden rounded-lg border px-3 py-2 text-sm ${
                        votedForThis()
                          ? 'border-violet-500/70 bg-white dark:bg-zinc-900'
                          : 'border-zinc-200 dark:border-zinc-800 bg-white dark:bg-zinc-900'
                      }`}
                    >
                      <div
                        class={`absolute inset-y-0 left-0 transition-all duration-300 ${
                          votedForThis()
                            ? 'bg-violet-500/20 dark:bg-violet-500/25'
                            : 'bg-zinc-200/70 dark:bg-zinc-800/80'
                        }`}
                        style={{ width: `${pct()}%` }}
                        aria-hidden="true"
                      />
                      <div class="relative flex items-center justify-between gap-2">
                        <span class="flex items-center gap-1.5 min-w-0 font-medium text-zinc-900 dark:text-zinc-100">
                          <Show when={votedForThis()}>
                            <Check size={14} class="shrink-0 text-violet-600 dark:text-violet-400" />
                          </Show>
                          <span class="break-words">{opt.label}</span>
                        </span>
                        <span class="shrink-0 text-xs tabular-nums text-zinc-600 dark:text-zinc-300 font-medium">
                          {pct()}% ({count()})
                        </span>
                      </div>
                    </div>
                  );
                }}
              </For>
            </div>
          </Show>

          <div class="mt-2.5 flex items-center justify-between gap-2 text-[11px] text-zinc-500 dark:text-zinc-400">
            <div class="flex items-center flex-wrap gap-x-2 gap-y-0.5">
              <span>{t('poll.votesCount', { count: tally().totalVoters })}</span>
              <Show when={p().pollType === 'multiplechoice'}>
                <span>· {t('poll.multipleChoice')}</span>
              </Show>
              <Show when={p().endsAt !== undefined}>
                <span>
                  ·{' '}
                  {isEnded()
                    ? t('poll.ended')
                    : t('poll.endsAt', { time: formatFullDateTime(p().endsAt!) })}
                </span>
              </Show>
            </div>

            <div class="flex items-center gap-2 shrink-0">
              <Show when={canVote() && !hasVoted()}>
                <button
                  type="button"
                  onClick={() => setForceShowResults((v) => !v)}
                  class="hover:underline text-violet-600 dark:text-violet-400"
                >
                  {forceShowResults() ? t('poll.backToVote') : t('poll.showResults')}
                </button>
              </Show>
              <button
                type="button"
                onClick={() => void refreshResults()}
                class="p-1 rounded hover:bg-zinc-200 dark:hover:bg-zinc-800 text-zinc-500"
                aria-label={t('poll.refreshResults')}
                title={t('poll.refreshResults')}
              >
                <RefreshCw size={12} class={loading() ? 'animate-spin' : ''} />
              </button>
            </div>
          </div>
        </div>
      )}
    </Show>
  );
}
