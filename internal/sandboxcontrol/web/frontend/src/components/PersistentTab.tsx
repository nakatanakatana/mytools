import { For, Show, createSignal } from 'solid-js';
import { createSandbox } from '../api';
import type { DashboardData, SandboxInfo } from '../types';
import { SandboxTable } from './SandboxTable';

interface PersistentTabProps {
  data: DashboardData;
  sandboxes: SandboxInfo[];
  busyKey: string | null;
  onSandboxAction: (name: string, action: 'suspend' | 'resume' | 'delete' | 'checkpoint') => void;
  onDeleteCheckpoint: (name: string) => void;
  onRevokeGrant: (sandbox: string, provider: string) => void;
  onSuccess: (msg: string) => void;
  onError: (msg: string) => void;
}

export function PersistentTab(props: PersistentTabProps) {
  const [name, setName] = createSignal('');
  const [ttl, setTtl] = createSignal('');
  const [checkpoint, setCheckpoint] = createSignal('');
  const [piPreset, setPiPreset] = createSignal('');
  const [piSkills, setPiSkills] = createSignal('');
  const [piExtra, setPiExtra] = createSignal('');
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
        template: props.data.persistent_template,
        ttl: ttl().trim() || undefined,
        checkpoint: checkpoint() || undefined,
        pi_preset: piPreset() || undefined,
        pi_skills: skills.length > 0 ? skills : undefined,
        pi_extra_agents_md: piExtra().trim() || undefined,
      });
      setName('');
      setTtl('');
      setCheckpoint('');
      setPiSkills('');
      setPiExtra('');
      props.onSuccess(res.message);
    } catch (err) {
      props.onError(String(err instanceof Error ? err.message : err));
    } finally {
      setCreating(false);
    }
  }

  function selectFork(cpName: string) {
    setCheckpoint(cpName);
    window.scrollTo({ top: 0, behavior: 'smooth' });
  }

  return (
    <div>
      <h2>Create Persistent Sandbox / Fork from Checkpoint</h2>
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
          TTL (optional, empty = none)
          <input
            value={ttl()}
            onInput={(e) => setTtl(e.currentTarget.value)}
            placeholder="e.g. 24h"
          />
        </label>
        <label>
          Fork from Checkpoint (optional)
          <select value={checkpoint()} onChange={(e) => setCheckpoint(e.currentTarget.value)}>
            <option value="">(fresh 20Gi PVC workspace)</option>
            <For each={props.data.checkpoints}>
              {(cp) => (
                <option value={cp.name}>
                  {cp.name}
                  {cp.sandboxName ? ` (from ${cp.sandboxName})` : ''}
                </option>
              )}
            </For>
          </select>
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
        <label class="full-row">
          Extra AGENTS.md instructions (optional)
          <textarea
            rows={2}
            value={piExtra()}
            onInput={(e) => setPiExtra(e.currentTarget.value)}
            placeholder="Task-specific instructions appended to ~/.pi/agent/AGENTS.md"
          />
        </label>
        <div>
          <button type="submit" class="primary" disabled={creating()}>
            {creating() ? 'Creating...' : 'Create Persistent Sandbox'}
          </button>
        </div>
      </form>

      <h2>Persistent Sandboxes</h2>
      <SandboxTable
        label="Persistent Sandboxes"
        emptyText="No persistent sandboxes running."
        sandboxes={props.sandboxes}
        openCodePort={props.data.opencode_port}
        agentStatuses={props.data.agent_statuses}
        sandboxGrants={props.data.sandbox_grants}
        showCheckpoint={true}
        busyKey={props.busyKey}
        onAction={props.onSandboxAction}
        onRevokeGrant={props.onRevokeGrant}
      />

      <h2>Checkpoints (VolumeSnapshots)</h2>
      <div class="table-wrapper" tabindex={0} role="region" aria-label="Checkpoints">
        <table>
          <thead>
            <tr>
              <th>Name</th>
              <th>Source PVC / Sandbox</th>
              <th>Status</th>
              <th>Size</th>
              <th>Actions</th>
            </tr>
          </thead>
          <tbody>
            <Show
              when={props.data.checkpoints.length > 0}
              fallback={
                <tr>
                  <td colspan={5} class="muted">
                    No VolumeSnapshot checkpoints.
                  </td>
                </tr>
              }
            >
              <For each={props.data.checkpoints}>
                {(cp) => (
                  <tr>
                    <td data-label="Name">
                      <code>{cp.name}</code>
                    </td>
                    <td data-label="Source PVC / Sandbox">
                      <code>{cp.sourcePvc}</code>
                      <Show when={cp.sandboxName}>
                        {' '}
                        <span class="muted">({cp.sandboxName})</span>
                      </Show>
                    </td>
                    <td data-label="Status">
                      <span class={`badge ${cp.readyToUse ? 'Ready' : 'Starting'}`}>
                        {cp.readyToUse ? 'Ready' : 'Creating'}
                      </span>
                    </td>
                    <td data-label="Size">{cp.restoreSize || '-'}</td>
                    <td data-label="Actions">
                      <div class="actions">
                        <button type="button" onClick={() => selectFork(cp.name)}>
                          Fork
                        </button>
                        <button
                          type="button"
                          class="danger"
                          disabled={props.busyKey === `cp:${cp.name}`}
                          onClick={() => {
                            if (window.confirm(`Delete checkpoint ${cp.name}?`)) {
                              props.onDeleteCheckpoint(cp.name);
                            }
                          }}
                        >
                          Delete
                        </button>
                      </div>
                    </td>
                  </tr>
                )}
              </For>
            </Show>
          </tbody>
        </table>
      </div>
    </div>
  );
}
