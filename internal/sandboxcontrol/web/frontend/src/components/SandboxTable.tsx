import { For, Show, createSignal } from 'solid-js';
import type { AgentStatus, Grant, SandboxInfo } from '../types';
import { LocalTime } from './LocalTime';

interface SandboxTableProps {
  label: string;
  emptyText: string;
  sandboxes: SandboxInfo[];
  openCodePort: number;
  agentStatuses: Record<string, AgentStatus>;
  sandboxGrants: Record<string, Grant[]>;
  showClaim?: boolean;
  showCheckpoint?: boolean;
  busyKey: string | null;
  onAction: (name: string, action: 'suspend' | 'resume' | 'delete' | 'checkpoint') => void;
  onRevokeGrant: (sandbox: string, provider: string) => void;
}

export function SandboxTable(props: SandboxTableProps) {
  const [ports, setPorts] = createSignal<Record<string, string>>({});

  function getPort(name: string): string {
    return ports()[name] ?? '3000';
  }

  function setPort(name: string, value: string) {
    setPorts((prev) => ({ ...prev, [name]: value }));
  }

  function openPreview(name: string) {
    const port = getPort(name) || '3000';
    window.open(`/preview/${encodeURIComponent(name)}/${encodeURIComponent(port)}/`, '_blank', 'noopener');
  }

  return (
    <div class="table-wrapper" tabindex={0} role="region" aria-label={props.label}>
      <table>
        <thead>
          <tr>
            <th>Name</th>
            <th>State</th>
            <th>Preview &amp; Pi Terminal</th>
            <th>Actions</th>
          </tr>
        </thead>
        <tbody>
          <Show
            when={props.sandboxes.length > 0}
            fallback={
              <tr>
                <td colspan={4} class="muted">
                  {props.emptyText}
                </td>
              </tr>
            }
          >
            <For each={props.sandboxes}>
              {(sb) => {
                const grants = () => props.sandboxGrants[sb.name] ?? [];
                const agent = () => props.agentStatuses[sb.name];
                return (
                  <tr>
                    <td data-label="Name">
                      <strong>
                        <code>{sb.name}</code>
                      </strong>
                      <Show when={props.showClaim && sb.claimName}>
                        <div class="muted">
                          Claim: <code>{sb.claimName}</code>
                        </div>
                      </Show>
                      <Show when={sb.shutdownTime}>
                        <div class="muted">
                          TTL until: <LocalTime value={sb.shutdownTime} style="short" />
                        </div>
                      </Show>
                      <Show when={grants().length > 0}>
                        <div class="actions" style={{ 'margin-top': '0.35rem' }}>
                          <For each={grants()}>
                            {(g) => (
                              <span class="badge Ready">
                                {g.provider}
                                {g.profile ? ` (${g.profile})` : ''}
                                <button
                                  type="button"
                                  class="grant-revoke-btn"
                                  title={`Revoke ${g.provider}`}
                                  onClick={() => props.onRevokeGrant(g.sandbox_id || sb.name, g.provider)}
                                >
                                  ×
                                </button>
                              </span>
                            )}
                          </For>
                        </div>
                      </Show>
                    </td>
                    <td data-label="State">
                      <span class={`badge ${sb.phase}`}>{sb.phase}</span>
                      <Show when={agent()}>
                        {(st) => (
                          <div class="muted">
                            Agent: <code>{st().state}</code>
                            {st().msg ? ` — ${st().msg}` : ''}
                          </div>
                        )}
                      </Show>
                      <Show when={sb.readyReason}>
                        <div class="muted">{sb.readyReason}</div>
                      </Show>
                    </td>
                    <td data-label="Preview & Terminal">
                      <div class="actions">
                        <a
                          class="btn"
                          href={`/preview/${encodeURIComponent(sb.name)}/${props.openCodePort}/`}
                          target="_blank"
                          rel="noopener"
                        >
                          Open Terminal (Pi)
                        </a>
                        <span class="preview-inline">
                          <input
                            type="number"
                            min="1"
                            max="65535"
                            value={getPort(sb.name)}
                            onInput={(e) => setPort(sb.name, e.currentTarget.value)}
                            aria-label="Preview port"
                          />
                          <button type="button" onClick={() => openPreview(sb.name)}>
                            Preview
                          </button>
                        </span>
                      </div>
                    </td>
                    <td data-label="Actions">
                      <div class="actions">
                        <a
                          class="btn"
                          href={`/_control/sandboxes/${encodeURIComponent(sb.name)}/logs`}
                          target="_blank"
                          rel="noopener"
                        >
                          Logs
                        </a>
                        <Show
                          when={sb.suspended}
                          fallback={
                            <button
                              type="button"
                              disabled={props.busyKey === `sb:${sb.name}`}
                              onClick={() => props.onAction(sb.name, 'suspend')}
                            >
                              Suspend
                            </button>
                          }
                        >
                          <button
                            type="button"
                            disabled={props.busyKey === `sb:${sb.name}`}
                            onClick={() => props.onAction(sb.name, 'resume')}
                          >
                            Resume
                          </button>
                        </Show>
                        <Show when={props.showCheckpoint}>
                          <button
                            type="button"
                            disabled={props.busyKey === `sb:${sb.name}`}
                            onClick={() => props.onAction(sb.name, 'checkpoint')}
                          >
                            Checkpoint
                          </button>
                        </Show>
                        <button
                          type="button"
                          class="danger"
                          disabled={props.busyKey === `sb:${sb.name}`}
                          onClick={() => {
                            if (window.confirm(`Delete sandbox ${sb.name}?`)) {
                              props.onAction(sb.name, 'delete');
                            }
                          }}
                        >
                          Delete
                        </button>
                      </div>
                    </td>
                  </tr>
                );
              }}
            </For>
          </Show>
        </tbody>
      </table>
    </div>
  );
}
