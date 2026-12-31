import { useNavigate } from '@solidjs/router';
import { For, Show, createMemo, createSignal } from 'solid-js';
import { startDurableSession } from '../api';
import type { DashboardData } from '../types';
import { isRunCompleted } from '../utils/time';
import { CronJobsTable } from './CronJobsTable';
import { LocalTime } from './LocalTime';

const HIDE_COMPLETED_KEY = 'sandbox_control_hide_completed_runs';

function loadHideCompleted(): boolean {
  try {
    return window.localStorage.getItem(HIDE_COMPLETED_KEY) === '1';
  } catch {
    return false;
  }
}

interface DurableTabProps {
  data: DashboardData;
  busyCronJob: string | null;
  onTriggerCronJob: (name: string) => void;
  onError: (msg: string) => void;
}

export function DurableTab(props: DurableTabProps) {
  const navigate = useNavigate();
  const [title, setTitle] = createSignal('');
  const [preset, setPreset] = createSignal('dev-superpowers');
  const [prompt, setPrompt] = createSignal('');
  const [starting, setStarting] = createSignal(false);

  const [sourceFilter, setSourceFilter] = createSignal('all');
  const [hideCompleted, setHideCompleted] = createSignal(loadHideCompleted());

  const filteredRuns = createMemo(() => {
    const src = sourceFilter();
    const hide = hideCompleted();
    return props.data.runs.filter((r) => {
      if (src !== 'all' && r.source !== src) return false;
      if (hide && isRunCompleted(r.status)) return false;
      return true;
    });
  });

  function toggleHideCompleted(checked: boolean) {
    setHideCompleted(checked);
    try {
      window.localStorage.setItem(HIDE_COMPLETED_KEY, checked ? '1' : '0');
    } catch {
      // ignore storage errors
    }
  }

  async function handleStartChat(e: SubmitEvent) {
    e.preventDefault();
    const p = prompt().trim();
    if (!p || starting()) return;
    setStarting(true);
    try {
      const run = await startDurableSession({
        title: title().trim(),
        preset: preset(),
        prompt: p,
      });
      setTitle('');
      setPrompt('');
      navigate(`/runs/${encodeURIComponent(run.id)}`);
    } catch (err) {
      props.onError(String(err instanceof Error ? err.message : err));
    } finally {
      setStarting(false);
    }
  }

  return (
    <div>
      <Show when={props.data.pending_approvals.length > 0}>
        <div class="flash warn">
          <strong>Pending Approvals ({props.data.pending_approvals.length})</strong>
          <div class="actions" style={{ 'margin-top': '0.5rem' }}>
            <For each={props.data.pending_approvals}>
              {(ap) => (
                <a class="btn primary" href={`/runs/${encodeURIComponent(ap.run_id)}`}>
                  Review {ap.id} (Run {ap.run_id})
                </a>
              )}
            </For>
          </div>
        </div>
      </Show>

      <h2>
        New Durable Chat (<code>pi-durable</code>)
      </h2>
      <Show
        when={props.data.has_durable_runner}
        fallback={
          <div class="card muted">
            <code>pi-durable-runner</code> is not configured on this instance.
          </div>
        }
      >
        <form class="create" onSubmit={handleStartChat}>
          <label>
            Title (optional)
            <input
              value={title()}
              onInput={(e) => setTitle(e.currentTarget.value)}
              placeholder="Auto-derived from first line of prompt"
            />
          </label>
          <label>
            Initial Permissions Preset
            <select value={preset()} onChange={(e) => setPreset(e.currentTarget.value)}>
              <option value="dev-superpowers">
                Superpowers Dev (Design → Plan → Implement → Approval → PR)
              </option>
              <option value="all-readonly">All Read-Only (k8s + Grafana + GitHub)</option>
              <option value="infra-readonly">Infra Read-Only (k8s + Grafana)</option>
              <option value="repo-readonly">Repo Read-Only (GitHub)</option>
              <option value="none">No MCP Grants (Chat only)</option>
            </select>
          </label>
          <label class="full-row">
            Prompt
            <textarea
              rows={3}
              required
              value={prompt()}
              onInput={(e) => setPrompt(e.currentTarget.value)}
              placeholder="Ask a question, investigate an issue, or start a durable task... (history persists in SQLite across restarts)"
            />
          </label>
          <div>
            <button type="submit" class="primary" disabled={starting()}>
              {starting() ? 'Starting...' : 'Start Durable Chat'}
            </button>
          </div>
        </form>
      </Show>

      <h2>Durable Sessions &amp; Automation Runs</h2>
      <div class="filter-bar">
        {(
          [
            ['all', 'All'],
            ['manual', 'Manual Chat'],
            ['alertmanager', 'Alerts'],
            ['github', 'GitHub / Renovate'],
          ] as const
        ).map(([key, label]) => (
          <button
            type="button"
            class={`btn filter-btn${sourceFilter() === key ? ' active' : ''}`}
            onClick={() => setSourceFilter(key)}
          >
            {label}
          </button>
        ))}
        <label class="checkbox-inline">
          <input
            type="checkbox"
            checked={hideCompleted()}
            onChange={(e) => toggleHideCompleted(e.currentTarget.checked)}
          />
          Hide completed
        </label>
      </div>

      <div
        class="table-wrapper"
        tabindex={0}
        role="region"
        aria-label="Durable Sessions and Automation Runs"
      >
        <table>
          <thead>
            <tr>
              <th>Run ID</th>
              <th>Status</th>
              <th>Title</th>
              <th>Source / Rule</th>
              <th>Created</th>
            </tr>
          </thead>
          <tbody>
            <Show
              when={filteredRuns().length > 0}
              fallback={
                <tr>
                  <td colspan={5} class="muted">
                    No durable sessions or automation runs match the current filter.
                  </td>
                </tr>
              }
            >
              <For each={filteredRuns()}>
                {(run) => (
                  <tr>
                    <td data-label="Run ID">
                      <a href={`/runs/${encodeURIComponent(run.id)}`}>
                        <code>{run.id}</code>
                      </a>
                    </td>
                    <td data-label="Status">
                      <span class={`badge ${run.status}`}>{run.status}</span>
                    </td>
                    <td data-label="Title">
                      <a href={`/runs/${encodeURIComponent(run.id)}`}>{run.title}</a>
                    </td>
                    <td data-label="Source / Rule">
                      <code>{run.source}</code> <span class="muted">/ {run.rule_name}</span>
                    </td>
                    <td data-label="Created" class="muted">
                      <LocalTime value={run.created_at} style="short" />
                    </td>
                  </tr>
                )}
              </For>
            </Show>
          </tbody>
        </table>
      </div>

      <CronJobsTable
        cronJobs={props.data.cron_jobs}
        timeStyle="short"
        busyCronJob={props.busyCronJob}
        onTrigger={props.onTriggerCronJob}
      />
    </div>
  );
}
