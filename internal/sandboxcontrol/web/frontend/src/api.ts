import type {
  Approval,
  CronJobInfo,
  DashboardData,
  GitHubAuthStatus,
  GitHubFlowStatus,
  Run,
  RunDetailData,
  RunEventsResponse,
} from './types';

async function requestJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers);
  headers.set('Accept', 'application/json');
  const res = await fetch(url, { ...init, headers });
  if (!res.ok) {
    const text = (await res.text()).trim();
    let msg = text || `HTTP ${res.status}`;
    try {
      const parsed = JSON.parse(text) as { error?: string };
      if (parsed.error) msg = parsed.error;
    } catch {
      // plain text error
    }
    throw new Error(msg);
  }
  if (res.status === 204) {
    return undefined as T;
  }
  return (await res.json()) as T;
}

export function fetchDashboard(): Promise<DashboardData> {
  return requestJSON<DashboardData>('/_control/api/dashboard');
}

export function fetchRuns(): Promise<{ runs: Run[] }> {
  return requestJSON<{ runs: Run[] }>('/_control/api/runs');
}

export function fetchCronJobs(): Promise<{ cronjobs: CronJobInfo[] }> {
  return requestJSON<{ cronjobs: CronJobInfo[] }>('/_control/api/cronjobs');
}

export function fetchRunDetail(id: string): Promise<RunDetailData> {
  return requestJSON<RunDetailData>(`/_control/api/runs/${encodeURIComponent(id)}/detail`);
}

export function fetchRunEvents(
  id: string,
  params: { tail?: number; after?: number; before?: number },
): Promise<RunEventsResponse> {
  const qs = new URLSearchParams();
  if (params.tail !== undefined) qs.set('tail', String(params.tail));
  if (params.after !== undefined) qs.set('after', String(params.after));
  if (params.before !== undefined) qs.set('before', String(params.before));
  return requestJSON<RunEventsResponse>(
    `/_control/api/runs/${encodeURIComponent(id)}/events?${qs.toString()}`,
  );
}

export function startDurableSession(payload: {
  title: string;
  preset: string;
  prompt: string;
}): Promise<Run> {
  return requestJSON<Run>('/_control/durable/sessions', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
}

export function steerRun(
  id: string,
  payload: { content: string; when_busy: string },
): Promise<{ status: string }> {
  return requestJSON<{ status: string }>(`/_control/api/runs/${encodeURIComponent(id)}/steer`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
}

export function approveRequest(
  approvalId: string,
  approvedGrants: Record<string, string[]>,
): Promise<Approval> {
  return requestJSON<Approval>(
    `/_control/api/approvals/${encodeURIComponent(approvalId)}/approve`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ approved_grants: approvedGrants }),
    },
  );
}

export function rejectRequest(approvalId: string, feedback: string): Promise<Approval> {
  return requestJSON<Approval>(
    `/_control/api/approvals/${encodeURIComponent(approvalId)}/reject`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ feedback }),
    },
  );
}

export function createSandbox(payload: {
  name?: string;
  template: string;
  ttl?: string;
  checkpoint?: string;
  pi_preset?: string;
  pi_skills?: string[];
  pi_extra_agents_md?: string;
}): Promise<{ message: string }> {
  return requestJSON<{ message: string }>('/_control/sandboxes', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
}

export function sandboxAction(
  name: string,
  action: 'suspend' | 'resume' | 'delete' | 'checkpoint',
): Promise<{ message: string }> {
  return requestJSON<{ message: string }>(
    `/_control/sandboxes/${encodeURIComponent(name)}/${action}`,
    { method: 'POST' },
  );
}

export function deleteCheckpoint(name: string): Promise<{ message: string }> {
  return requestJSON<{ message: string }>(
    `/_control/checkpoints/${encodeURIComponent(name)}/delete`,
    { method: 'POST' },
  );
}

export function triggerCronJob(name: string): Promise<{ cronjob: string; job_name: string }> {
  return requestJSON<{ cronjob: string; job_name: string }>(
    `/_control/cronjobs/${encodeURIComponent(name)}/trigger`,
    { method: 'POST' },
  );
}

export function clearPreview(): Promise<{ message: string }> {
  return requestJSON<{ message: string }>('/_control/preview/clear', { method: 'POST' });
}

export function fetchGitHubStatus(): Promise<GitHubAuthStatus> {
  return requestJSON<GitHubAuthStatus>('/_control/api/github/status');
}

export function startGitHubLogin(sandbox: string): Promise<GitHubFlowStatus> {
  return requestJSON<GitHubFlowStatus>(
    `/_control/github/login?sandbox=${encodeURIComponent(sandbox)}`,
    { method: 'POST' },
  );
}

export function revokeGitHubLogin(sandbox: string): Promise<unknown> {
  return requestJSON<unknown>(
    `/_control/github/logout?sandbox=${encodeURIComponent(sandbox)}`,
    { method: 'POST' },
  );
}

export function putMCPGrant(
  sandbox: string,
  provider: string,
  body: Record<string, unknown>,
): Promise<unknown> {
  return requestJSON<unknown>(
    `/_control/api/sandboxes/${encodeURIComponent(sandbox)}/grants/${encodeURIComponent(provider)}`,
    {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    },
  );
}

export function deleteMCPGrant(sandbox: string, provider: string): Promise<void> {
  return requestJSON<void>(
    `/_control/api/sandboxes/${encodeURIComponent(sandbox)}/grants/${encodeURIComponent(provider)}`,
    { method: 'DELETE' },
  );
}

export function fetchVAPIDPublicKey(): Promise<{ public_key: string }> {
  return requestJSON<{ public_key: string }>('/_control/api/push/vapid-public-key');
}

export function subscribePush(subscription: PushSubscriptionJSON): Promise<void> {
  return requestJSON<void>('/_control/api/push/subscribe', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(subscription),
  });
}

export function unsubscribePush(endpoint: string): Promise<void> {
  return requestJSON<void>('/_control/api/push/unsubscribe', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ endpoint }),
  });
}
