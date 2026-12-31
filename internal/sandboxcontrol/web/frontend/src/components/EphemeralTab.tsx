import { For, Show, createSignal } from 'solid-js';
import { createSandbox } from '../api';
import type { DashboardData, SandboxInfo } from '../types';
import { SandboxTable } from './SandboxTable';

interface EphemeralTabProps {
  data: DashboardData;
  sandboxes: SandboxInfo[];
  busyKey: string | null;
  onSandboxAction: (name: string, action: 'suspend' | 'resume' | 'delete' | 'checkpoint') => void;
  onRevokeGrant: (sandbox: string, provider: string) => void;
  onSuccess: (msg: string) => void;
  onError: (msg: string) => void;
}

export function EphemeralTab(props: EphemeralTabProps) {
  const [name, setName] = createSignal('');
  const [ttl, setTtl] = createSignal('2h');
  const [piPreset, setPiPreset] = createSignal('');
  const [piSkills, setPiSkills] = createSignal('');
  const [creating, setCreating] = createSignal(false);

  async function handleCreate(e: SubmitEvent) {
    e.preventDefault();
    if (creating()) return;
    setCreating(true);
    try {
      const skills = piSkills()
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean);
      const res = await createSandbox({
        name: name().trim() || undefined,
        template: props.data.ephemeral_template,
        ttl: ttl().trim() || undefined,
        pi_preset: piPreset() || undefined,
        pi_skills: skills.length > 0 ? skills : undefined,
      });
      setName('');
      setPiSkills('');
      props.onSuccess(res.message);
    } catch (err) {
      props.onError(String(err instanceof Error ? err.message : err));
    } finally {
      setCreating(false);
    }
  }

  return (
    <div>
      <section class="cards">
        <Show
          when={props.data.warm_pools.length > 0}
          fallback={
            <div class="card">
              <div class="muted">WarmPools</div>
              <div class="metric">0</div>
              <div class="muted">No SandboxWarmPool found</div>
            </div>
          }
        >
          <For each={props.data.warm_pools}>
            {(wp) => (
              <div class="card">
                <div class="muted">WarmPool: {wp.name}</div>
                <div class="metric">
                  {wp.readyReplicas} / {wp.desiredReplicas}
                </div>
                <div class="muted">
                  Template: <code>{wp.templateName}</code> (current: {wp.currentReplicas})
                </div>
              </div>
            )}
          </For>
        </Show>
        <div class="card">
          <div class="muted">Active Ephemeral Sandboxes</div>
          <div class="metric">{props.sandboxes.length}</div>
          <div class="muted">Claims: {props.data.claims.length}</div>
        </div>
      </section>

      <h2>Create Ephemeral Sandbox (Short-lived)</h2>
      <form class="create" onSubmit={handleCreate}>
        <label>
          Name (DNS-1123, optional)
          <input
            value={name()}
            onInput={(e) => setName(e.currentTarget.value)}
            placeholder="auto-generated if empty"
            pattern="[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?"
          />
        </label>
        <label>
          TTL (e.g. 30m, 2h)
          <input value={ttl()} onInput={(e) => setTtl(e.currentTarget.value)} placeholder="2h" />
        </label>
        <label>
          Pi Preset (AGENTS.md)
          <select value={piPreset()} onChange={(e) => setPiPreset(e.currentTarget.value)}>
            <option value="">default</option>
            <option value="infra-ops">infra-ops</option>
            <option value="code-review">code-review</option>
          </select>
        </label>
        <label>
          Pi Skills (comma-separated)
          <input
            value={piSkills()}
            onInput={(e) => setPiSkills(e.currentTarget.value)}
            placeholder="e.g. k8s-debug,git-review"
          />
        </label>
        <div>
          <button type="submit" class="primary" disabled={creating()}>
            {creating() ? 'Creating...' : 'Create Ephemeral Sandbox'}
          </button>
        </div>
      </form>

      <h2>Ephemeral Sandboxes</h2>
      <SandboxTable
        label="Ephemeral Sandboxes"
        emptyText="No ephemeral sandboxes running."
        sandboxes={props.sandboxes}
        openCodePort={props.data.opencode_port}
        agentStatuses={props.data.agent_statuses}
        sandboxGrants={props.data.sandbox_grants}
        showClaim={true}
        busyKey={props.busyKey}
        onAction={props.onSandboxAction}
        onRevokeGrant={props.onRevokeGrant}
      />

      <details class="section-toggle">
        <summary>SandboxClaims ({props.data.claims.length})</summary>
        <div class="table-wrapper" tabindex={0} role="region" aria-label="SandboxClaims">
          <table>
            <thead>
              <tr>
                <th>Claim</th>
                <th>WarmPool</th>
                <th>Bound Sandbox</th>
                <th>Ready</th>
                <th>Actions</th>
              </tr>
            </thead>
            <tbody>
              <Show
                when={props.data.claims.length > 0}
                fallback={
                  <tr>
                    <td colspan={5} class="muted">
                      No SandboxClaims.
                    </td>
                  </tr>
                }
              >
                <For each={props.data.claims}>
                  {(claim) => (
                    <tr>
                      <td data-label="Claim">
                        <code>{claim.name}</code>
                      </td>
                      <td data-label="WarmPool">
                        <code>{claim.warmPoolName}</code>
                      </td>
                      <td data-label="Bound Sandbox">
                        <code>{claim.sandboxName || '-'}</code>
                      </td>
                      <td data-label="Ready">
                        <span class={`badge ${claim.ready ? 'Ready' : 'Starting'}`}>
                          {claim.ready ? 'Ready' : claim.reason || 'Pending'}
                        </span>
                      </td>
                      <td data-label="Actions">
                        <button
                          type="button"
                          class="danger"
                          disabled={props.busyKey === `sb:${claim.name}`}
                          onClick={() => {
                            if (window.confirm(`Delete claim ${claim.name}?`)) {
                              props.onSandboxAction(claim.name, 'delete');
                            }
                          }}
                        >
                          Delete
                        </button>
                      </td>
                    </tr>
                  )}
                </For>
              </Show>
            </tbody>
          </table>
        </div>
      </details>
    </div>
  );
}
