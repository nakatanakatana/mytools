import fs from "node:fs";
import { DatabaseSync } from "node:sqlite";
import { BACKGROUND_CONTEXT } from "@earendil-works/chord/context";
import { createModels, createProvider, type MutableModels } from "@earendil-works/pi-ai/models";
import type { OpenAICompletionsCompat } from "@earendil-works/pi-ai";
import * as openaiCompletions from "@earendil-works/pi-ai/api/openai-completions";
import {
  Harness,
  MemoryStorage,
  createRegistry,
  defineExtension,
  defineTool,
  section,
  type ConversationId,
  type EntryId,
  type Extension,
  type Storage,
} from "@earendil-works/pi-durable";
import { openNodeSqliteStorage } from "@earendil-works/pi-durable/storage/sqlite/node";
import { AgentGatewayMCPClient } from "./mcp.js";
import { SandboxExecClient } from "./sandbox-exec.js";
import { SkillCatalog } from "./skills.js";

export interface RunnerEvent {
  id: number;
  run_id: string;
  timestamp: string;
  kind: "status" | "assistant" | "tool_call" | "tool_result" | "steering" | "error";
  title: string;
  detail: string;
}

export interface StartRunRequest {
  run_id: string;
  prompt: string;
  system_prompt?: string;
  model?: string;
  preset?: string;
}

export interface InputRunRequest {
  content: string;
  when_busy?: "steer" | "followUp";
  actor?: string;
}

export interface DurableRunnerConfig {
  dbPath?: string; // Empty or ":memory:" uses MemoryStorage + in-memory sqlite index
  bifrostUrl: string;
  bifrostUrlOverride?: string;
  bifrostApiKey?: string;
  defaultModel: string;
  modelsConfigPath?: string;
  agentgatewayUrl: string;
  sandboxControlUrl: string;
  runnerToken: string;
  retentionDays?: number; // Default 30; <= 0 disables automatic pruning
  pruneIntervalMs?: number; // Default 1 hour; <= 0 disables background timer
  skillsDirs?: string[]; // Directories containing <skill>/SKILL.md (e.g. /opt/superpowers/skills)
  presetsDir?: string; // Optional directory containing preset-<name>.md overrides
  models?: MutableModels; // Optional override for unit tests
}

const DEFAULT_RETENTION_DAYS = 30;
const DEFAULT_PRUNE_INTERVAL_MS = 60 * 60 * 1000;

const DEFAULT_SYSTEM_PROMPT = [
  "You are a durable infrastructure operations and software engineering agent.",
  "Use `mcp_list_tools` and `mcp_call_tool` to interact with `/mcp/k8s`, `/mcp/grafana`, `/mcp/github`, and `/mcp/approval`.",
  "For read-only triage and Tier 1/2 MCP operations, prefer MCP tools directly without starting a sandbox.",
  "When code edits, builds, or tests are required (e.g. cloning a repo, running `kustomize build` or `go test`, and pushing a PR), use `sandbox_bash`, `sandbox_read_file`, and `sandbox_write_file` which execute inside an isolated `pi-ephemeral` sandbox.",
  "If a Tier 2 high-risk action or write escalation is required, call `mcp_call_tool` with server `/mcp/approval` and tool `sandbox_request_approval`.",
  "When investigation or remediation is complete, ALWAYS call `mcp_call_tool` with server `/mcp/approval` and tool `sandbox_submit_report`.",
].join("\n");

export class DurableRunner {
  private readonly cfg: DurableRunnerConfig;
  private readonly harness: Harness;
  private readonly opsExtension: Extension;
  private readonly metaDB: DatabaseSync;
  private readonly mcp: AgentGatewayMCPClient;
  private readonly sandboxExec: SandboxExecClient;
  private readonly skills: SkillCatalog;
  private readonly subscribers = new Map<string, Set<(ev: RunnerEvent) => void>>();
  private readonly convToRun = new Map<number, string>();
  private readonly runToConv = new Map<string, ConversationId>();
  private readonly retentionDays: number;
  private pruneTimer?: ReturnType<typeof setInterval>;

  private constructor(
    cfg: DurableRunnerConfig,
    harness: Harness,
    opsExtension: Extension,
    metaDB: DatabaseSync,
    mcp: AgentGatewayMCPClient,
    sandboxExec: SandboxExecClient,
    skills: SkillCatalog,
  ) {
    this.cfg = cfg;
    this.harness = harness;
    this.opsExtension = opsExtension;
    this.metaDB = metaDB;
    this.mcp = mcp;
    this.sandboxExec = sandboxExec;
    this.skills = skills;
    this.retentionDays = cfg.retentionDays ?? DEFAULT_RETENTION_DAYS;

    // Load persisted run_id <-> conversation_id mappings on startup.
    const rows = this.metaDB.prepare("SELECT run_id, conversation_id FROM runner_sessions").all() as Array<{
      run_id: string;
      conversation_id: string;
    }>;
    for (const row of rows) {
      const convId = Number(row.conversation_id) as ConversationId;
      this.runToConv.set(row.run_id, convId);
      this.convToRun.set(Number(convId), row.run_id);
    }

    if (this.retentionDays > 0) {
      this.pruneExpiredSessions();
      const intervalMs = cfg.pruneIntervalMs ?? DEFAULT_PRUNE_INTERVAL_MS;
      if (intervalMs > 0) {
        this.pruneTimer = setInterval(() => {
          try {
            this.pruneExpiredSessions();
          } catch (err) {
            console.error("[pi-durable-runner] pruneExpiredSessions failed:", err);
          }
        }, intervalMs);
        this.pruneTimer.unref();
      }
    }
  }

  static async open(cfg: DurableRunnerConfig): Promise<DurableRunner> {
    const useMemory = !cfg.dbPath || cfg.dbPath === ":memory:";
    const storage: Storage = useMemory
      ? new MemoryStorage()
      : await openNodeSqliteStorage(cfg.dbPath!);

    const metaDB = new DatabaseSync(useMemory ? ":memory:" : cfg.dbPath!);
    if (!useMemory) {
      metaDB.exec("PRAGMA journal_mode = WAL; PRAGMA busy_timeout = 5000;");
    }
    metaDB.exec(`
      CREATE TABLE IF NOT EXISTS runner_sessions (
        run_id TEXT PRIMARY KEY,
        conversation_id TEXT NOT NULL,
        created_at TEXT NOT NULL
      );
      CREATE TABLE IF NOT EXISTS runner_events (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        run_id TEXT NOT NULL,
        timestamp TEXT NOT NULL,
        kind TEXT NOT NULL,
        title TEXT NOT NULL,
        detail TEXT NOT NULL
      );
      CREATE INDEX IF NOT EXISTS runner_events_run_idx ON runner_events(run_id, id);
    `);

    const mcp = new AgentGatewayMCPClient({
      baseUrl: cfg.agentgatewayUrl,
      runnerToken: cfg.runnerToken,
    });
    const sandboxExec = new SandboxExecClient({
      sandboxControlUrl: cfg.sandboxControlUrl,
      runnerToken: cfg.runnerToken,
    });
    const skills = new SkillCatalog(cfg.skillsDirs ?? [], cfg.presetsDir);

    // Late-bound reference so tool closures can record timeline events and resolve run_id.
    let runnerRef: DurableRunner | null = null;
    const resolveRunId = (convId: ConversationId): string => runnerRef?.convToRun.get(Number(convId)) ?? String(convId);
    const record = (runId: string, kind: RunnerEvent["kind"], title: string, detail: string) => {
      runnerRef?.recordEvent(runId, kind, title, detail);
    };

    const mcpListTool = defineTool({
      name: "mcp_list_tools",
      description: "List available MCP tools on an agentgateway MCP server (/mcp/k8s, /mcp/grafana, /mcp/github, or /mcp/approval).",
      parameters: {
        type: "object",
        properties: {
          server: {
            type: "string",
            enum: ["/mcp/k8s", "/mcp/grafana", "/mcp/github", "/mcp/approval"],
            description: "MCP server path on agentgateway.",
          },
        },
        required: ["server"],
      } as const,
      replay: "safe",
      execute: async (rawArgs, api) => {
        const args = rawArgs as { server: string };
        const runId = resolveRunId(api.conversationId);
        record(runId, "tool_call", `mcp_list_tools(${args.server})`, JSON.stringify(args));
        const tools = await mcp.listTools(runId, args.server);
        const text = JSON.stringify(tools, null, 2);
        record(runId, "tool_result", `mcp_list_tools(${args.server})`, `${tools.length} tools available`);
        return { output: [{ type: "text", text }] };
      },
    });

    const mcpCallTool = defineTool({
      name: "mcp_call_tool",
      description: "Call a tool on an agentgateway MCP server (/mcp/k8s, /mcp/grafana, /mcp/github, or /mcp/approval).",
      parameters: {
        type: "object",
        properties: {
          server: {
            type: "string",
            enum: ["/mcp/k8s", "/mcp/grafana", "/mcp/github", "/mcp/approval"],
            description: "MCP server path on agentgateway.",
          },
          tool: { type: "string", description: "MCP tool name." },
          arguments: { type: "object", description: "Tool arguments object." },
        },
        required: ["server", "tool"],
      } as const,
      replay: "unsafe",
      execute: async (rawArgs, api) => {
        const args = rawArgs as { server: string; tool: string; arguments?: Record<string, unknown> };
        const runId = resolveRunId(api.conversationId);
        record(runId, "tool_call", `${args.server}:${args.tool}`, JSON.stringify(args.arguments ?? {}));
        const res = await mcp.callTool(runId, args.server, args.tool, args.arguments ?? {});
        record(
          runId,
          res.isError ? "error" : "tool_result",
          `${args.server}:${args.tool}`,
          res.text.slice(0, 2000),
        );
        const shouldTerminate =
          !res.isError &&
          args.server === "/mcp/approval" &&
          (args.tool === "sandbox_request_approval" || args.tool === "sandbox_submit_report");
        return {
          output: [{ type: "text", text: res.text }],
          isError: res.isError,
          ...(shouldTerminate ? { control: { terminate: true } } : {}),
        };
      },
    });

    const sandboxBashTool = defineTool({
      name: "sandbox_bash",
      description: "Execute a shell command inside an isolated pi-ephemeral sandbox (/workspace). Lazily provisions the sandbox on first use.",
      parameters: {
        type: "object",
        properties: {
          command: { type: "string", description: "Shell command to run in /workspace." },
          workdir: { type: "string", description: "Optional working directory inside /workspace." },
          timeout_seconds: { type: "number", description: "Timeout in seconds (default 120, max 300)." },
        },
        required: ["command"],
      } as const,
      replay: "unsafe",
      execute: async (rawArgs, api) => {
        const args = rawArgs as { command: string; workdir?: string; timeout_seconds?: number };
        const runId = resolveRunId(api.conversationId);
        record(runId, "tool_call", "sandbox_bash", args.command);
        try {
          const res = await sandboxExec.exec(runId, args.command, args.workdir, args.timeout_seconds);
          const out = `exit_code: ${res.exit_code}${res.timed_out ? " (timed out)" : ""}\nstdout:\n${res.stdout}\nstderr:\n${res.stderr}`;
          record(runId, res.exit_code === 0 ? "tool_result" : "error", "sandbox_bash", out.slice(0, 2000));
          return { output: [{ type: "text", text: out }], isError: res.exit_code !== 0 };
        } catch (err) {
          const msg = err instanceof Error ? err.message : String(err);
          record(runId, "error", "sandbox_bash", msg);
          return { output: [{ type: "text", text: msg }], isError: true };
        }
      },
    });

    const sandboxReadFileTool = defineTool({
      name: "sandbox_read_file",
      description: "Read a file inside the isolated pi-ephemeral sandbox (/workspace).",
      parameters: {
        type: "object",
        properties: {
          path: { type: "string", description: "Relative or /workspace-scoped path to read." },
        },
        required: ["path"],
      } as const,
      replay: "safe",
      execute: async (rawArgs, api) => {
        const args = rawArgs as { path: string };
        const runId = resolveRunId(api.conversationId);
        record(runId, "tool_call", "sandbox_read_file", args.path);
        try {
          const res = await sandboxExec.readFile(runId, args.path);
          record(runId, "tool_result", "sandbox_read_file", `${res.path} (${res.size} bytes)`);
          return { output: [{ type: "text", text: res.content }] };
        } catch (err) {
          const msg = err instanceof Error ? err.message : String(err);
          record(runId, "error", "sandbox_read_file", msg);
          return { output: [{ type: "text", text: msg }], isError: true };
        }
      },
    });

    const sandboxWriteFileTool = defineTool({
      name: "sandbox_write_file",
      description: "Write a file inside the isolated pi-ephemeral sandbox (/workspace).",
      parameters: {
        type: "object",
        properties: {
          path: { type: "string", description: "Relative or /workspace-scoped path to write." },
          content: { type: "string", description: "Full file contents to write." },
        },
        required: ["path", "content"],
      } as const,
      replay: "unsafe",
      execute: async (rawArgs, api) => {
        const args = rawArgs as { path: string; content: string };
        const runId = resolveRunId(api.conversationId);
        record(runId, "tool_call", "sandbox_write_file", `${args.path} (${args.content.length} bytes)`);
        try {
          const res = await sandboxExec.writeFile(runId, args.path, args.content);
          record(runId, "tool_result", "sandbox_write_file", `wrote ${res.bytes} bytes to ${res.path}`);
          return { output: [{ type: "text", text: `Wrote ${res.bytes} bytes to ${res.path}` }] };
        } catch (err) {
          const msg = err instanceof Error ? err.message : String(err);
          record(runId, "error", "sandbox_write_file", msg);
          return { output: [{ type: "text", text: msg }], isError: true };
        }
      },
    });

    const skillListTool = defineTool({
      name: "skill_list",
      description: "List available workflow skills (e.g. brainstorming, writing-plans, executing-plans, test-driven-development, verification-before-completion).",
      parameters: {
        type: "object",
        properties: {},
      } as const,
      replay: "safe",
      execute: async (_rawArgs, api) => {
        const runId = resolveRunId(api.conversationId);
        const list = skills.list();
        record(runId, "tool_call", "skill_list", "{}");
        record(runId, "tool_result", "skill_list", `${list.length} skills available`);
        return { output: [{ type: "text", text: JSON.stringify(list, null, 2) }] };
      },
    });

    const skillReadTool = defineTool({
      name: "skill_read",
      description: "Read the full SKILL.md instructions for a named workflow skill.",
      parameters: {
        type: "object",
        properties: {
          name: { type: "string", description: "Exact skill name from skill_list (e.g. brainstorming, writing-plans, executing-plans)." },
        },
        required: ["name"],
      } as const,
      replay: "safe",
      execute: async (rawArgs, api) => {
        const args = rawArgs as { name: string };
        const runId = resolveRunId(api.conversationId);
        record(runId, "tool_call", `skill_read(${args.name})`, JSON.stringify(args));
        const content = skills.read(args.name);
        if (!content) {
          const msg = `skill not found: ${args.name}`;
          record(runId, "error", `skill_read(${args.name})`, msg);
          return { output: [{ type: "text", text: msg }], isError: true };
        }
        record(runId, "tool_result", `skill_read(${args.name})`, `${content.length} chars`);
        return { output: [{ type: "text", text: content }] };
      },
    });

    const skillCatalogSummary = skills.renderCatalogSummary();
    const opsExtension = defineExtension({
      name: "durable-ops",
      tools: [mcpListTool, mcpCallTool, sandboxBashTool, sandboxReadFileTool, sandboxWriteFileTool, skillListTool, skillReadTool],
      sections: [
        section("durable-ops-instructions", () => DEFAULT_SYSTEM_PROMPT),
        ...(skillCatalogSummary ? [section("durable-skills-catalog", () => skillCatalogSummary)] : []),
      ],
    });
    const registry = createRegistry();
    registry.install(opsExtension);

    const models =
      cfg.models ??
      (cfg.modelsConfigPath
        ? loadModelsFromFile(cfg.modelsConfigPath, {
            overrideBaseUrl: cfg.bifrostUrlOverride,
            apiKey: cfg.bifrostApiKey,
            runnerToken: cfg.runnerToken,
          })
        : buildBifrostModels(cfg.bifrostUrl, cfg.bifrostApiKey ?? "", cfg.defaultModel, cfg.runnerToken));

    const harness = await Harness.open(
      storage,
      {
        models,
        registry,
        onReport: (report) => {
          console.error("[pi-durable-runner] report:", report.kind, report.error);
        },
      },
      BACKGROUND_CONTEXT,
    );
    harness.resume();

    runnerRef = new DurableRunner(cfg, harness, opsExtension, metaDB, mcp, sandboxExec, skills);
    return runnerRef;
  }

  async startRun(req: StartRunRequest): Promise<{ run_id: string; conversation_id: string }> {
    const existing = this.runToConv.get(req.run_id);
    if (existing) {
      await this.submitInput(req.run_id, { content: req.prompt, when_busy: "followUp" });
      return { run_id: req.run_id, conversation_id: String(existing) };
    }

    const modelId = req.model?.trim() || this.cfg.defaultModel;
    const conv = await this.harness.createConversation(
      {
        ownership: { kind: "ownerless" },
        agent: {
          model: { provider: "bifrost", modelId },
          extensions: [this.opsExtension],
        },
      },
      BACKGROUND_CONTEXT,
    );

    const convId = String(conv.id);
    this.runToConv.set(req.run_id, conv.id);
    this.convToRun.set(Number(conv.id), req.run_id);
    this.metaDB
      .prepare("INSERT OR REPLACE INTO runner_sessions (run_id, conversation_id, created_at) VALUES (?, ?, ?)")
      .run(req.run_id, convId, new Date().toISOString());

    this.recordEvent(req.run_id, "status", "durable_session_started", `conversation=${convId} model=${modelId}`);

    const promptSections: string[] = [];
    const presetName = req.preset?.trim() || "";
    const usesSuperpowers =
      presetName === "dev-superpowers" ||
      presetName === "superpowers" ||
      Boolean(req.system_prompt?.toLowerCase().includes("superpowers"));
    if (usesSuperpowers) {
      const bootstrap = this.skills.read("using-superpowers");
      if (bootstrap) {
        promptSections.push(bootstrap.trim());
      }
      const presetOverride = this.skills.readPreset(presetName || "superpowers") ?? this.skills.readPreset("superpowers");
      if (presetOverride) {
        promptSections.push(presetOverride);
      }
    } else if (presetName) {
      const presetOverride = this.skills.readPreset(presetName);
      if (presetOverride) {
        promptSections.push(presetOverride);
      }
    }
    if (req.system_prompt?.trim()) {
      promptSections.push(req.system_prompt.trim());
    }
    promptSections.push(req.prompt);
    const promptText = promptSections.join("\n\n");

    const sub = await conv.submit(
      { type: "input", content: promptText, whenBusy: "followUp" },
      BACKGROUND_CONTEXT,
    );
    this.trackSubmission(req.run_id, conv.id, sub);

    return { run_id: req.run_id, conversation_id: convId };
  }

  async submitInput(runId: string, req: InputRunRequest): Promise<{ status: string }> {
    const convId = this.runToConv.get(runId);
    if (!convId) {
      throw new Error(`unknown run_id: ${runId}`);
    }
    const conv = await this.harness.conversation(convId, BACKGROUND_CONTEXT);
    if (!conv) {
      throw new Error(`conversation not found for run_id: ${runId}`);
    }
    const mode = req.when_busy === "steer" ? "steer" : "followUp";
    const actor = req.actor?.trim() ? ` (${req.actor.trim()})` : "";
    this.recordEvent(runId, "steering", `${mode}${actor}`, req.content);

    const sub = await conv.submit(
      { type: "input", content: req.content, whenBusy: mode },
      BACKGROUND_CONTEXT,
    );
    this.trackSubmission(runId, convId, sub);
    return { status: "accepted" };
  }

  async abortRun(runId: string): Promise<{ status: string }> {
    const convId = this.runToConv.get(runId);
    if (!convId) {
      return { status: "not_found" };
    }
    const conv = await this.harness.conversation(convId, BACKGROUND_CONTEXT);
    if (!conv) {
      return { status: "not_found" };
    }
    await conv.abort(BACKGROUND_CONTEXT);
    this.recordEvent(runId, "status", "aborted", "Conversation aborted by sandbox-control");
    return { status: "aborted" };
  }

  listEvents(runId: string, afterId = 0): RunnerEvent[] {
    return this.metaDB
      .prepare("SELECT id, run_id, timestamp, kind, title, detail FROM runner_events WHERE run_id = ? AND id > ? ORDER BY id ASC LIMIT 500")
      .all(runId, afterId) as unknown as RunnerEvent[];
  }

  queryEvents(
    runId: string,
    opts: { afterId?: number; beforeId?: number; tail?: number; limit?: number } = {},
  ): { events: RunnerEvent[]; total: number } {
    const countRow = this.metaDB
      .prepare("SELECT COUNT(*) AS c FROM runner_events WHERE run_id = ?")
      .get(runId) as { c: number } | undefined;
    const total = Number(countRow?.c ?? 0);
    const limit = Math.min(Math.max(Number(opts.limit ?? 500) || 500, 1), 500);

    if (opts.tail && opts.tail > 0) {
      const tailLimit = Math.min(opts.tail, 500);
      const rows = this.metaDB
        .prepare("SELECT id, run_id, timestamp, kind, title, detail FROM runner_events WHERE run_id = ? ORDER BY id DESC LIMIT ?")
        .all(runId, tailLimit) as unknown as RunnerEvent[];
      rows.reverse();
      return { events: rows, total };
    }
    if (opts.beforeId && opts.beforeId > 0) {
      const rows = this.metaDB
        .prepare("SELECT id, run_id, timestamp, kind, title, detail FROM runner_events WHERE run_id = ? AND id < ? ORDER BY id DESC LIMIT ?")
        .all(runId, opts.beforeId, limit) as unknown as RunnerEvent[];
      rows.reverse();
      return { events: rows, total };
    }
    const afterId = opts.afterId && opts.afterId > 0 ? opts.afterId : 0;
    const rows = this.metaDB
      .prepare("SELECT id, run_id, timestamp, kind, title, detail FROM runner_events WHERE run_id = ? AND id > ? ORDER BY id ASC LIMIT ?")
      .all(runId, afterId, limit) as unknown as RunnerEvent[];
    return { events: rows, total };
  }

  subscribe(runId: string, listener: (ev: RunnerEvent) => void): () => void {
    let set = this.subscribers.get(runId);
    if (!set) {
      set = new Set();
      this.subscribers.set(runId, set);
    }
    set.add(listener);
    return () => {
      set?.delete(listener);
      if (set && set.size === 0) {
        this.subscribers.delete(runId);
      }
    };
  }

  pruneExpiredSessions(now: Date = new Date()): number {
    if (this.retentionDays <= 0) {
      return 0;
    }
    const cutoffISO = new Date(now.getTime() - this.retentionDays * 86_400_000).toISOString();
    const expired = this.metaDB
      .prepare(`
        SELECT s.run_id, s.conversation_id
        FROM runner_sessions s
        WHERE COALESCE(
          (SELECT MAX(e.timestamp) FROM runner_events e WHERE e.run_id = s.run_id),
          s.created_at
        ) < ?
      `)
      .all(cutoffISO) as Array<{ run_id: string; conversation_id: string }>;

    if (expired.length === 0) {
      return 0;
    }

    const hasDurableTables = Boolean(
      this.metaDB
        .prepare("SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'conversations'")
        .get(),
    );

    let pruned = 0;
    for (const row of expired) {
      const convNum = Number(row.conversation_id);
      if (hasDurableTables && Number.isFinite(convNum)) {
        const activeTask = this.metaDB
          .prepare("SELECT 1 FROM tasks WHERE conversation_id = ? AND status != 'terminal' LIMIT 1")
          .get(convNum);
        if (activeTask) {
          continue;
        }
      }

      this.metaDB.exec("BEGIN IMMEDIATE");
      try {
        this.metaDB.prepare("DELETE FROM runner_events WHERE run_id = ?").run(row.run_id);
        this.metaDB.prepare("DELETE FROM runner_sessions WHERE run_id = ?").run(row.run_id);
        if (hasDurableTables && Number.isFinite(convNum)) {
          this.metaDB
            .prepare(`
              DELETE FROM document_revisions
              WHERE document_id IN (
                SELECT id FROM documents WHERE scope_kind = 'conversation' AND owner_id = ?
                UNION
                SELECT id FROM documents WHERE scope_kind = 'task' AND owner_id IN (
                  SELECT id FROM tasks WHERE conversation_id = ?
                )
              )
            `)
            .run(convNum, convNum);
          this.metaDB
            .prepare(`
              DELETE FROM documents
              WHERE (scope_kind = 'conversation' AND owner_id = ?)
                 OR (scope_kind = 'task' AND owner_id IN (SELECT id FROM tasks WHERE conversation_id = ?))
            `)
            .run(convNum, convNum);
          this.metaDB.prepare("DELETE FROM entries WHERE conversation_id = ?").run(convNum);
          this.metaDB.prepare("DELETE FROM submissions WHERE conversation_id = ?").run(convNum);
          this.metaDB.prepare("DELETE FROM tasks WHERE conversation_id = ?").run(convNum);
          this.metaDB.prepare("DELETE FROM conversations WHERE id = ?").run(convNum);
        }
        this.metaDB.exec("COMMIT");
      } catch (err) {
        this.metaDB.exec("ROLLBACK");
        throw err;
      }

      this.runToConv.delete(row.run_id);
      if (Number.isFinite(convNum)) {
        this.convToRun.delete(convNum);
      }
      this.subscribers.delete(row.run_id);
      pruned++;
    }

    if (pruned > 0) {
      console.log(`[pi-durable-runner] pruned ${pruned} expired session(s) (retention=${this.retentionDays}d)`);
    }
    return pruned;
  }

  async waitForIdle(): Promise<void> {
    await this.harness.waitForIdle(BACKGROUND_CONTEXT);
  }

  async close(): Promise<void> {
    if (this.pruneTimer) {
      clearInterval(this.pruneTimer);
      this.pruneTimer = undefined;
    }
    await this.harness.close(BACKGROUND_CONTEXT);
    this.metaDB.close();
  }

  private trackSubmission(
    runId: string,
    convId: ConversationId,
    sub: {
      wait: (ctx: typeof BACKGROUND_CONTEXT) => Promise<{
        readonly status: string;
        readonly answer?: EntryId;
        readonly reason?: string;
        readonly detail?: unknown;
      }>;
    },
  ): void {
    void sub
      .wait(BACKGROUND_CONTEXT)
      .then(async (settled) => {
        if (settled.status === "unanswered") {
          const detailParts = [`reason=${settled.reason ?? "unknown"}`];
          if (settled.detail !== undefined) {
            detailParts.push(
              typeof settled.detail === "string" ? settled.detail : JSON.stringify(settled.detail),
            );
          }
          const detail = detailParts.join(" — ").slice(0, 4000);
          console.error(`[pi-durable-runner] turn_unanswered run=${runId}: ${detail}`);
          this.recordEvent(runId, "error", "turn_unanswered", detail);
          await this.notifyTurnSettled(runId, "unanswered", detail);
          return;
        }
        let replySummary = "";
        if (settled.answer !== undefined) {
          try {
            const conv = await this.harness.conversation(convId, BACKGROUND_CONTEXT);
            if (conv) {
              const page = await conv.entries(
                { minEntryId: settled.answer, maxEntryId: settled.answer },
                1,
                undefined,
                BACKGROUND_CONTEXT,
              );
              const texts: string[] = [];
              for (const entry of page.items) {
                for (const msg of entry.model ?? []) {
                  if (msg.role === "assistant" && Array.isArray(msg.content)) {
                    for (const part of msg.content) {
                      if (part.type === "text" && typeof part.text === "string" && part.text.trim()) {
                        texts.push(part.text.trim());
                      }
                    }
                  }
                }
              }
              if (texts.length > 0) {
                replySummary = texts.join("\n\n").slice(0, 8000);
                this.recordEvent(runId, "assistant", "assistant_reply", replySummary);
              }
            }
          } catch (err) {
            console.error(`[pi-durable-runner] failed to read answer entry run=${runId}:`, err);
          }
        }
        this.recordEvent(runId, "status", "turn_settled", `status=${settled.status}`);
        await this.notifyTurnSettled(runId, settled.status, replySummary);
      })
      .catch(async (err) => {
        const msg = err instanceof Error ? err.message : String(err);
        console.error(`[pi-durable-runner] turn_failed run=${runId}: ${msg}`);
        this.recordEvent(runId, "error", "turn_failed", msg);
        await this.notifyTurnSettled(runId, "failed", msg);
      });
  }

  private async notifyTurnSettled(runId: string, status: string, summary: string): Promise<void> {
    const baseUrl = (this.cfg.sandboxControlUrl ?? "").trim().replace(/\/+$/, "");
    if (!baseUrl) {
      return;
    }
    const url = `${baseUrl}/internal/runs/${encodeURIComponent(runId)}/turn-settled`;
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), 5000);
    try {
      const headers: Record<string, string> = { "content-type": "application/json" };
      if (this.cfg.runnerToken) {
        headers["x-runner-token"] = this.cfg.runnerToken;
      }
      await fetch(url, {
        method: "POST",
        signal: controller.signal,
        headers,
        body: JSON.stringify({
          status,
          summary: summary.slice(0, 500),
        }),
      });
    } catch {
      // Best-effort notification; ignore network errors in offline/test environments.
    } finally {
      clearTimeout(timer);
    }
  }

  private recordEvent(runId: string, kind: RunnerEvent["kind"], title: string, detail: string): void {
    const timestamp = new Date().toISOString();
    const res = this.metaDB
      .prepare("INSERT INTO runner_events (run_id, timestamp, kind, title, detail) VALUES (?, ?, ?, ?, ?)")
      .run(runId, timestamp, kind, title, detail);
    const ev: RunnerEvent = {
      id: Number(res.lastInsertRowid),
      run_id: runId,
      timestamp,
      kind,
      title,
      detail,
    };
    const listeners = this.subscribers.get(runId);
    if (listeners) {
      for (const fn of listeners) {
        try {
          fn(ev);
        } catch {
          // ignore subscriber write errors
        }
      }
    }
  }
}

interface ModelsFileModelEntry {
  id: string;
  name?: string;
  reasoning?: boolean;
  input?: Array<"text" | "image">;
  cost?: { input: number; output: number; cacheRead: number; cacheWrite: number };
  contextWindow?: number;
  maxTokens?: number;
  compat?: OpenAICompletionsCompat;
}

interface ModelsFileProviderEntry {
  baseUrl?: string;
  api?: string;
  apiKey?: string;
  headers?: Record<string, string>;
  compat?: OpenAICompletionsCompat;
  models?: ModelsFileModelEntry[];
}

interface ModelsFile {
  providers?: Record<string, ModelsFileProviderEntry>;
}

export interface LoadModelsOptions {
  overrideBaseUrl?: string;
  apiKey?: string;
  runnerToken?: string;
}

function buildWrappedOpenAIAPI(runnerToken: string, staticHeaders?: Record<string, string>) {
  const token = runnerToken.trim();
  const baseHeaders: Record<string, string> = {};
  if (staticHeaders) {
    for (const [k, v] of Object.entries(staticHeaders)) {
      if (typeof v === "string" && !v.includes("$")) {
        baseHeaders[k] = v;
      }
    }
  }
  const mergeHeaders = (sessionId?: string, incoming?: Record<string, string | null>) => {
    const out: Record<string, string | null> = { ...baseHeaders };
    if (token) {
      out["x-runner-token"] = token;
      out["x-runner-sandbox-id"] = sessionId?.trim() || "pi-durable-runner";
    }
    if (incoming) {
      Object.assign(out, incoming);
    }
    return Object.keys(out).length > 0 ? out : undefined;
  };
  return {
    stream: ((model, context, options) => {
      const headers = mergeHeaders(options?.sessionId, options?.headers);
      return openaiCompletions.stream(model, context, headers ? { ...options, headers } : options);
    }) as typeof openaiCompletions.stream,
    streamSimple: ((model, context, options) => {
      const headers = mergeHeaders(options?.sessionId, options?.headers);
      return openaiCompletions.streamSimple(model, context, headers ? { ...options, headers } : options);
    }) as typeof openaiCompletions.streamSimple,
  };
}

export function loadModelsFromFile(filePath: string, opts: LoadModelsOptions = {}): MutableModels {
  const raw = fs.readFileSync(filePath, "utf8");
  const parsed = JSON.parse(raw) as ModelsFile;
  const providers = parsed.providers ?? {};
  const models = createModels();

  for (const [providerId, cfg] of Object.entries(providers)) {
    const baseUrl = (opts.overrideBaseUrl?.trim() || cfg.baseUrl || "").replace(/\/+$/, "");
    if (!baseUrl) {
      throw new Error(`models.json provider ${providerId} is missing baseUrl`);
    }
    const apiKey = opts.apiKey?.trim() || cfg.apiKey || "bifrost-internal";
    const entries = cfg.models ?? [];
    models.setProvider(
      createProvider({
        id: providerId,
        name: providerId,
        baseUrl,
        auth: {
          apiKey: {
            name: `${providerId} API Key`,
            resolve: async () => ({
              auth: { apiKey },
              source: "models.json",
            }),
          },
        },
        models: entries.map((m) => ({
          id: m.id,
          name: m.name ?? m.id,
          api: "openai-completions" as const,
          provider: providerId,
          baseUrl,
          reasoning: m.reasoning ?? false,
          input: m.input ?? ["text"],
          cost: m.cost ?? { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
          contextWindow: m.contextWindow ?? 128_000,
          maxTokens: m.maxTokens ?? 16_384,
          compat: {
            ...cfg.compat,
            ...m.compat,
          },
        })),
        api: buildWrappedOpenAIAPI(opts.runnerToken ?? "", cfg.headers),
      }),
    );
  }
  return models;
}

export function buildBifrostModels(
  bifrostUrl: string,
  apiKey: string,
  defaultModel: string,
  runnerToken = "",
): MutableModels {
  const models = createModels();
  const baseUrl = bifrostUrl.replace(/\/+$/, "");
  models.setProvider(
    createProvider({
      id: "bifrost",
      name: "Bifrost LLM Gateway",
      baseUrl,
      auth: {
        apiKey: {
          name: "Bifrost API Key",
          resolve: async () => ({
            auth: { apiKey: apiKey || "bifrost-internal" },
            source: "BIFROST_API_KEY",
          }),
        },
      },
      models: [
        {
          id: defaultModel,
          name: defaultModel,
          api: "openai-completions",
          provider: "bifrost",
          baseUrl,
          reasoning: false,
          input: ["text"],
          cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
          contextWindow: 128_000,
          maxTokens: 16_384,
          compat: {
            supportsDeveloperRole: false,
            supportsStore: false,
          },
        },
      ],
      api: buildWrappedOpenAIAPI(runnerToken),
    }),
  );
  return models;
}
