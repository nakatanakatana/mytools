import { Client } from "@modelcontextprotocol/sdk/client/index.js";
import { StreamableHTTPClientTransport } from "@modelcontextprotocol/sdk/client/streamableHttp.js";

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

export class AgentGatewayMCPClient {
  private readonly baseUrl: string;
  private readonly runnerToken: string;
  private readonly timeoutMs: number;

  constructor(opts: MCPClientOptions) {
    this.baseUrl = opts.baseUrl.replace(/\/+$/, "");
    this.runnerToken = opts.runnerToken;
    this.timeoutMs = opts.timeoutMs ?? 60_000;
  }

  async listTools(runId: string, serverPath: string): Promise<MCPToolSpec[]> {
    return this.withClient(runId, serverPath, async (client, signal) => {
      const result = await client.listTools(undefined, { signal, timeout: this.timeoutMs });
      return (result.tools ?? []).map((t) => ({
        name: t.name,
        description: t.description ?? "",
        inputSchema: (t.inputSchema as Record<string, unknown>) ?? { type: "object", properties: {} },
        server: serverPath,
      }));
    });
  }

  async callTool(
    runId: string,
    serverPath: string,
    toolName: string,
    args: Record<string, unknown>,
  ): Promise<{ text: string; isError: boolean }> {
    try {
      return await this.withClient(runId, serverPath, async (client, signal) => {
        const result = await client.callTool(
          { name: toolName, arguments: args },
          undefined,
          { signal, timeout: this.timeoutMs },
        );
        const content = Array.isArray(result.content) ? result.content : [];
        const texts = content
          .map((c: unknown) => {
            if (typeof c === "object" && c !== null && "text" in c && typeof (c as { text: unknown }).text === "string") {
              return (c as { text: string }).text;
            }
            return JSON.stringify(c);
          })
          .filter((s: string) => s.length > 0);
        return {
          text: texts.join("\n") || JSON.stringify(result ?? {}),
          isError: Boolean(result.isError),
        };
      });
    } catch (err) {
      return {
        text: `MCP error: ${err instanceof Error ? err.message : String(err)}`,
        isError: true,
      };
    }
  }

  private async withClient<T>(
    runId: string,
    serverPath: string,
    fn: (client: Client, signal: AbortSignal) => Promise<T>,
  ): Promise<T> {
    const url = new URL(`${this.baseUrl}${serverPath.startsWith("/") ? "" : "/"}${serverPath}`);
    const transport = new StreamableHTTPClientTransport(url, {
      requestInit: {
        headers: {
          "x-runner-token": this.runnerToken,
          "x-runner-sandbox-id": runId,
        },
      },
    });
    const client = new Client({ name: "pi-durable-runner", version: "0.1.0" });
    const signal = AbortSignal.timeout(this.timeoutMs);
    try {
      await client.connect(transport, { signal, timeout: this.timeoutMs });
      return await fn(client, signal);
    } finally {
      await client.close().catch(() => undefined);
    }
  }
}
