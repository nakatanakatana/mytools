import { For, Show, createEffect, createSignal, onSettled } from 'solid-js';
import {
  clearPreview,
  fetchGitHubStatus,
  fetchVAPIDPublicKey,
  putMCPGrant,
  revokeGitHubLogin,
  startGitHubLogin,
  subscribePush,
  unsubscribePush,
} from '../api';
import type { DashboardData, GitHubFlowStatus } from '../types';

function urlBase64ToUint8Array(base64String: string): Uint8Array<ArrayBuffer> {
  const padding = '='.repeat((4 - (base64String.length % 4)) % 4);
  const base64 = (base64String + padding).replace(/-/g, '+').replace(/_/g, '/');
  const raw = atob(base64);
  const buffer = new ArrayBuffer(raw.length);
  const out = new Uint8Array(buffer);
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
  return out;
}

interface SettingsTabProps {
  data: DashboardData;
  onRefresh: () => void;
  onSuccess: (msg: string) => void;
  onError: (msg: string) => void;
}

export function SettingsTab(props: SettingsTabProps) {
  const defaultSandbox = () => props.data.sandboxes[0]?.name ?? '';

  // Push notifications
  const [pushLabel, setPushLabel] = createSignal('Enable Push');
  const [pushDisabled, setPushDisabled] = createSignal(false);

  // GitHub Device Flow
  const [ghSandbox, setGhSandbox] = createSignal('');
  const [ghFlow, setGhFlow] = createSignal<GitHubFlowStatus | null>(
    props.data.github_auth?.flow ?? null,
  );
  const [ghMessage, setGhMessage] = createSignal('');

  // MCP Grant form
  const [grantSandbox, setGrantSandbox] = createSignal('');
  const [grantProvider, setGrantProvider] = createSignal('grafana');
  const [grantProfile, setGrantProfile] = createSignal('read-only');
  const [grantRepos, setGrantRepos] = createSignal('');
  const [grantGcpSa, setGrantGcpSa] = createSignal('');
  const [grantRefresh, setGrantRefresh] = createSignal('');
  const [grantAccess, setGrantAccess] = createSignal('');
  const [grantStatus, setGrantStatus] = createSignal('');
  const [grantSubmitting, setGrantSubmitting] = createSignal(false);

  createEffect(
    () => defaultSandbox(),
    (sb) => {
      if (sb) {
        if (!ghSandbox()) setGhSandbox(sb);
        if (!grantSandbox()) setGrantSandbox(sb);
      }
    },
  );

  async function refreshPushButton() {
    if (!('serviceWorker' in navigator) || !('PushManager' in window)) {
      setPushLabel('Push Unsupported');
      setPushDisabled(true);
      return;
    }
    try {
      const reg = await navigator.serviceWorker.getRegistration('/');
      const sub = reg ? await reg.pushManager.getSubscription() : null;
      setPushLabel(sub ? 'Push: ON (Disable)' : 'Enable Push');
    } catch {
      // ignore
    }
  }

  onSettled(() => {
    if (props.data.push_enabled) {
      void refreshPushButton();
    }
  });

  // Poll GitHub device flow while pending
  createEffect(
    () => ghFlow()?.state === 'pending',
    (pending) => {
      if (!pending) return;
      const timer = window.setInterval(async () => {
        try {
          const snap = await fetchGitHubStatus();
          setGhFlow(snap.flow);
          if (snap.flow.state === 'completed') {
            window.clearInterval(timer);
            props.onSuccess('GitHub Device Flow completed');
            props.onRefresh();
          } else if (snap.flow.state === 'failed' || snap.flow.state === 'idle') {
            window.clearInterval(timer);
          }
        } catch {
          // ignore transient poll errors
        }
      }, 2000);
      return () => window.clearInterval(timer);
    },
  );

  async function handleTogglePush() {
    if (!('serviceWorker' in navigator) || !('PushManager' in window)) {
      props.onError('Web Push is not supported in this browser.');
      return;
    }
    setPushDisabled(true);
    try {
      const reg = await navigator.serviceWorker.register('/sw.js', { scope: '/' });
      await navigator.serviceWorker.ready;
      const existing = await reg.pushManager.getSubscription();
      if (existing) {
        await unsubscribePush(existing.endpoint);
        await existing.unsubscribe();
        await refreshPushButton();
        return;
      }
      const perm = await Notification.requestPermission();
      if (perm !== 'granted') {
        props.onError('Notification permission was not granted.');
        return;
      }
      const { public_key: pubKey } = await fetchVAPIDPublicKey();
      const sub = await reg.pushManager.subscribe({
        userVisibleOnly: true,
        applicationServerKey: urlBase64ToUint8Array(pubKey),
      });
      await subscribePush(sub.toJSON());
      await refreshPushButton();
    } catch (err) {
      props.onError(`Push setup error: ${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setPushDisabled(false);
    }
  }

  async function handleClearPreview() {
    try {
      const res = await clearPreview();
      props.onSuccess(res.message);
      props.onRefresh();
    } catch (err) {
      props.onError(String(err instanceof Error ? err.message : err));
    }
  }

  async function handleStartGitHubFlow() {
    const sb = ghSandbox();
    if (!sb) {
      setGhFlow({ state: 'failed', error: 'Select a sandbox first' });
      return;
    }
    setGhMessage('Starting GitHub Device Flow...');
    try {
      const flow = await startGitHubLogin(sb);
      setGhMessage('');
      setGhFlow(flow);
    } catch (err) {
      setGhMessage('');
      setGhFlow({
        state: 'failed',
        error: err instanceof Error ? err.message : String(err),
      });
    }
  }

  async function handleRevokeGitHub() {
    const sb = ghSandbox();
    if (!sb) {
      setGhFlow({ state: 'failed', error: 'Select a sandbox first' });
      return;
    }
    try {
      await revokeGitHubLogin(sb);
      setGhFlow({ state: 'idle' });
      setGhMessage(`Revoked GitHub grant for ${sb}`);
      props.onRefresh();
    } catch (err) {
      setGhFlow({
        state: 'failed',
        error: err instanceof Error ? err.message : String(err),
      });
    }
  }

  function handleSlackOAuth() {
    const sb = grantSandbox();
    if (!sb) {
      props.onError('Select a sandbox first.');
      return;
    }
    window.location.href = `/_control/slack/login?sandbox=${encodeURIComponent(sb)}&profile=${encodeURIComponent(grantProfile())}`;
  }

  async function handleGrantSubmit(e: SubmitEvent) {
    e.preventDefault();
    const sb = grantSandbox();
    const provider = grantProvider();
    if (!sb || !provider || grantSubmitting()) {
      setGrantStatus('Select a sandbox and provider first.');
      return;
    }
    const body: Record<string, unknown> = { profile: grantProfile() };
    if (provider === 'github') {
      const repos = grantRepos()
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean);
      if (repos.length > 0) body.repositories = repos;
    } else if (provider === 'gcp') {
      const sa = grantGcpSa().trim();
      if (sa) body.gcp_sa = sa;
    } else if (provider === 'slack') {
      const refresh = grantRefresh().trim();
      const access = grantAccess().trim();
      if (refresh || access) {
        const oauth: Record<string, string> = {};
        if (refresh) oauth.refresh_token = refresh;
        if (access) oauth.access_token = access;
        body.oauth = oauth;
      }
    }
    setGrantSubmitting(true);
    setGrantStatus(`Granting ${provider} to ${sb}...`);
    try {
      await putMCPGrant(sb, provider, body);
      setGrantStatus('');
      props.onSuccess(`Granted ${provider} (${grantProfile()}) to ${sb}`);
      props.onRefresh();
    } catch (err) {
      setGrantStatus(`Error: ${err instanceof Error ? err.message : String(err)}`);
    } finally {
      setGrantSubmitting(false);
    }
  }

  return (
    <div>
      <section class="cards">
        <Show when={props.data.push_enabled}>
          <div class="card">
            <div class="muted">Web Push Notifications</div>
            <div class="actions" style={{ 'margin-top': '0.6rem' }}>
              <button
                type="button"
                class="primary"
                disabled={pushDisabled()}
                onClick={handleTogglePush}
              >
                {pushLabel()}
              </button>
            </div>
            <div class="muted" style={{ 'margin-top': '0.5rem' }}>
              Receive browser notifications for Mode B approval requests and completed runs.
            </div>
          </div>
        </Show>

        <div class="card">
          <div class="muted">Preview &amp; API</div>
          <div class="actions" style={{ 'margin-top': '0.6rem' }}>
            <Show when={props.data.active_preview}>
              <button type="button" onClick={handleClearPreview}>
                Clear Preview ({props.data.active_preview})
              </button>
            </Show>
            <a class="btn" href="/_control/api/overview" target="_blank" rel="noopener">
              Overview JSON
            </a>
            <a class="btn" href="/_control/api/runs" target="_blank" rel="noopener">
              Runs JSON
            </a>
            <a class="btn" href="/_control/api/cronjobs" target="_blank" rel="noopener">
              CronJobs JSON
            </a>
          </div>
        </div>

        <Show when={props.data.github_auth?.device_flow_enabled}>
          <div class="card">
            <div class="muted">GitHub Auth (Device Flow → credential-broker)</div>
            <div class="actions" style={{ 'margin-top': '0.6rem' }}>
              <select
                aria-label="Target sandbox"
                value={ghSandbox()}
                onChange={(e) => setGhSandbox(e.currentTarget.value)}
              >
                <Show
                  when={props.data.sandboxes.length > 0}
                  fallback={<option value="">(no sandbox)</option>}
                >
                  <For each={props.data.sandboxes}>
                    {(sb) => <option value={sb.name}>{sb.name}</option>}
                  </For>
                </Show>
              </select>
              <button type="button" class="primary" onClick={handleStartGitHubFlow}>
                GitHub Login
              </button>
              <button type="button" onClick={handleRevokeGitHub}>
                Revoke
              </button>
            </div>
            <div class="muted" style={{ 'margin-top': '0.5rem' }}>
              <Show when={ghMessage()}>{ghMessage()}</Show>
              <Show when={ghFlow()?.state === 'pending'}>
                Sandbox: <code>{ghFlow()?.sandbox_id || ghSandbox()}</code> · Code:{' '}
                <strong>
                  <code>{ghFlow()?.user_code}</code>
                </strong>{' '}
                ·{' '}
                <a
                  href={ghFlow()?.verification_uri || 'https://github.com/login/device'}
                  target="_blank"
                  rel="noopener"
                >
                  {ghFlow()?.verification_uri || 'https://github.com/login/device'}
                </a>{' '}
                (waiting for authorization...)
              </Show>
              <Show when={ghFlow()?.state === 'failed'}>
                <span style={{ color: 'var(--danger)' }}>
                  {ghFlow()?.error || 'Device Flow failed'}
                </span>
              </Show>
            </div>
          </div>
        </Show>
      </section>

      <h2>MCP Grants (credential-broker)</h2>
      <form class="create" onSubmit={handleGrantSubmit}>
        <label>
          Sandbox
          <select
            required
            value={grantSandbox()}
            onChange={(e) => setGrantSandbox(e.currentTarget.value)}
          >
            <Show
              when={props.data.sandboxes.length > 0}
              fallback={<option value="">(no sandbox)</option>}
            >
              <For each={props.data.sandboxes}>
                {(sb) => <option value={sb.name}>{sb.name}</option>}
              </For>
            </Show>
          </select>
        </label>
        <label>
          Provider
          <select
            value={grantProvider()}
            onChange={(e) => setGrantProvider(e.currentTarget.value)}
          >
            <option value="grafana">grafana (keyless read-only)</option>
            <option value="github">github (App / Device Flow)</option>
            <option value="gcp">gcp (WIF)</option>
            <option value="slack">slack (OAuth)</option>
          </select>
        </label>
        <label>
          Profile
          <select value={grantProfile()} onChange={(e) => setGrantProfile(e.currentTarget.value)}>
            <option value="read-only">read-only</option>
            <option value="default">default</option>
            <option value="write">write</option>
          </select>
        </label>

        <Show when={grantProvider() === 'github'}>
          <label>
            Repositories (comma-separated, optional)
            <input
              value={grantRepos()}
              onInput={(e) => setGrantRepos(e.currentTarget.value)}
              placeholder="owner/repo1,owner/repo2"
            />
          </label>
        </Show>

        <Show when={grantProvider() === 'gcp'}>
          <label>
            GCP Service Account (optional)
            <input
              value={grantGcpSa()}
              onInput={(e) => setGrantGcpSa(e.currentTarget.value)}
              placeholder="sa@project.iam.gserviceaccount.com"
            />
          </label>
        </Show>

        <Show when={grantProvider() === 'slack'}>
          <label>
            OAuth Refresh Token (Slack)
            <input
              type="password"
              value={grantRefresh()}
              onInput={(e) => setGrantRefresh(e.currentTarget.value)}
              placeholder="xoxe-1-..."
            />
          </label>
          <label>
            OAuth Access Token (optional)
            <input
              type="password"
              value={grantAccess()}
              onInput={(e) => setGrantAccess(e.currentTarget.value)}
              placeholder="xoxe.xoxp-..."
            />
          </label>
        </Show>

        <div class="actions">
          <button type="submit" class="primary" disabled={grantSubmitting()}>
            {grantSubmitting() ? 'Granting...' : 'Grant MCP'}
          </button>
          <Show when={props.data.slack_auth_enabled && grantProvider() === 'slack'}>
            <button type="button" class="primary" onClick={handleSlackOAuth}>
              Slack Login (OAuth)
            </button>
          </Show>
        </div>

        <Show when={grantStatus()}>
          <div class="muted full-row">{grantStatus()}</div>
        </Show>
      </form>
    </div>
  );
}
