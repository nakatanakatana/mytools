import http from "node:http";
import { timingSafeEqual } from "node:crypto";
import path from "node:path";
import { DurableRunner, type InputRunRequest, type StartRunRequest } from "./runner.js";

const PORT = Number(process.env.PORT ?? "8085");
const DATA_DIR = process.env.DATA_DIR ?? "/var/lib/pi-durable";
const DB_PATH = process.env.PI_DURABLE_DB_PATH ?? path.join(DATA_DIR, "sessions.db");
const BIFROST_URL_OVERRIDE = (process.env.BIFROST_URL ?? "").trim();
const BIFROST_URL = BIFROST_URL_OVERRIDE || "http://agentgateway.proxy.svc.cluster.local:3000/llm/v1";
const BIFROST_API_KEY = process.env.BIFROST_API_KEY ?? "";
const DEFAULT_MODEL = process.env.BIFROST_MODEL ?? "deepseek-v4.1-flash";
const MODELS_CONFIG_PATH = (process.env.MODELS_CONFIG_PATH ?? "").trim();
const AGENTGATEWAY_URL = process.env.AGENTGATEWAY_URL ?? "http://agentgateway.proxy.svc.cluster.local:3000";
const SANDBOX_CONTROL_URL = process.env.SANDBOX_CONTROL_URL ?? "http://sandbox-control.agent-sandbox-system.svc.cluster.local:8080";
const RUNNER_AUTH_TOKEN = (process.env.RUNNER_AUTH_TOKEN ?? "").trim();
const ALLOW_UNAUTHENTICATED_RUNNER = (process.env.ALLOW_UNAUTHENTICATED_RUNNER ?? "").trim().toLowerCase() === "true";
const SESSION_RETENTION_DAYS = Number(process.env.SESSION_RETENTION_DAYS ?? "30");
const SKILLS_DIRS = (process.env.SKILLS_DIRS ?? "/opt/superpowers/skills")
  .split(",")
  .map((s) => s.trim())
  .filter(Boolean);
const PRESETS_DIR = (process.env.PRESETS_DIR ?? "").trim();

export interface HTTPServerOptions {
  authToken?: string;
  allowUnauthenticated?: boolean;
}

export function authorizeRequest(
  req: http.IncomingMessage,
  expectedToken: string = RUNNER_AUTH_TOKEN,
  allowUnauthenticated: boolean = ALLOW_UNAUTHENTICATED_RUNNER,
): boolean {
  if (!expectedToken) {
    return allowUnauthenticated;
  }
  const rawHeader = req.headers["x-runner-token"];
  const got = (Array.isArray(rawHeader) ? rawHeader[0] : (rawHeader ?? "")).trim();
  if (!got) {
    return false;
  }
  const gotBuf = Buffer.from(got, "utf8");
  const expectedBuf = Buffer.from(expectedToken, "utf8");
  if (gotBuf.length !== expectedBuf.length) {
    return false;
  }
  return timingSafeEqual(gotBuf, expectedBuf);
}

async function readJSON<T>(req: http.IncomingMessage): Promise<T> {
  const chunks: Buffer[] = [];
  let total = 0;
  for await (const chunk of req) {
    const buf = Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk);
    total += buf.length;
    if (total > 2 * 1024 * 1024) {
      throw new Error("request body too large");
    }
    chunks.push(buf);
  }
  return JSON.parse(Buffer.concat(chunks).toString("utf8")) as T;
}

function sendJSON(res: http.ServerResponse, status: number, body: unknown): void {
  res.writeHead(status, { "content-type": "application/json" });
  res.end(JSON.stringify(body));
}

export function createHTTPServer(runner: DurableRunner, opts: HTTPServerOptions = {}): http.Server {
  const authToken = opts.authToken !== undefined ? opts.authToken.trim() : RUNNER_AUTH_TOKEN;
  const allowUnauthenticated = opts.allowUnauthenticated ?? ALLOW_UNAUTHENTICATED_RUNNER;

  return http.createServer(async (req, res) => {
    try {
      const url = new URL(req.url ?? "/", "http://localhost");
      const method = req.method ?? "GET";

      if (method === "GET" && (url.pathname === "/healthz" || url.pathname === "/readyz")) {
        sendJSON(res, 200, { status: "ok" });
        return;
      }

      if (!authorizeRequest(req, authToken, allowUnauthenticated)) {
        sendJSON(res, 401, { error: "unauthorized" });
        return;
      }
      if (method === "POST" && url.pathname === "/v1/runs") {
        const body = await readJSON<StartRunRequest>(req);
        if (!body.run_id || !body.prompt) {
          sendJSON(res, 400, { error: "run_id and prompt are required" });
          return;
        }
        const result = await runner.startRun(body);
        sendJSON(res, 202, result);
        return;
      }

      const inputMatch = url.pathname.match(/^\/v1\/runs\/([^/]+)\/input$/);
      if (method === "POST" && inputMatch) {
        const runId = decodeURIComponent(inputMatch[1]);
        const body = await readJSON<InputRunRequest>(req);
        if (!body.content) {
          sendJSON(res, 400, { error: "content is required" });
          return;
        }
        const result = await runner.submitInput(runId, body);
        sendJSON(res, 202, result);
        return;
      }

      const abortMatch = url.pathname.match(/^\/v1\/runs\/([^/]+)\/abort$/);
      if (method === "POST" && abortMatch) {
        const runId = decodeURIComponent(abortMatch[1]);
        const result = await runner.abortRun(runId);
        sendJSON(res, 200, result);
        return;
      }

      const eventsMatch = url.pathname.match(/^\/v1\/runs\/([^/]+)\/events$/);
      if (method === "GET" && eventsMatch) {
        const runId = decodeURIComponent(eventsMatch[1]);
        const afterId = Number(url.searchParams.get("after") ?? "0") || 0;
        const beforeId = Number(url.searchParams.get("before") ?? "0") || 0;
        const tail = Number(url.searchParams.get("tail") ?? "0") || 0;
        const limit = Number(url.searchParams.get("limit") ?? "0") || 0;
        const accept = String(req.headers.accept ?? "");
        if (accept.includes("text/event-stream")) {
          res.writeHead(200, {
            "content-type": "text/event-stream",
            "cache-control": "no-cache",
            connection: "keep-alive",
          });
          for (const ev of runner.listEvents(runId, afterId)) {
            res.write(`id: ${ev.id}\ndata: ${JSON.stringify(ev)}\n\n`);
          }
          const unsubscribe = runner.subscribe(runId, (ev) => {
            res.write(`id: ${ev.id}\ndata: ${JSON.stringify(ev)}\n\n`);
          });
          const keepalive = setInterval(() => {
            res.write(": keepalive\n\n");
          }, 15_000);
          req.on("close", () => {
            clearInterval(keepalive);
            unsubscribe();
          });
          return;
        }
        sendJSON(res, 200, runner.queryEvents(runId, { afterId, beforeId, tail, limit }));
        return;
      }

      sendJSON(res, 404, { error: "not found" });
    } catch (err) {
      if (err instanceof URIError) {
        sendJSON(res, 400, { error: "malformed URL encoding" });
        return;
      }
      const msg = err instanceof Error ? err.message : String(err);
      if (!res.headersSent) {
        sendJSON(res, 500, { error: msg });
      }
    }
  });
}

async function main(): Promise<void> {
  const runner = await DurableRunner.open({
    dbPath: DB_PATH,
    bifrostUrl: BIFROST_URL,
    bifrostUrlOverride: BIFROST_URL_OVERRIDE || undefined,
    bifrostApiKey: BIFROST_API_KEY,
    defaultModel: DEFAULT_MODEL,
    modelsConfigPath: MODELS_CONFIG_PATH || undefined,
    agentgatewayUrl: AGENTGATEWAY_URL,
    sandboxControlUrl: SANDBOX_CONTROL_URL,
    runnerToken: RUNNER_AUTH_TOKEN,
    retentionDays: Number.isFinite(SESSION_RETENTION_DAYS) ? SESSION_RETENTION_DAYS : 30,
    skillsDirs: SKILLS_DIRS,
    presetsDir: PRESETS_DIR || undefined,
  });

  const server = createHTTPServer(runner);
  server.listen(PORT, () => {
    console.log(
      `[pi-durable-runner] listening on :${PORT} db=${DB_PATH} model=${DEFAULT_MODEL} modelsConfig=${MODELS_CONFIG_PATH || "inline"} retentionDays=${Number.isFinite(SESSION_RETENTION_DAYS) ? SESSION_RETENTION_DAYS : 30} skillsDirs=${SKILLS_DIRS.join(",") || "none"} presetsDir=${PRESETS_DIR || "none"}`,
    );
  });

  const shutdown = async () => {
    server.close();
    await runner.close();
    process.exit(0);
  };
  process.on("SIGINT", shutdown);
  process.on("SIGTERM", shutdown);
}

if (import.meta.url === `file://${process.argv[1]}`) {
  main().catch((err) => {
    console.error("[pi-durable-runner] fatal:", err);
    process.exit(1);
  });
}
