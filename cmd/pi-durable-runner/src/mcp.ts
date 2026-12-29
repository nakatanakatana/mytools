export interface MCPToolSpec {
  name: string;
  description: string;
  inputSchema: Record<string, unknown>;
  server: string;
}

export interface MCPClientOptions {
  baseUrl: string;
  runnerToken: string;
  timeoutMs?: number;
}

interface JSONRPCResponse {
  jsonrpc?: string;
  id?: unknown;
  result?: unknown;
  error?: { code?: number; message?: string };
}

export class AgentGatewayMCPClient {
  private readonly baseUrl: string;
  private readonly runnerToken: string;
  private readonly timeoutMs: number;
  private nextId = 1;

  constructor(opts: MCPClientOptions) {
    this.baseUrl = opts.baseUrl.replace(/\/+$/, "");
    this.runnerToken = opts.runnerToken;
    this.timeoutMs = opts.timeoutMs ?? 60_000;
  }

  async listTools(runId: string, serverPath: string): Promise<MCPToolSpec[]> {
    const resp = await this.rpc(runId, serverPath, "tools/list", {});
    const result = resp.result as { tools?: Array<{ name?: string; description?: string; inputSchema?: Record<string, unknown> }> } | undefined;
    if (!result?.tools || !Array.isArray(result.tools)) {
      return [];
    }
    return result.tools
      .filter((t): t is { name: string; description?: string; inputSchema?: Record<string, unknown> } => typeof t.name === "string" && t.name.length > 0)
      .map((t) => ({
        name: t.name,
        description: t.description ?? "",
        inputSchema: t.inputSchema ?? { type: "object", properties: {} },
        server: serverPath,
      }));
  }

  async callTool(
    runId: string,
    serverPath: string,
    toolName: string,
    args: Record<string, unknown>,
  ): Promise<{ text: string; isError: boolean }> {
    const resp = await this.rpc(runId, serverPath, "tools/call", {
      name: toolName,
      arguments: args,
    });
    if (resp.error) {
      return {
        text: `MCP error (${resp.error.code ?? -1}): ${resp.error.message ?? "unknown error"}`,
        isError: true,
      };
    }
    const result = resp.result as {
      content?: Array<{ type?: string; text?: string }>;
      isError?: boolean;
    } | undefined;
    const texts = (result?.content ?? [])
      .map((c) => (typeof c.text === "string" ? c.text : JSON.stringify(c)))
      .filter((s) => s.length > 0);
    return {
      text: texts.join("\n") || JSON.stringify(result ?? {}),
      isError: Boolean(result?.isError),
    };
  }

  private async rpc(
    runId: string,
    serverPath: string,
    method: string,
    params: Record<string, unknown>,
  ): Promise<JSONRPCResponse> {
    const url = `${this.baseUrl}${serverPath.startsWith("/") ? "" : "/"}${serverPath}`;
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), this.timeoutMs);
    try {
      const res = await fetch(url, {
        method: "POST",
        signal: controller.signal,
        headers: {
          "content-type": "application/json",
          accept: "application/json, text/event-stream",
          "x-runner-token": this.runnerToken,
          "x-runner-sandbox-id": runId,
        },
        body: JSON.stringify({
          jsonrpc: "2.0",
          id: this.nextId++,
          method,
          params,
        }),
      });
      const raw = await res.text();
      if (!res.ok) {
        return {
          error: { code: res.status, message: `HTTP ${res.status}: ${raw.slice(0, 500)}` },
        };
      }
      return parseMCPBody(raw);
    } catch (err) {
      return {
        error: { code: -32000, message: err instanceof Error ? err.message : String(err) },
      };
    } finally {
      clearTimeout(timer);
    }
  }
}

export function parseMCPBody(raw: string): JSONRPCResponse {
  const trimmed = raw.trim();
  if (!trimmed) {
    return {};
  }
  if (trimmed.startsWith("{")) {
    return JSON.parse(trimmed) as JSONRPCResponse;
  }
  // Parse Streamable HTTP SSE format (data: {...}).
  const lines = trimmed.split(/\r?\n/);
  let lastJson: JSONRPCResponse = {};
  for (const line of lines) {
    if (line.startsWith("data:")) {
      const payload = line.slice(5).trim();
      if (payload && payload !== "[DONE]") {
        try {
          lastJson = JSON.parse(payload) as JSONRPCResponse;
        } catch {
          // ignore non-JSON keepalive lines
        }
      }
    }
  }
  return lastJson;
}
