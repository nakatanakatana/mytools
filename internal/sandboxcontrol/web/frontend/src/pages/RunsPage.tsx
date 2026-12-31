import { useLocation } from '@solidjs/router';
import { For, Show, createSignal, onSettled } from 'solid-js';
import { fetchCronJobs, fetchDashboard, fetchRuns, triggerCronJob } from '../api';
import { CronJobsTable } from '../components/CronJobsTable';
import { LocalTime } from '../components/LocalTime';
import type { CronJobInfo, Run } from '../types';

export function RunsPage() {
  const location = useLocation();
  const initialParams = new URLSearchParams(location.search);

  const [runs, setRuns] = createSignal<Run[]>([]);
  const [cronJobs, setCronJobs] = createSignal<CronJobInfo[]>([]);
  const [userLogin, setUserLogin] = createSignal('');
  const [openCodePort, setOpenCodePort] = createSignal(4096);
  const [loading, setLoading] = createSignal(true);
  const [busyCronJob, setBusyCronJob] = createSignal<string | null>(null);
  const [flashMsg, setFlashMsg] = createSignal(initialParams.get('msg') ?? '');
  const [flashErr, setFlashErr] = createSignal(initialParams.get('err') ?? '');

  async function reload() {
    setLoading(true);
    try {
      const [runsRes, cjRes, dashRes] = await Promise.all([
        fetchRuns(),
        fetchCronJobs(),
        fetchDashboard().catch(() => null),
      ]);
      setRuns(runsRes.runs ?? []);
      setCronJobs(cjRes.cronjobs ?? []);
      if (dashRes) {
        setUserLogin(dashRes.user_login);
        setOpenCodePort(dashRes.opencode_port);
      }
    } catch (err) {
      setFlashErr(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }

  onSettled(() => {
    document.title = 'Automation Runs — sandbox-control';
    void reload();
  });

  async function handleTrigger(name: string) {
    setBusyCronJob(name);
    try {
      const res = await triggerCronJob(name);
      setFlashErr('');
      setFlashMsg(`Triggered CronJob ${res.cronjob} (Job ${res.job_name})`);
      await reload();
    } catch (err) {
      setFlashMsg('');
      setFlashErr(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyCronJob(null);
    }
  }

  return (
    <main>
      <header>
        <div>
          <h1>Automation Runs</h1>
          <Show when={userLogin()}>
            <div class="muted">
              User: <code>{userLogin()}</code>
            </div>
          </Show>
        </div>
        <div class="actions">
          <a class="btn" href="/_control">
            Dashboard
          </a>
          <button type="button" onClick={() => void reload()} disabled={loading()}>
            {loading() ? 'Refreshing...' : 'Refresh'}
          </button>
          <a class="btn" href="/_control/api/runs" target="_blank" rel="noopener">
            JSON
          </a>
        </div>
      </header>

      <Show when={flashMsg()}>
        <div class="flash ok">{flashMsg()}</div>
      </Show>
      <Show when={flashErr()}>
        <div class="flash error">{flashErr()}</div>
      </Show>

      <CronJobsTable
        cronJobs={cronJobs()}
        timeStyle="full"
        busyCronJob={busyCronJob()}
        onTrigger={handleTrigger}
      />

      <h2>Recent Runs</h2>
      <div class="table-wrapper" tabindex={0} role="region" aria-label="Recent Runs">
        <table>
          <thead>
            <tr>
              <th>Run ID</th>
              <th>Status</th>
              <th>Severity</th>
              <th>Title</th>
              <th>Rule / Source</th>
              <th>Sandbox</th>
              <th>Created</th>
            </tr>
          </thead>
          <tbody>
            <Show
              when={!loading() || runs().length > 0}
              fallback={
                <tr>
                  <td colspan={7} class="muted">
                    Loading runs...
                  </td>
                </tr>
              }
            >
              <Show
                when={runs().length > 0}
                fallback={
                  <tr>
                    <td colspan={7} class="muted">
                      No automation runs recorded yet.
                    </td>
                  </tr>
                }
              >
                <For each={runs()}>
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
                      <td data-label="Severity">
                        <span class={`badge ${run.severity}`}>{run.severity}</span>
                      </td>
                      <td data-label="Title">
                        <a href={`/runs/${encodeURIComponent(run.id)}`}>{run.title}</a>
                      </td>
                      <td data-label="Rule / Source">
                        <code>{run.rule_name}</code>
                        <div class="muted">{run.source}</div>
                      </td>
                      <td data-label="Sandbox">
                        <Show when={run.sandbox_name} fallback={<span class="muted">-</span>}>
                          <a
                            href={`/preview/${encodeURIComponent(run.sandbox_name!)}/${openCodePort()}/`}
                            target="_blank"
                            rel="noopener"
                          >
                            <code>{run.sandbox_name}</code>
                          </a>
                        </Show>
                      </td>
                      <td data-label="Created" class="muted">
                        <LocalTime value={run.created_at} style="full" />
                      </td>
                    </tr>
                  )}
                </For>
              </Show>
            </Show>
          </tbody>
        </table>
      </div>
    </main>
  );
}
