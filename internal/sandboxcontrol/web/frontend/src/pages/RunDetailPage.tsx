import { useParams } from '@solidjs/router';
import { For, Show, createEffect, createMemo, createSignal } from 'solid-js';
import {
  approveRequest,
  fetchRunDetail,
  fetchRunEvents,
  rejectRequest,
  steerRun,
} from '../api';
import { LocalTime } from '../components/LocalTime';
import type { Approval, DurableEvent, RunDetailData } from '../types';
import { isRunActive } from '../utils/time';

const MAX_RECENT_EVENTS = 5;

function ApprovalCard(props: {
  approval: Approval;
  targetNamespace?: string;
  onDecided: () => void;
  onError: (msg: string) => void;
}) {
  const initialSelected = () => {
    const out: Record<string, boolean> = {};
    for (const [prov, tools] of Object.entries(props.approval.requested_grants ?? {})) {
      for (const tool of tools) {
        out[`${prov}:${tool}`] = true;
      }
    }
    return out;
  };

  const [selected, setSelected] = createSignal<Record<string, boolean>>(initialSelected());
  const [feedback, setFeedback] = createSignal('');
  const [submitting, setSubmitting] = createSignal(false);

  function toggleGrant(key: string, checked: boolean) {
    setSelected((prev) => ({ ...prev, [key]: checked }));
  }

  async function handleApprove(e: SubmitEvent) {
    e.preventDefault();
    if (submitting()) return;
    const grants: Record<string, string[]> = {};
    for (const [key, checked] of Object.entries(selected())) {
      if (!checked) continue;
      const idx = key.indexOf(':');
      if (idx <= 0) continue;
      const prov = key.slice(0, idx);
      const tool = key.slice(idx + 1);
      if (!grants[prov]) grants[prov] = [];
      grants[prov].push(tool);
    }
    setSubmitting(true);
    try {
      await approveRequest(props.approval.id, grants);
      props.onDecided();
    } catch (err) {
      props.onError(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  }

  async function handleReject(e: SubmitEvent) {
    e.preventDefault();
    if (submitting()) return;
    setSubmitting(true);
    try {
      await rejectRequest(props.approval.id, feedback().trim());
      props.onDecided();
    } catch (err) {
      props.onError(err instanceof Error ? err.message : String(err));
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <div class="approval-box">
      <div
        style={{
          display: 'flex',
          'justify-content': 'space-between',
          'align-items': 'center',
          gap: '0.5rem',
          'flex-wrap': 'wrap',
        }}
      >
        <div>
          <strong>
            <code>{props.approval.id}</code>
          </strong>{' '}
          <span class={`badge ${props.approval.status}`}>{props.approval.status}</span>
        </div>
        <div class="muted">
          Created: <LocalTime value={props.approval.created_at} />
          <Show when={props.approval.approved_by}>
            {' '}
            · Decided by: <code>{props.approval.approved_by}</code>
          </Show>
          <Show when={props.approval.grant_expires_at}>
            {' '}
            · Grant expires: <LocalTime value={props.approval.grant_expires_at} />
          </Show>
        </div>
      </div>

      <div style={{ 'margin-top': '0.6rem' }}>
        <div class="muted">Target Namespace Scope</div>
        <Show
          when={props.targetNamespace}
          fallback={<span class="muted">Unrestricted (no namespace in event scope)</span>}
        >
          <code>{props.targetNamespace}</code>
        </Show>
      </div>

      <h3>Root Cause</h3>
      <div class="approval-text">{props.approval.root_cause_md}</div>

      <h3>Remediation Plan</h3>
      <div class="approval-text">{props.approval.plan_md}</div>

      <Show when={props.approval.rollback_md}>
        <h3>Rollback Plan</h3>
        <div class="approval-text">{props.approval.rollback_md}</div>
      </Show>

      <Show
        when={props.approval.status === 'pending'}
        fallback={
          <>
            <Show
              when={
                props.approval.approved_grants &&
                Object.keys(props.approval.approved_grants).length > 0
              }
            >
              <div class="muted" style={{ 'margin-top': '0.5rem' }}>
                Approved Grants:{' '}
                <For each={Object.entries(props.approval.approved_grants ?? {})}>
                  {([prov, tools]) => (
                    <>
                      <code>
                        {prov}:{tools.join(',')}
                      </code>{' '}
                    </>
                  )}
                </For>
              </div>
            </Show>
            <Show when={props.approval.feedback}>
              <div class="muted" style={{ 'margin-top': '0.5rem' }}>
                Operator Feedback: {props.approval.feedback}
              </div>
            </Show>
          </>
        }
      >
        <form onSubmit={handleApprove}>
          <div class="muted">Requested Escalation Grants (uncheck tools to narrow scope):</div>
          <For each={Object.entries(props.approval.requested_grants ?? {})}>
            {([prov, tools]) => (
              <div style={{ 'margin-top': '0.35rem' }}>
                <strong>
                  <code>{prov}</code>
                </strong>
                <div class="tool-list">
                  <For each={tools}>
                    {(tool) => {
                      const key = `${prov}:${tool}`;
                      return (
                        <label class="tool-check">
                          <input
                            type="checkbox"
                            checked={Boolean(selected()[key])}
                            onChange={(e) => toggleGrant(key, e.currentTarget.checked)}
                          />
                          <code>{tool}</code>
                        </label>
                      );
                    }}
                  </For>
                </div>
              </div>
            )}
          </For>
          <div class="actions" style={{ 'margin-top': '0.75rem' }}>
            <button type="submit" class="btn primary" disabled={submitting()}>
              Approve &amp; Escalate
            </button>
          </div>
        </form>

        <form onSubmit={handleReject} class="reject-row">
          <input
            type="text"
            value={feedback()}
            onInput={(e) => setFeedback(e.currentTarget.value)}
            placeholder="Optional rejection feedback sent back to agent..."
          />
          <button type="submit" class="btn danger" disabled={submitting()}>
            Reject
          </button>
        </form>
      </Show>
    </div>
  );
}

function TimelineItem(props: { event: DurableEvent }) {
  return (
    <li class="timeline-item" data-id={props.event.id}>
      <div class="timeline-head">
        <div>
          <span class="badge">{props.event.kind}</span> <strong>{props.event.title}</strong>
        </div>
        <span class="muted">
          <LocalTime value={props.event.timestamp} />
        </span>
      </div>
      <Show when={props.event.detail}>
        <div class="timeline-detail">{props.event.detail}</div>
      </Show>
    </li>
  );
}

export function RunDetailPage() {
  const params = useParams<{ id: string }>();
  const runId = () => params.id;

  const [detail, setDetail] = createSignal<RunDetailData | null>(null);
  const [loading, setLoading] = createSignal(true);
  const [error, setError] = createSignal('');

  const [events, setEvents] = createSignal<DurableEvent[]>([]);
  const [timelineLoading, setTimelineLoading] = createSignal(true);
  const [unloadedOlderCount, setUnloadedOlderCount] = createSignal(0);
  const [olderLoading, setOlderLoading] = createSignal(false);
  const [olderError, setOlderError] = createSignal('');

  const [steerContent, setSteerContent] = createSignal('');
  const [whenBusy, setWhenBusy] = createSignal('followUp');
  const [steering, setSteering] = createSignal(false);

  const run = () => detail()?.run;
  const active = createMemo(() => isRunActive(run()?.status));

  const olderEvents = createMemo(() => {
    const all = events();
    if (all.length <= MAX_RECENT_EVENTS) return [];
    return all.slice(0, all.length - MAX_RECENT_EVENTS);
  });

  const recentEvents = createMemo(() => {
    const all = events();
    if (all.length <= MAX_RECENT_EVENTS) return all;
    return all.slice(all.length - MAX_RECENT_EVENTS);
  });

  const totalOlderCount = createMemo(() => unloadedOlderCount() + olderEvents().length);

  async function loadDetail(id: string) {
    try {
      const next = await fetchRunDetail(id);
      setDetail(next);
      document.title = `Run ${next.run.id} — sandbox-control`;
      setError('');
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }

  async function loadInitialEvents(id: string) {
    setTimelineLoading(true);
    try {
      const res = await fetchRunEvents(id, { tail: MAX_RECENT_EVENTS });
      setEvents(res.events ?? []);
      setUnloadedOlderCount(Math.max(0, res.older_count ?? 0));
    } catch {
      // keep existing state
    } finally {
      setTimelineLoading(false);
    }
  }

  async function pollIncremental(id: string) {
    const cur = events();
    const maxId = cur.reduce((m, ev) => (ev.id > m ? ev.id : m), 0);
    try {
      const res = await fetchRunEvents(id, { after: maxId });
      const incoming = res.events ?? [];
      if (incoming.length > 0) {
        setEvents((prev) => {
          const seen = new Set(prev.map((e) => e.id));
          const merged = [...prev];
          for (const ev of incoming) {
            if (!seen.has(ev.id)) merged.push(ev);
          }
          return merged;
        });
      }
      const nextStatus = res.run_status;
      const prevStatus = detail()?.run.status;
      if (nextStatus && prevStatus && nextStatus !== prevStatus) {
        setDetail((prev) =>
          prev
            ? {
                ...prev,
                run: { ...prev.run, status: nextStatus },
                is_run_active: Boolean(res.is_active),
              }
            : prev,
        );
        // Refresh full detail when approvals or summary may have changed
        if (
          nextStatus === 'waiting_approval' ||
          nextStatus === 'completed' ||
          nextStatus === 'failed' ||
          nextStatus === 'waiting_input'
        ) {
          void loadDetail(id);
        }
      }
    } catch {
      // ignore transient poll errors
    }
  }

  async function loadOlderEvents() {
    const id = runId();
    if (!id || olderLoading() || unloadedOlderCount() <= 0) return;
    const all = events();
    if (all.length === 0) return;
    const minId = all.reduce((m, ev) => (ev.id < m ? ev.id : m), all[0].id);
    setOlderLoading(true);
    setOlderError('');
    try {
      const res = await fetchRunEvents(id, { before: minId });
      const older = res.events ?? [];
      setEvents((prev) => {
        const seen = new Set(prev.map((e) => e.id));
        const prefix = older.filter((e) => !seen.has(e.id));
        return [...prefix, ...prev];
      });
      setUnloadedOlderCount(0);
    } catch (err) {
      setOlderError(err instanceof Error ? err.message : String(err));
    } finally {
      setOlderLoading(false);
    }
  }

  // Load detail + initial tail=5 events whenever route :id changes
  createEffect(
    () => runId(),
    (id) => {
      if (!id) return;
      setLoading(true);
      setDetail(null);
      setEvents([]);
      setUnloadedOlderCount(0);
      setOlderError('');
      void loadDetail(id);
      void loadInitialEvents(id);
    },
  );

  // Poll every 3s while run is active and durable runner is enabled
  createEffect(
    () => ({
      id: runId(),
      shouldPoll: Boolean(detail()?.has_durable_runner) && active(),
    }),
    ({ id, shouldPoll }) => {
      if (!id || !shouldPoll) return;
      const timer = window.setInterval(() => {
        void pollIncremental(id);
      }, 3000);
      return () => window.clearInterval(timer);
    },
  );

  async function handleSteerSubmit(e: SubmitEvent) {
    e.preventDefault();
    const id = runId();
    const content = steerContent().trim();
    if (!id || !content || steering()) return;
    setSteering(true);
    setError('');
    try {
      await steerRun(id, { content, when_busy: whenBusy() });
      setSteerContent('');
      await loadDetail(id);
      await pollIncremental(id);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSteering(false);
    }
  }

  return (
    <main class="narrow">
      <Show when={error()}>
        <div class="flash error">{error()}</div>
      </Show>

      <Show
        when={!loading() && detail()}
        fallback={<div class="card muted">{loading() ? 'Loading run...' : 'Run not found.'}</div>}
      >
        {(d) => (
          <>
            <header>
              <div>
                <h1>{d().run.title}</h1>
                <div class="muted">
                  Run <code>{d().run.id}</code> · Rule <code>{d().run.rule_name}</code> · Source{' '}
                  <code>{d().run.source}</code>
                </div>
              </div>
              <div class="actions">
                <a class="btn" href="/_control?tab=durable">
                  Durable
                </a>
                <a class="btn" href="/_control?tab=persistent">
                  Persistent
                </a>
                <a class="btn" href="/_control?tab=ephemeral">
                  Ephemeral
                </a>
                <a class="btn" href="/_control?tab=settings">
                  Settings
                </a>
                <Show when={d().run.sandbox_name}>
                  <a
                    class="btn primary"
                    href={`/preview/${encodeURIComponent(d().run.sandbox_name!)}/${d().opencode_port}/`}
                    target="_blank"
                    rel="noopener"
                  >
                    Open Terminal
                  </a>
                </Show>
              </div>
            </header>

            <section class="card grid">
              <div>
                <div class="muted">Status</div>
                <span class={`badge ${d().run.status}`}>{d().run.status}</span>
              </div>
              <div>
                <div class="muted">Severity</div>
                <span class={`badge ${d().run.severity}`}>{d().run.severity}</span>
              </div>
              <div>
                <div class="muted">Sandbox</div>
                <Show when={d().run.sandbox_name} fallback={<span class="muted">Pending</span>}>
                  <code>{d().run.sandbox_name}</code>
                </Show>
              </div>
              <div>
                <div class="muted">Dedupe Key</div>
                <code>{d().run.dedupe_key}</code>
              </div>
              <div>
                <div class="muted">Created</div>
                <div>
                  <LocalTime value={d().run.created_at} />
                </div>
              </div>
              <div>
                <div class="muted">Updated</div>
                <div>
                  <LocalTime value={d().run.updated_at} />
                </div>
              </div>
            </section>

            <Show when={d().run.summary_md}>
              <section class="card">
                <h2>Summary</h2>
                <div class="approval-text">{d().run.summary_md}</div>
              </section>
            </Show>

            <Show when={d().has_durable_runner}>
              <Show when={d().run.status === 'waiting_input'}>
                <div class="input-banner">
                  <strong>Waiting for your reply:</strong> The agent finished its turn (e.g.
                  spec/plan review or clarifying questions). Reply below to continue.
                </div>
              </Show>

              <section class="card">
                <h2>
                  Chat / Operator Steering (<code>pi-durable</code>)
                </h2>
                <form class="steer-form" onSubmit={handleSteerSubmit}>
                  <textarea
                    rows={3}
                    required
                    value={steerContent()}
                    onInput={(e) => setSteerContent(e.currentTarget.value)}
                    placeholder="Send a follow-up message or mid-flight steering instruction... (Ctrl+Enter to send)"
                    onKeyDown={(e) => {
                      if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
                        e.preventDefault();
                        e.currentTarget.form?.requestSubmit();
                      }
                    }}
                  />
                  <div class="actions">
                    <select
                      class="btn"
                      value={whenBusy()}
                      onChange={(e) => setWhenBusy(e.currentTarget.value)}
                    >
                      <option value="followUp">Follow-up (queue after current turn)</option>
                      <option value="steer">Steer (interrupt mid-flight)</option>
                    </select>
                    <button type="submit" class="btn primary" disabled={steering()}>
                      {steering() ? 'Sending...' : 'Send'}
                    </button>
                  </div>
                </form>
              </section>

              <section class="card">
                <h2>Execution Timeline</h2>
                <Show when={totalOlderCount() > 0}>
                  <details
                    class="timeline-older"
                    onToggle={(e) => {
                      if (e.currentTarget.open && unloadedOlderCount() > 0) {
                        void loadOlderEvents();
                      }
                    }}
                  >
                    <summary>
                      {totalOlderCount() === 1
                        ? 'Show 1 older event'
                        : `Show ${totalOlderCount()} older events`}
                    </summary>
                    <ul class="timeline">
                      <Show when={olderLoading()}>
                        <li class="muted">Loading older events...</li>
                      </Show>
                      <Show when={olderError()}>
                        <li class="muted" style={{ color: 'var(--danger)' }}>
                          Failed to load older events: {olderError()}
                        </li>
                      </Show>
                      <For each={olderEvents()}>{(ev) => <TimelineItem event={ev} />}</For>
                    </ul>
                  </details>
                </Show>

                <ul class="timeline">
                  <Show
                    when={!timelineLoading() || events().length > 0}
                    fallback={<li class="muted">Loading recent events...</li>}
                  >
                    <Show
                      when={recentEvents().length > 0}
                      fallback={<li class="muted">No durable events recorded yet.</li>}
                    >
                      <For each={recentEvents()}>{(ev) => <TimelineItem event={ev} />}</For>
                    </Show>
                  </Show>
                </ul>
              </section>
            </Show>

            <Show when={d().approvals.length > 0}>
              <section class="card">
                <h2>Approval Requests</h2>
                <For each={d().approvals}>
                  {(ap) => (
                    <ApprovalCard
                      approval={ap}
                      targetNamespace={d().target_namespace}
                      onDecided={() => void loadDetail(d().run.id)}
                      onError={(msg) => setError(msg)}
                    />
                  )}
                </For>
              </section>
            </Show>

            <section class="card">
              <h2>Scope</h2>
              <pre>{d().scope_json}</pre>
            </section>

            <section class="card">
              <h2>Event Payload</h2>
              <pre>{d().run.payload_json}</pre>
            </section>
          </>
        )}
      </Show>
    </main>
  );
}
