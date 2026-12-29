export interface SandboxExecClientOptions {
  sandboxControlUrl: string;
  runnerToken: string;
  timeoutMs?: number;
}

export interface ExecResult {
  stdout: string;
  stderr: string;
  exit_code: number;
  timed_out?: boolean;
}

export class SandboxExecClient {
  private readonly baseUrl: string;
  private readonly runnerToken: string;
  private readonly timeoutMs: number;

  constructor(opts: SandboxExecClientOptions) {
    this.baseUrl = opts.sandboxControlUrl.replace(/\/+$/, "");
    this.runnerToken = opts.runnerToken;
    this.timeoutMs = opts.timeoutMs ?? 180_000;
  }

  async exec(runId: string, command: string, workdir?: string, timeoutSeconds?: number): Promise<ExecResult> {
    const res = await this.post(runId, "/sandbox/exec", {
      command,
      workdir,
      timeout_seconds: timeoutSeconds,
    });
    return res as ExecResult;
  }

  async readFile(runId: string, path: string): Promise<{ path: string; content: string; size: number }> {
    const res = await this.post(runId, "/sandbox/fs/read", { path });
    return res as { path: string; content: string; size: number };
  }

  async writeFile(runId: string, path: string, content: string): Promise<{ path: string; bytes: number }> {
    const res = await this.post(runId, "/sandbox/fs/write", { path, content });
    return res as { path: string; bytes: number };
  }

  private async post(runId: string, suffix: string, body: Record<string, unknown>): Promise<unknown> {
    const url = `${this.baseUrl}/internal/runs/${encodeURIComponent(runId)}${suffix}`;
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), this.timeoutMs);
    try {
      const res = await fetch(url, {
        method: "POST",
        signal: controller.signal,
        headers: {
          "content-type": "application/json",
          "x-runner-token": this.runnerToken,
        },
        body: JSON.stringify(body),
      });
      const text = await res.text();
      if (!res.ok) {
        throw new Error(`sandbox delegation HTTP ${res.status}: ${text.slice(0, 500)}`);
      }
      return JSON.parse(text);
    } finally {
      clearTimeout(timer);
    }
  }
}
