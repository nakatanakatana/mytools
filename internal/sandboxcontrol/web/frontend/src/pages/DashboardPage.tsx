import { useLocation } from '@solidjs/router';
import { Show, createEffect, createMemo, createSignal, onSettled } from 'solid-js';
import {
  deleteCheckpoint,
  deleteMCPGrant,
  fetchDashboard,
  sandboxAction,
  triggerCronJob,
} from '../api';
import { DurableTab } from '../components/DurableTab';
import { EphemeralTab } from '../components/EphemeralTab';
import { PersistentTab } from '../components/PersistentTab';
import { SettingsTab } from '../components/SettingsTab';
import type { DashboardData, DashboardTab } from '../types';

const TABS: DashboardTab[] = ['durable', 'persistent', 'ephemeral', 'settings'];

function parseTab(raw: string | null): DashboardTab {
  switch ((raw ?? '').toLowerCase().trim()) {
    case 'durable':
    case 'persistent':
    case 'ephemeral':
    case 'settings':
      return (raw ?? '').toLowerCase().trim() as DashboardTab;
    default:
      return 'durable';
  }
}

export function DashboardPage() {
  const location = useLocation();
  const initialParams = new URLSearchParams(location.search);

  const [activeTab, setActiveTab] = createSignal<DashboardTab>(parseTab(initialParams.get('tab')));
  const [data, setData] = createSignal<DashboardData | null>(null);
  const [loading, setLoading] = createSignal(true);
  const [flashMsg, setFlashMsg] = createSignal(initialParams.get('msg') ?? '');
  const [flashErr, setFlashErr] = createSignal(initialParams.get('err') ?? '');
  const [busyKey, setBusyKey] = createSignal<string | null>(null);
  const [busyCronJob, setBusyCronJob] = createSignal<string | null>(null);

  const persistentSandboxes = createMemo(() =>
    (data()?.sandboxes ?? []).filter((sb) => sb.persistent),
  );
  const ephemeralSandboxes = createMemo(() =>
    (data()?.sandboxes ?? []).filter((sb) => !sb.persistent),
  );

  async function reload() {
    setLoading(true);
    try {
      const next = await fetchDashboard();
      setData(next);
    } catch (err) {
      setFlashErr(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }

  onSettled(() => {
    document.title = 'sandbox-control';
    void reload();
  });

  createEffect(
    () => location.search,
    (search) => {
      const params = new URLSearchParams(search);
      const tabParam = params.get('tab');
      if (tabParam) setActiveTab(parseTab(tabParam));
    },
  );

  function selectTab(tab: DashboardTab, btnEl?: HTMLElement | null) {
    setActiveTab(tab);
    if (btnEl && typeof btnEl.scrollIntoView === 'function') {
      btnEl.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    }
    const url = new URL(window.location.href);
    url.searchParams.set('tab', tab);
    url.searchParams.delete('msg');
    url.searchParams.delete('err');
    window.history.replaceState({}, '', url.toString());
  }

  function onTabKeyDown(e: KeyboardEvent, idx: number) {
    if (e.key !== 'ArrowRight' && e.key !== 'ArrowLeft' && e.key !== 'Home' && e.key !== 'End') {
      return;
    }
    e.preventDefault();
    let nextIdx = idx;
    if (e.key === 'ArrowRight') nextIdx = (idx + 1) % TABS.length;
    else if (e.key === 'ArrowLeft') nextIdx = (idx - 1 + TABS.length) % TABS.length;
    else if (e.key === 'Home') nextIdx = 0;
    else if (e.key === 'End') nextIdx = TABS.length - 1;

    const nextTab = TABS[nextIdx];
    const targetBtn = document.getElementById(`tab-${nextTab}`);
    targetBtn?.focus();
    selectTab(nextTab, targetBtn);
  }

  function showSuccess(msg: string) {
    setFlashErr('');
    setFlashMsg(msg);
  }

  function showError(msg: string) {
    setFlashMsg('');
    setFlashErr(msg);
  }

  async function handleSandboxAction(
    name: string,
    action: 'suspend' | 'resume' | 'delete' | 'checkpoint',
  ) {
    setBusyKey(`sb:${name}`);
    try {
      const res = await sandboxAction(name, action);
      showSuccess(res.message);
      await reload();
    } catch (err) {
      showError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyKey(null);
    }
  }

  async function handleDeleteCheckpoint(name: string) {
    setBusyKey(`cp:${name}`);
    try {
      const res = await deleteCheckpoint(name);
      showSuccess(res.message);
      await reload();
    } catch (err) {
      showError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyKey(null);
    }
  }

  async function handleRevokeGrant(sandbox: string, provider: string) {
    if (!window.confirm(`Revoke ${provider} grant for ${sandbox}?`)) return;
    try {
      await deleteMCPGrant(sandbox, provider);
      showSuccess(`Revoked ${provider} grant for ${sandbox}`);
      await reload();
    } catch (err) {
      showError(err instanceof Error ? err.message : String(err));
    }
  }

  async function handleTriggerCronJob(name: string) {
    setBusyCronJob(name);
    try {
      const res = await triggerCronJob(name);
      showSuccess(`Triggered CronJob ${res.cronjob} (Job ${res.job_name})`);
      await reload();
    } catch (err) {
      showError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyCronJob(null);
    }
  }

  return (
    <main>
      <header>
        <div>
          <h1>sandbox-control</h1>
          <div class="muted">
            Namespace: <code>{data()?.namespace ?? '...'}</code>
            <Show when={data()?.user_login}>
              {' '}
              · User: <code>{data()?.user_login}</code>
            </Show>
          </div>
        </div>
        <div class="actions">
          <button type="button" onClick={() => void reload()} disabled={loading()}>
            {loading() ? 'Refreshing...' : 'Refresh'}
          </button>
          <a class="btn" href="/runs">
            Runs
          </a>
        </div>
      </header>

      <div class="tabs" role="tablist" aria-label="Workspace modes">
        <button
          type="button"
          id="tab-durable"
          role="tab"
          class="tab-btn"
          aria-selected={activeTab() === 'durable' ? 'true' : 'false'}
          tabindex={activeTab() === 'durable' ? 0 : -1}
          onClick={(e) => selectTab('durable', e.currentTarget)}
          onKeyDown={(e) => onTabKeyDown(e, 0)}
        >
          Durable
          <Show
            when={(data()?.pending_approvals.length ?? 0) > 0}
            fallback={<span class="tab-count">{data()?.runs.length ?? 0}</span>}
          >
            <span class="tab-count warn">{data()?.pending_approvals.length} pending</span>
          </Show>
        </button>

        <button
          type="button"
          id="tab-persistent"
          role="tab"
          class="tab-btn"
          aria-selected={activeTab() === 'persistent' ? 'true' : 'false'}
          tabindex={activeTab() === 'persistent' ? 0 : -1}
          onClick={(e) => selectTab('persistent', e.currentTarget)}
          onKeyDown={(e) => onTabKeyDown(e, 1)}
        >
          Persistent <span class="tab-count">{persistentSandboxes().length}</span>
        </button>

        <button
          type="button"
          id="tab-ephemeral"
          role="tab"
          class="tab-btn"
          aria-selected={activeTab() === 'ephemeral' ? 'true' : 'false'}
          tabindex={activeTab() === 'ephemeral' ? 0 : -1}
          onClick={(e) => selectTab('ephemeral', e.currentTarget)}
          onKeyDown={(e) => onTabKeyDown(e, 2)}
        >
          Ephemeral <span class="tab-count">{ephemeralSandboxes().length}</span>
        </button>

        <button
          type="button"
          id="tab-settings"
          role="tab"
          class="tab-btn"
          aria-selected={activeTab() === 'settings' ? 'true' : 'false'}
          tabindex={activeTab() === 'settings' ? 0 : -1}
          onClick={(e) => selectTab('settings', e.currentTarget)}
          onKeyDown={(e) => onTabKeyDown(e, 3)}
        >
          Settings
        </button>
      </div>

      <Show when={flashErr()}>
        <div class="flash error">{flashErr()}</div>
      </Show>
      <Show when={flashMsg()}>
        <div class="flash ok">{flashMsg()}</div>
      </Show>

      <Show when={data()} fallback={<div class="card muted">Loading dashboard...</div>}>
        {(d) => (
          <>
            <section
              role="tabpanel"
              aria-labelledby="tab-durable"
              hidden={activeTab() !== 'durable'}
            >
              <DurableTab
                data={d()}
                busyCronJob={busyCronJob()}
                onTriggerCronJob={handleTriggerCronJob}
                onError={showError}
              />
            </section>

            <section
              role="tabpanel"
              aria-labelledby="tab-persistent"
              hidden={activeTab() !== 'persistent'}
            >
              <PersistentTab
                data={d()}
                sandboxes={persistentSandboxes()}
                busyKey={busyKey()}
                onSandboxAction={handleSandboxAction}
                onDeleteCheckpoint={handleDeleteCheckpoint}
                onRevokeGrant={handleRevokeGrant}
                onSuccess={(msg) => {
                  showSuccess(msg);
                  void reload();
                }}
                onError={showError}
              />
            </section>

            <section
              role="tabpanel"
              aria-labelledby="tab-ephemeral"
              hidden={activeTab() !== 'ephemeral'}
            >
              <EphemeralTab
                data={d()}
                sandboxes={ephemeralSandboxes()}
                busyKey={busyKey()}
                onSandboxAction={handleSandboxAction}
                onRevokeGrant={handleRevokeGrant}
                onSuccess={(msg) => {
                  showSuccess(msg);
                  void reload();
                }}
                onError={showError}
              />
            </section>

            <section
              role="tabpanel"
              aria-labelledby="tab-settings"
              hidden={activeTab() !== 'settings'}
            >
              <SettingsTab
                data={d()}
                onRefresh={() => void reload()}
                onSuccess={showSuccess}
                onError={showError}
              />
            </section>
          </>
        )}
      </Show>
    </main>
  );
}
