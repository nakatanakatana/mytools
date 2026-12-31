import type { Plugin } from 'vite';
import type {
  Approval,
  DashboardData,
  DurableEvent,
  GitHubFlowStatus,
  Run,
} from './src/types';

interface NodeRequest {
  url?: string;
  method?: string;
  setEncoding?(encoding: string): void;
  on(event: 'data', cb: (chunk: string) => void): void;
  on(event: 'end', cb: () => void): void;
  on(event: 'error', cb: (err: Error) => void): void;
}

interface NodeResponse {
  statusCode: number;
  setHeader(name: string, value: string): void;
  end(body?: string): void;
}

function readBody(req: NodeRequest): Promise<string> {
  return new Promise((resolve, reject) => {
    let data = '';
    req.setEncoding?.('utf8');
    req.on('data', (c: string) => {
      data += c;
    });
    req.on('end', () => resolve(data));
    req.on('error', reject);
  });
}

function sendJSON(res: NodeResponse, status: number, data: unknown) {
  res.statusCode = status;
  res.setHeader('Content-Type', 'application/json');
  res.setHeader('Cache-Control', 'no-store');
  res.end(JSON.stringify(data));
}

function createMockState() {
  const now = Date.now();
  const ago = (mins: number) => new Date(now - mins * 60_000).toISOString();
  const ahead = (mins: number) => new Date(now + mins * 60_000).toISOString();

  const runs: Run[] = [
    {
      id: 'run-20261231-101500-ceph01',
      source: 'alertmanager',
      rule_name: 'mimir-alerts',
      dedupe_key: 'alertmanager:CephMgrStalled:rook-ceph',
      title: 'CephMgrStalled (rook-ceph)',
      severity: 'critical',
      scope: { namespace: 'rook-ceph', alertname: 'CephMgrStalled' },
      payload_json: JSON.stringify(
        {
          status: 'firing',
          commonLabels: { alertname: 'CephMgrStalled', namespace: 'rook-ceph', severity: 'critical' },
        },
        null,
        2,
      ),
      sandbox_name: 'run-20261231-101500-ceph01',
      status: 'waiting_approval',
      summary_md: '',
      created_at: ago(42),
      updated_at: ago(5),
    },
    {
      id: 'run-20261231-103000-spec02',
      source: 'manual',
      rule_name: 'manual-chat',
      dedupe_key: 'manual:spec-review-02',
      title: 'Design SolidJS log viewer panel',
      severity: 'info',
      scope: { preset: 'dev-superpowers' },
      payload_json: JSON.stringify({ prompt: 'Design a live log viewer panel for sandboxes' }, null, 2),
      sandbox_name: 'run-20261231-103000-spec02',
      status: 'waiting_input',
      summary_md: 'Drafted initial design spec with 2 architecture options. Waiting for your review.',
      created_at: ago(25),
      updated_at: ago(3),
    },
    {
      id: 'run-20261231-104000-ren03',
      source: 'github',
      rule_name: 'renovate-pr-review',
      dedupe_key: 'github:nakatanakatana/mytools#636',
      title: 'Review Renovate PR #636 (vite 8.5.0)',
      severity: 'info',
      scope: { repo: 'nakatanakatana/mytools', pr: '636' },
      payload_json: JSON.stringify({ repo: 'nakatanakatana/mytools', pr: 636 }, null, 2),
      sandbox_name: 'run-20261231-104000-ren03',
      status: 'running',
      created_at: ago(12),
      updated_at: ago(1),
    },
    {
      id: 'run-20261231-090000-done04',
      source: 'alertmanager',
      rule_name: 'mimir-alerts',
      dedupe_key: 'alertmanager:FluxReconcile:flux-system',
      title: 'FluxKustomizationStalled (flux-system)',
      severity: 'warning',
      scope: { namespace: 'flux-system' },
      payload_json: JSON.stringify({ status: 'resolved' }, null, 2),
      sandbox_name: 'run-20261231-090000-done04',
      status: 'completed',
      summary_md: 'Root cause: transient GitHub API 502.\nVerification: Kustomization reconciled cleanly.',
      created_at: ago(120),
      updated_at: ago(95),
    },
    {
      id: 'run-20261231-083000-fail05',
      source: 'manual',
      rule_name: 'manual-chat',
      dedupe_key: 'manual:debug-fail-05',
      title: 'Investigate OOMKill on worker-03',
      severity: 'warning',
      scope: { preset: 'infra-readonly' },
      payload_json: JSON.stringify({ prompt: 'Check OOMKill events on worker-03' }, null, 2),
      status: 'failed',
      summary_md: 'Upstream model returned 503 during investigation. Send a follow-up to resume.',
      created_at: ago(150),
      updated_at: ago(140),
    },
  ];

  const approvals: Approval[] = [
    {
      id: 'apr-20261231-ceph01',
      run_id: 'run-20261231-101500-ceph01',
      status: 'pending',
      root_cause_md:
        'Active ceph-mgr pod `rook-ceph-mgr-a` is stuck in a deadlock after Prometheus exporter timeout.\nMetrics scraping has been failing for 15 minutes.',
      plan_md:
        '1. Fail over active mgr to standby `rook-ceph-mgr-b`.\n2. Restart `rook-ceph-mgr-a` pod.\n3. Verify `ceph status` reports HEALTH_OK.',
      rollback_md: 'No persistent state changes; Ceph mgr automatically elects a standby if restart fails.',
      requested_grants: {
        k8s: ['pods_delete', 'ceph_ops_restart_mgr'],
      },
      created_at: ago(5),
    },
  ];

  let nextEventId = 1;
  const eventsByRun: Record<string, DurableEvent[]> = {
    'run-20261231-101500-ceph01': [
      { id: nextEventId++, run_id: 'run-20261231-101500-ceph01', timestamp: ago(42), kind: 'status', title: 'durable_session_started', detail: 'conversation=101 model=claude-sonnet' },
      { id: nextEventId++, run_id: 'run-20261231-101500-ceph01', timestamp: ago(40), kind: 'tool', title: 'k8s_get_pods', detail: 'namespace=rook-ceph -> 18 pods running, rook-ceph-mgr-a 0/2 ready' },
      { id: nextEventId++, run_id: 'run-20261231-101500-ceph01', timestamp: ago(38), kind: 'tool', title: 'k8s_get_logs', detail: 'rook-ceph-mgr-a: prometheus module unresponsive for 900s' },
      { id: nextEventId++, run_id: 'run-20261231-101500-ceph01', timestamp: ago(35), kind: 'tool', title: 'grafana_query_prometheus', detail: 'ceph_health_status == 1 (HEALTH_WARN)' },
      { id: nextEventId++, run_id: 'run-20261231-101500-ceph01', timestamp: ago(30), kind: 'assistant', title: 'Root cause identified', detail: 'Confirmed rook-ceph-mgr-a is wedged on the prometheus exporter module while rook-ceph-mgr-b is healthy standby.' },
      { id: nextEventId++, run_id: 'run-20261231-101500-ceph01', timestamp: ago(20), kind: 'tool', title: 'sandbox_request_approval', detail: 'Requested k8s:pods_delete, k8s:ceph_ops_restart_mgr in namespace rook-ceph' },
      { id: nextEventId++, run_id: 'run-20261231-101500-ceph01', timestamp: ago(10), kind: 'status', title: 'waiting_approval', detail: 'Approval apr-20261231-ceph01 created; awaiting operator decision' },
      { id: nextEventId++, run_id: 'run-20261231-101500-ceph01', timestamp: ago(5), kind: 'status', title: 'turn_settled', detail: 'status=answered' },
    ],
    'run-20261231-103000-spec02': [
      { id: nextEventId++, run_id: 'run-20261231-103000-spec02', timestamp: ago(25), kind: 'status', title: 'durable_session_started', detail: 'preset=dev-superpowers' },
      { id: nextEventId++, run_id: 'run-20261231-103000-spec02', timestamp: ago(18), kind: 'user', title: 'Prompt', detail: 'Design a live log viewer panel for sandboxes' },
      { id: nextEventId++, run_id: 'run-20261231-103000-spec02', timestamp: ago(4), kind: 'assistant', title: 'Design Spec Proposal', detail: 'Option A: SSE streaming endpoint with ring buffer.\nOption B: Polling tail=200 with search filter.\nWhich option do you prefer?' },
      { id: nextEventId++, run_id: 'run-20261231-103000-spec02', timestamp: ago(3), kind: 'status', title: 'turn_settled', detail: 'status=answered (waiting_input)' },
    ],
    'run-20261231-104000-ren03': [
      { id: nextEventId++, run_id: 'run-20261231-104000-ren03', timestamp: ago(12), kind: 'status', title: 'durable_session_started', detail: 'rule=renovate-pr-review' },
      { id: nextEventId++, run_id: 'run-20261231-104000-ren03', timestamp: ago(6), kind: 'tool', title: 'github_get_pull_request', detail: 'nakatanakatana/mytools#636 — Update vite to v8.5.0' },
      { id: nextEventId++, run_id: 'run-20261231-104000-ren03', timestamp: ago(1), kind: 'assistant', title: 'Checking changelog', detail: 'Reviewing Vite 8.5.0 breaking changes and running frontend test suite...' },
    ],
  };

  let ghFlow: GitHubFlowStatus = { state: 'idle' };

  const dashboard: DashboardData = {
    namespace: 'sandbox',
    user_login: 'dev@mock.local',
    sandboxes: [
      {
        name: 'dev-workspace',
        uid: 'uid-dev-1',
        owner: 'dev@mock.local',
        templateName: 'pi-persistent',
        operatingMode: 'persistent',
        phase: 'Running',
        ready: true,
        readyReason: '',
        suspended: false,
        persistent: true,
        shutdownTime: ahead(720),
        createdAt: ago(300),
      },
      {
        name: 'staging-debug',
        uid: 'uid-dev-2',
        owner: 'dev@mock.local',
        templateName: 'pi-persistent',
        operatingMode: 'persistent',
        phase: 'Suspended',
        ready: false,
        readyReason: 'Idle suspended after 60m',
        suspended: true,
        persistent: true,
        createdAt: ago(1440),
      },
      {
        name: 'quick-check-4a9b',
        uid: 'uid-eph-1',
        owner: 'dev@mock.local',
        templateName: 'pi-ephemeral',
        claimName: 'claim-quick-check-4a9b',
        operatingMode: 'ephemeral',
        phase: 'Running',
        ready: true,
        readyReason: '',
        suspended: false,
        persistent: false,
        shutdownTime: ahead(90),
        createdAt: ago(30),
      },
    ],
    warm_pools: [
      {
        name: 'pi-ephemeral-pool',
        templateName: 'pi-ephemeral',
        desiredReplicas: 2,
        currentReplicas: 2,
        readyReplicas: 1,
      },
    ],
    checkpoints: [
      {
        name: 'cp-dev-workspace-20261231',
        owner: 'dev@mock.local',
        sourcePvc: 'workspace-dev-workspace',
        sandboxName: 'dev-workspace',
        snapshotClassName: 'rook-ceph-rbd-snapshot',
        readyToUse: true,
        restoreSize: '20Gi',
        createdAt: ago(180),
      },
      {
        name: 'cp-staging-baseline',
        owner: 'dev@mock.local',
        sourcePvc: 'workspace-staging-debug',
        sandboxName: 'staging-debug',
        snapshotClassName: 'rook-ceph-rbd-snapshot',
        readyToUse: true,
        restoreSize: '20Gi',
        createdAt: ago(2880),
      },
    ],
    claims: [
      {
        name: 'claim-quick-check-4a9b',
        warmPoolName: 'pi-ephemeral-pool',
        sandboxName: 'quick-check-4a9b',
        owner: 'dev@mock.local',
        ready: true,
        reason: 'Bound',
        createdAt: ago(30),
      },
    ],
    agent_statuses: {
      'dev-workspace': {
        state: 'working',
        app: 'pi',
        msg: 'Running vitest suite',
        updated_at: ago(1),
        idle_seconds: 12,
        can_suspend: false,
        has_resume_state: true,
        running: true,
        pid: 421,
      },
      'quick-check-4a9b': {
        state: 'idle',
        app: 'pi',
        updated_at: ago(5),
        idle_seconds: 300,
        can_suspend: true,
        has_resume_state: false,
        running: true,
        pid: 112,
      },
    },
    sandbox_grants: {
      'dev-workspace': [
        { sandbox_id: 'dev-workspace', owner: 'dev@mock.local', provider: 'github', profile: 'default' },
        { sandbox_id: 'dev-workspace', owner: 'dev@mock.local', provider: 'grafana', profile: 'read-only' },
      ],
      'quick-check-4a9b': [
        { sandbox_id: 'quick-check-4a9b', owner: 'dev@mock.local', provider: 'k8s', profile: 'read-only' },
      ],
    },
    has_durable_runner: true,
    runs,
    pending_approvals: approvals.filter((a) => a.status === 'pending'),
    cron_jobs: [
      {
        name: 'renovate-review-poller',
        namespace: 'agent-sandbox-system',
        schedule: '*/15 * * * *',
        time_zone: 'Asia/Tokyo',
        suspend: false,
        active_count: 0,
        last_schedule_time: ago(8),
      },
      {
        name: 'daily-cluster-health',
        namespace: 'agent-sandbox-system',
        schedule: '0 9 * * *',
        time_zone: 'Asia/Tokyo',
        suspend: false,
        active_count: 1,
        last_schedule_time: ago(65),
      },
    ],
    push_enabled: true,
    slack_auth_enabled: true,
    github_auth: {
      device_flow_enabled: true,
      flow: ghFlow,
    },
    active_preview: 'dev-workspace:3000',
    ephemeral_template: 'pi-ephemeral',
    persistent_template: 'pi-persistent',
    opencode_port: 4096,
  };

  function syncPendingApprovals() {
    dashboard.pending_approvals = approvals.filter((a) => a.status === 'pending');
  }

  return {
    dashboard,
    runs,
    approvals,
    eventsByRun,
    getNextEventId: () => nextEventId++,
    getGhFlow: () => ghFlow,
    setGhFlow: (f: GitHubFlowStatus) => {
      ghFlow = f;
      if (dashboard.github_auth) dashboard.github_auth.flow = f;
    },
    syncPendingApprovals,
  };
}

export function sandboxControlMockPlugin(): Plugin {
  const state = createMockState();

  return {
    name: 'sandbox-control-mock-api',
    configureServer(server) {
      server.middlewares.use(async (rawReq, rawRes, next) => {
        const req = rawReq as unknown as NodeRequest;
        const res = rawRes as unknown as NodeResponse;
        const rawUrl = req.url ?? '/';
        const parsed = new URL(rawUrl, 'http://localhost');
        const pathname = parsed.pathname;
        const method = (req.method ?? 'GET').toUpperCase();

        // SPA routes -> serve index.html via Vite
        if (
          method === 'GET' &&
          (pathname === '/' ||
            pathname === '/_control' ||
            pathname === '/_control/' ||
            pathname === '/runs' ||
            pathname === '/runs/' ||
            pathname.startsWith('/runs/') ||
            pathname === '/_control/runs' ||
            pathname.startsWith('/_control/runs/'))
        ) {
          req.url = '/_control/index.html';
          next();
          return;
        }

        if (method === 'GET' && pathname === '/_control/api/dashboard') {
          sendJSON(res, 200, state.dashboard);
          return;
        }

        if (method === 'GET' && pathname === '/_control/api/overview') {
          sendJSON(res, 200, {
            namespace: state.dashboard.namespace,
            sandboxes: state.dashboard.sandboxes,
            warmPools: state.dashboard.warm_pools,
            checkpoints: state.dashboard.checkpoints,
            claims: state.dashboard.claims,
          });
          return;
        }

        if (method === 'GET' && pathname === '/_control/api/runs') {
          sendJSON(res, 200, { runs: state.runs });
          return;
        }

        if (method === 'GET' && pathname === '/_control/api/cronjobs') {
          sendJSON(res, 200, { cronjobs: state.dashboard.cron_jobs });
          return;
        }

        const runDetailMatch = pathname.match(/^\/_control\/api\/runs\/([^/]+)\/detail$/);
        if (method === 'GET' && runDetailMatch) {
          const id = decodeURIComponent(runDetailMatch[1]);
          const run = state.runs.find((r) => r.id === id);
          if (!run) {
            sendJSON(res, 404, { error: 'run not found' });
            return;
          }
          const runApprovals = state.approvals.filter((a) => a.run_id === id);
          const isActive = ['queued', 'running', 'waiting_input', 'waiting_approval'].includes(run.status);
          sendJSON(res, 200, {
            run,
            approvals: runApprovals,
            target_namespace: run.scope?.namespace ?? '',
            scope_json: JSON.stringify(run.scope ?? {}, null, 2),
            opencode_port: state.dashboard.opencode_port,
            has_durable_runner: state.dashboard.has_durable_runner,
            is_run_active: isActive,
          });
          return;
        }

        const runEventsMatch = pathname.match(/^\/_control\/api\/runs\/([^/]+)\/events$/);
        if (method === 'GET' && runEventsMatch) {
          const id = decodeURIComponent(runEventsMatch[1]);
          const run = state.runs.find((r) => r.id === id);
          const all = state.eventsByRun[id] ?? [];
          const tail = Number(parsed.searchParams.get('tail') ?? '0');
          const before = Number(parsed.searchParams.get('before') ?? '0');
          const after = Number(parsed.searchParams.get('after') ?? '0');

          let events = all;
          if (tail > 0) {
            events = all.slice(-tail);
          } else if (before > 0) {
            events = all.filter((e) => e.id < before);
          } else if (parsed.searchParams.has('after')) {
            events = all.filter((e) => e.id > after);
          }
          const olderCount = Math.max(0, all.length - events.length);
          const isActive = run
            ? ['queued', 'running', 'waiting_input', 'waiting_approval'].includes(run.status)
            : false;
          sendJSON(res, 200, {
            events,
            total: all.length,
            older_count: olderCount,
            run_status: run?.status ?? '',
            is_active: isActive,
          });
          return;
        }

        const steerMatch = pathname.match(/^\/_control\/api\/runs\/([^/]+)\/steer$/);
        if (method === 'POST' && steerMatch) {
          const id = decodeURIComponent(steerMatch[1]);
          const run = state.runs.find((r) => r.id === id);
          if (!run) {
            sendJSON(res, 404, { error: 'run not found' });
            return;
          }
          const body = JSON.parse((await readBody(req)) || '{}') as { content?: string; when_busy?: string };
          const list = (state.eventsByRun[id] ??= []);
          list.push({
            id: state.getNextEventId(),
            run_id: id,
            timestamp: new Date().toISOString(),
            kind: 'user',
            title: `Operator (${body.when_busy || 'followUp'})`,
            detail: body.content || '',
          });
          run.status = 'running';
          run.updated_at = new Date().toISOString();

          setTimeout(() => {
            list.push({
              id: state.getNextEventId(),
              run_id: id,
              timestamp: new Date().toISOString(),
              kind: 'assistant',
              title: 'Mock Agent Reply',
              detail: `Acknowledged: "${body.content || ''}" — ready for next instruction.`,
            });
            run.status = 'waiting_input';
            run.updated_at = new Date().toISOString();
          }, 1500);

          sendJSON(res, 200, { status: 'accepted' });
          return;
        }

        if (method === 'POST' && pathname === '/_control/durable/sessions') {
          const body = JSON.parse((await readBody(req)) || '{}') as {
            title?: string;
            prompt?: string;
            preset?: string;
          };
          const id = `run-mock-${Date.now().toString(36)}`;
          const nowIso = new Date().toISOString();
          const newRun: Run = {
            id,
            source: 'manual',
            rule_name: 'manual-chat',
            dedupe_key: `manual:${id}`,
            title: body.title || (body.prompt ?? 'New Mock Chat').slice(0, 60),
            severity: 'info',
            scope: { preset: body.preset || 'dev-superpowers' },
            payload_json: JSON.stringify(body, null, 2),
            sandbox_name: id,
            status: 'running',
            created_at: nowIso,
            updated_at: nowIso,
          };
          state.runs.unshift(newRun);
          state.eventsByRun[id] = [
            {
              id: state.getNextEventId(),
              run_id: id,
              timestamp: nowIso,
              kind: 'status',
              title: 'durable_session_started',
              detail: `preset=${body.preset || 'dev-superpowers'}`,
            },
            {
              id: state.getNextEventId(),
              run_id: id,
              timestamp: nowIso,
              kind: 'user',
              title: 'Prompt',
              detail: body.prompt || '',
            },
          ];
          setTimeout(() => {
            state.eventsByRun[id].push({
              id: state.getNextEventId(),
              run_id: id,
              timestamp: new Date().toISOString(),
              kind: 'assistant',
              title: 'Mock Durable Agent',
              detail: 'Started analyzing your request in mock mode. Reply below to test steering!',
            });
            newRun.status = 'waiting_input';
            newRun.updated_at = new Date().toISOString();
          }, 1500);
          sendJSON(res, 201, newRun);
          return;
        }

        const approveMatch = pathname.match(/^\/_control\/api\/approvals\/([^/]+)\/(approve|reject)$/);
        if (method === 'POST' && approveMatch) {
          const apId = decodeURIComponent(approveMatch[1]);
          const action = approveMatch[2];
          const ap = state.approvals.find((a) => a.id === apId);
          if (!ap) {
            sendJSON(res, 404, { error: 'approval not found' });
            return;
          }
          const body = JSON.parse((await readBody(req)) || '{}') as {
            approved_grants?: Record<string, string[]>;
            feedback?: string;
          };
          ap.status = action === 'approve' ? 'approved' : 'rejected';
          ap.approved_by = state.dashboard.user_login;
          ap.decided_at = new Date().toISOString();
          if (action === 'approve') {
            ap.approved_grants = body.approved_grants ?? ap.requested_grants;
            ap.grant_expires_at = new Date(Date.now() + 10 * 60_000).toISOString();
          } else {
            ap.feedback = body.feedback ?? '';
          }
          const run = state.runs.find((r) => r.id === ap.run_id);
          if (run) {
            run.status = action === 'approve' ? 'running' : 'waiting_input';
            run.updated_at = new Date().toISOString();
          }
          state.syncPendingApprovals();
          sendJSON(res, 200, ap);
          return;
        }

        if (method === 'POST' && pathname === '/_control/sandboxes') {
          const body = JSON.parse((await readBody(req)) || '{}') as {
            name?: string;
            template?: string;
          };
          const tmpl = body.template || state.dashboard.ephemeral_template;
          const persistent = tmpl === state.dashboard.persistent_template;
          const name = body.name || `${persistent ? 'pers' : 'eph'}-${Date.now().toString(36).slice(-4)}`;
          state.dashboard.sandboxes.unshift({
            name,
            owner: state.dashboard.user_login,
            templateName: tmpl,
            operatingMode: persistent ? 'persistent' : 'ephemeral',
            phase: 'Running',
            ready: true,
            readyReason: '',
            suspended: false,
            persistent,
            createdAt: new Date().toISOString(),
          });
          sendJSON(res, 201, { message: `Created Sandbox "${name}" (${tmpl})` });
          return;
        }

        const sbActionMatch = pathname.match(/^\/_control\/sandboxes\/([^/]+)\/(suspend|resume|delete|checkpoint)$/);
        if (method === 'POST' && sbActionMatch) {
          const name = decodeURIComponent(sbActionMatch[1]);
          const action = sbActionMatch[2];
          const sb = state.dashboard.sandboxes.find((s) => s.name === name);
          if (action === 'suspend' && sb) {
            sb.suspended = true;
            sb.phase = 'Suspended';
            sendJSON(res, 200, { message: `Suspended sandbox "${name}"` });
            return;
          }
          if (action === 'resume' && sb) {
            sb.suspended = false;
            sb.phase = 'Running';
            sendJSON(res, 200, { message: `Resuming sandbox "${name}"` });
            return;
          }
          if (action === 'checkpoint') {
            const cpName = `cp-${name}-${Date.now().toString(36).slice(-4)}`;
            state.dashboard.checkpoints.unshift({
              name: cpName,
              owner: state.dashboard.user_login,
              sourcePvc: `workspace-${name}`,
              sandboxName: name,
              snapshotClassName: 'rook-ceph-rbd-snapshot',
              readyToUse: true,
              restoreSize: '20Gi',
              createdAt: new Date().toISOString(),
            });
            sendJSON(res, 201, { checkpoint: cpName, message: `Created checkpoint "${cpName}" from "${name}"` });
            return;
          }
          if (action === 'delete') {
            state.dashboard.sandboxes = state.dashboard.sandboxes.filter((s) => s.name !== name);
            state.dashboard.claims = state.dashboard.claims.filter((c) => c.name !== name);
            sendJSON(res, 200, { message: `Deleted "${name}"` });
            return;
          }
        }

        const cpDelMatch = pathname.match(/^\/_control\/checkpoints\/([^/]+)\/delete$/);
        if (method === 'POST' && cpDelMatch) {
          const name = decodeURIComponent(cpDelMatch[1]);
          state.dashboard.checkpoints = state.dashboard.checkpoints.filter((c) => c.name !== name);
          sendJSON(res, 200, { message: `Deleted checkpoint "${name}"` });
          return;
        }

        const cjMatch = pathname.match(/^\/_control\/cronjobs\/([^/]+)\/trigger$/);
        if (method === 'POST' && cjMatch) {
          const name = decodeURIComponent(cjMatch[1]);
          const jobName = `${name}-manual-${Date.now().toString(36).slice(-4)}`;
          sendJSON(res, 201, { cronjob: name, job_name: jobName });
          return;
        }

        if (method === 'POST' && pathname === '/_control/preview/clear') {
          state.dashboard.active_preview = '';
          sendJSON(res, 200, { message: 'Cleared active preview target' });
          return;
        }

        if (method === 'GET' && pathname === '/_control/api/github/status') {
          sendJSON(res, 200, state.dashboard.github_auth);
          return;
        }

        if (method === 'POST' && pathname === '/_control/github/login') {
          const sb = parsed.searchParams.get('sandbox') || '';
          const flow: GitHubFlowStatus = {
            state: 'pending',
            sandbox_id: sb,
            user_code: 'MOCK-4242',
            verification_uri: 'https://github.com/login/device',
          };
          state.setGhFlow(flow);
          sendJSON(res, 200, flow);
          return;
        }

        if (method === 'POST' && pathname === '/_control/github/logout') {
          state.setGhFlow({ state: 'idle' });
          sendJSON(res, 200, { mode: 'none' });
          return;
        }

        const grantMatch = pathname.match(/^\/_control\/api\/sandboxes\/([^/]+)\/grants\/([^/]+)$/);
        if (grantMatch) {
          const sb = decodeURIComponent(grantMatch[1]);
          const provider = decodeURIComponent(grantMatch[2]);
          if (method === 'PUT') {
            const body = JSON.parse((await readBody(req)) || '{}') as { profile?: string };
            const list = (state.dashboard.sandbox_grants[sb] ??= []).filter((g) => g.provider !== provider);
            list.push({
              sandbox_id: sb,
              owner: state.dashboard.user_login,
              provider,
              profile: body.profile || 'read-only',
            });
            state.dashboard.sandbox_grants[sb] = list;
            sendJSON(res, 200, list[list.length - 1]);
            return;
          }
          if (method === 'DELETE') {
            state.dashboard.sandbox_grants[sb] = (state.dashboard.sandbox_grants[sb] ?? []).filter(
              (g) => g.provider !== provider,
            );
            res.statusCode = 204;
            res.end();
            return;
          }
        }

        const logsMatch = pathname.match(/^\/_control\/sandboxes\/([^/]+)\/logs$/);
        if (method === 'GET' && logsMatch) {
          const name = decodeURIComponent(logsMatch[1]);
          res.statusCode = 200;
          res.setHeader('Content-Type', 'text/plain; charset=utf-8');
          res.end(`[mock logs for ${name}]\n2026-12-31T14:00:00Z pty-supervisor started\n2026-12-31T14:00:02Z pi ready on :4096\n`);
          return;
        }

        next();
      });
    },
  };
}
