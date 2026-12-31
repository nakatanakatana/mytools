import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import http from "node:http";
import os from "node:os";
import path from "node:path";
import { DatabaseSync } from "node:sqlite";
import { AgentGatewayMCPClient } from "./mcp.js";
import { DurableRunner, buildBifrostModels, loadModelsFromFile } from "./runner.js";
import { SkillCatalog } from "./skills.js";

test("AgentGatewayMCPClient connects via official SDK and passes runner headers", async () => {
  const seenHeaders: Array<{ token?: string; sandboxId?: string }> = [];
  const server = http.createServer((req, res) => {
    seenHeaders.push({
      token: req.headers["x-runner-token"] as string | undefined,
      sandboxId: req.headers["x-runner-sandbox-id"] as string | undefined,
    });
    if (req.method === "DELETE") {
      res.writeHead(204);
      res.end();
      return;
    }
    if (req.method !== "POST") {
      res.writeHead(405);
      res.end();
      return;
    }
    let body = "";
    req.on("data", (chunk) => {
      body += chunk;
    });
    req.on("end", () => {
      const rpc = JSON.parse(body) as { id?: unknown; method: string; params?: { name?: string } };
      if (rpc.method === "notifications/initialized") {
        res.writeHead(202);
        res.end();
        return;
      }
      res.writeHead(200, { "content-type": "application/json" });
      if (rpc.method === "initialize") {
        res.end(JSON.stringify({
          jsonrpc: "2.0",
          id: rpc.id,
          result: {
            protocolVersion: "2025-03-26",
            capabilities: { tools: {} },
            serverInfo: { name: "mock-mcp", version: "0.1.0" },
          },
        }));
        return;
      }
      if (rpc.method === "tools/list") {
        res.end(JSON.stringify({
          jsonrpc: "2.0",
          id: rpc.id,
          result: {
            tools: [{ name: "echo", description: "Echo input", inputSchema: { type: "object", properties: {} } }],
          },
        }));
        return;
      }
      if (rpc.method === "tools/call") {
        res.end(JSON.stringify({
          jsonrpc: "2.0",
          id: rpc.id,
          result: {
            content: [{ type: "text", text: `called:${rpc.params?.name}` }],
            isError: false,
          },
        }));
        return;
      }
      res.end(JSON.stringify({ jsonrpc: "2.0", id: rpc.id, error: { code: -32601, message: "not found" } }));
    });
  });

  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const addr = server.address();
  assert.ok(addr && typeof addr === "object");

  try {
    const client = new AgentGatewayMCPClient({
      baseUrl: `http://127.0.0.1:${addr.port}`,
      runnerToken: "runner-secret",
    });
    const tools = await client.listTools("run-123", "/mcp/k8s");
    assert.equal(tools.length, 1);
    assert.equal(tools[0].name, "echo");
    assert.equal(tools[0].server, "/mcp/k8s");

    const callRes = await client.callTool("run-123", "/mcp/k8s", "echo", { msg: "hi" });
    assert.equal(callRes.isError, false);
    assert.equal(callRes.text, "called:echo");

    assert.ok(seenHeaders.length >= 2);
    for (const h of seenHeaders) {
      assert.equal(h.token, "runner-secret");
      assert.equal(h.sandboxId, "run-123");
    }
  } finally {
    await new Promise<void>((resolve, reject) => server.close((err) => (err ? reject(err) : resolve())));
  }
});

test("buildBifrostModels registers bifrost provider and default model with compat flags", () => {
  const models = buildBifrostModels("http://bifrost.proxy.svc.cluster.local:8080/v1", "", "deepseek-v4.1-flash");
  const model = models.getModel("bifrost", "deepseek-v4.1-flash");
  assert.ok(model);
  assert.equal(model.api, "openai-completions");
  const compat = model.compat as { supportsDeveloperRole?: boolean; supportsStore?: boolean } | undefined;
  assert.equal(compat?.supportsDeveloperRole, false);
  assert.equal(compat?.supportsStore, false);
});

test("DurableRunner opens in memory and tracks events cleanly", async () => {
  const runner = await DurableRunner.open({
    dbPath: ":memory:",
    bifrostUrl: "http://127.0.0.1:1/v1",
    defaultModel: "deepseek-v4.1-flash",
    agentgatewayUrl: "http://127.0.0.1:1",
    sandboxControlUrl: "http://127.0.0.1:1",
    runnerToken: "test-token",
  });
  try {
    assert.deepEqual(runner.listEvents("run-none"), []);
    const abortRes = await runner.abortRun("run-none");
    assert.equal(abortRes.status, "not_found");
  } finally {
    await runner.close();
  }
});

test("loadModelsFromFile loads shared models.json and injects runner auth headers on LLM calls", async () => {
  let seenHeaders: http.IncomingHttpHeaders | undefined;
  const server = http.createServer((req, res) => {
    seenHeaders = req.headers;
    req.resume();
    req.on("end", () => {
      res.writeHead(200, { "content-type": "text/event-stream" });
      const chunk = {
        id: "chatcmpl-test",
        object: "chat.completion.chunk",
        created: Math.floor(Date.now() / 1000),
        model: "deepseek-v4.1-flash",
        choices: [{ index: 0, delta: { role: "assistant", content: "pong" }, finish_reason: null }],
      };
      const done = {
        id: "chatcmpl-test",
        object: "chat.completion.chunk",
        created: Math.floor(Date.now() / 1000),
        model: "deepseek-v4.1-flash",
        choices: [{ index: 0, delta: {}, finish_reason: "stop" }],
      };
      res.write(`data: ${JSON.stringify(chunk)}\n\n`);
      res.write(`data: ${JSON.stringify(done)}\n\n`);
      res.write("data: [DONE]\n\n");
      res.end();
    });
  });

  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const addr = server.address();
  assert.ok(addr && typeof addr === "object");

  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-durable-models-"));
  const modelsPath = path.join(tmpDir, "models.json");
  fs.writeFileSync(
    modelsPath,
    JSON.stringify({
      providers: {
        bifrost: {
          baseUrl: `http://127.0.0.1:${addr.port}/llm/v1`,
          api: "openai-completions",
          apiKey: "unused-proxied-by-bifrost",
          compat: {
            supportsDeveloperRole: false,
            supportsStore: false,
          },
          models: [
            { id: "deepseek-v4.1-flash", name: "deepseek-v4.1-flash" },
            { id: "glm-5.3-flash", name: "glm-5.3-flash" },
          ],
        },
      },
    }),
  );

  try {
    const models = loadModelsFromFile(modelsPath, { runnerToken: "runner-secret-xyz" });
    const m1 = models.getModel("bifrost", "deepseek-v4.1-flash");
    const m2 = models.getModel("bifrost", "glm-5.3-flash");
    assert.ok(m1);
    assert.ok(m2);
    const compat = m1.compat as { supportsDeveloperRole?: boolean; supportsStore?: boolean } | undefined;
    assert.equal(compat?.supportsDeveloperRole, false);
    assert.equal(compat?.supportsStore, false);

    const runner = await DurableRunner.open({
      dbPath: ":memory:",
      bifrostUrl: `http://127.0.0.1:${addr.port}/llm/v1`,
      defaultModel: "deepseek-v4.1-flash",
      modelsConfigPath: modelsPath,
      agentgatewayUrl: "http://127.0.0.1:1",
      sandboxControlUrl: "http://127.0.0.1:1",
      runnerToken: "runner-secret-xyz",
    });
    try {
      const settledPromise = new Promise<void>((resolve) => {
        const unsub = runner.subscribe("run-llm-header-test", (ev) => {
          if (ev.title === "turn_settled" || ev.title === "turn_unanswered" || ev.title === "turn_failed") {
            unsub();
            resolve();
          }
        });
      });
      await runner.startRun({ run_id: "run-llm-header-test", prompt: "ping" });
      await runner.waitForIdle();
      await settledPromise;
      assert.ok(seenHeaders, "expected LLM proxy to receive a request");
      assert.equal(seenHeaders["x-runner-token"], "runner-secret-xyz");
      assert.ok(
        typeof seenHeaders["x-runner-sandbox-id"] === "string" && seenHeaders["x-runner-sandbox-id"].length > 0,
        `expected non-empty x-runner-sandbox-id, got ${String(seenHeaders["x-runner-sandbox-id"])}`,
      );
      const events = runner.listEvents("run-llm-header-test");
      assert.ok(events.some((e) => e.kind === "assistant" && e.detail.includes("pong")));
    } finally {
      await runner.close();
    }
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
    await new Promise<void>((resolve, reject) => server.close((err) => (err ? reject(err) : resolve())));
  }
});

test("pruneExpiredSessions deletes sqlite sessions older than 30 days and keeps recent ones", async () => {
  const server = http.createServer((req, res) => {
    req.resume();
    req.on("end", () => {
      res.writeHead(200, { "content-type": "text/event-stream" });
      const chunk = {
        id: "chatcmpl-ttl",
        object: "chat.completion.chunk",
        created: Math.floor(Date.now() / 1000),
        model: "deepseek-v4.1-flash",
        choices: [{ index: 0, delta: { role: "assistant", content: "ok" }, finish_reason: null }],
      };
      const done = {
        id: "chatcmpl-ttl",
        object: "chat.completion.chunk",
        created: Math.floor(Date.now() / 1000),
        model: "deepseek-v4.1-flash",
        choices: [{ index: 0, delta: {}, finish_reason: "stop" }],
      };
      res.write(`data: ${JSON.stringify(chunk)}\n\n`);
      res.write(`data: ${JSON.stringify(done)}\n\n`);
      res.write("data: [DONE]\n\n");
      res.end();
    });
  });

  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const addr = server.address();
  assert.ok(addr && typeof addr === "object");

  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-durable-ttl-"));
  const dbPath = path.join(tmpDir, "sessions.db");

  try {
    const runner = await DurableRunner.open({
      dbPath,
      bifrostUrl: `http://127.0.0.1:${addr.port}/v1`,
      defaultModel: "deepseek-v4.1-flash",
      agentgatewayUrl: "http://127.0.0.1:1",
      sandboxControlUrl: "http://127.0.0.1:1",
      runnerToken: "test-token",
      retentionDays: 30,
      pruneIntervalMs: 0,
    });

    try {
      const waitSettled = (runId: string) =>
        new Promise<void>((resolve) => {
          const unsub = runner.subscribe(runId, (ev) => {
            if (ev.title === "turn_settled" || ev.title === "turn_unanswered" || ev.title === "turn_failed") {
              unsub();
              resolve();
            }
          });
        });

      const oldSettled = waitSettled("run-old");
      const oldStarted = await runner.startRun({ run_id: "run-old", prompt: "old run" });
      await runner.waitForIdle();
      await oldSettled;

      const freshSettled = waitSettled("run-fresh");
      const freshStarted = await runner.startRun({ run_id: "run-fresh", prompt: "fresh run" });
      await runner.waitForIdle();
      await freshSettled;

      // Backdate run-old by 31 days directly in SQLite.
      const oldISO = new Date(Date.now() - 31 * 86_400_000).toISOString();
      const db = new DatabaseSync(dbPath);
      try {
        db.prepare("UPDATE runner_sessions SET created_at = ? WHERE run_id = ?").run(oldISO, "run-old");
        db.prepare("UPDATE runner_events SET timestamp = ? WHERE run_id = ?").run(oldISO, "run-old");
      } finally {
        db.close();
      }

      const pruned = runner.pruneExpiredSessions();
      assert.equal(pruned, 1);
      assert.deepEqual(runner.listEvents("run-old"), []);
      assert.ok(runner.listEvents("run-fresh").length > 0);

      // Verify queryEvents supports tail and before queries with total count.
      const allFresh = runner.listEvents("run-fresh");
      assert.ok(allFresh.length >= 2);
      const tailed = runner.queryEvents("run-fresh", { tail: 1 });
      assert.equal(tailed.total, allFresh.length);
      assert.equal(tailed.events.length, 1);
      assert.equal(tailed.events[0].id, allFresh[allFresh.length - 1].id);
      const older = runner.queryEvents("run-fresh", { beforeId: tailed.events[0].id });
      assert.equal(older.total, allFresh.length);
      assert.equal(older.events.length, allFresh.length - 1);
      assert.equal(older.events[0].id, allFresh[0].id);

      // Verify pi-durable tables were also purged for run-old and retained for run-fresh.
      const checkDB = new DatabaseSync(dbPath);
      try {
        const oldConv = checkDB.prepare("SELECT id FROM conversations WHERE id = ?").get(Number(oldStarted.conversation_id));
        const freshConv = checkDB.prepare("SELECT id FROM conversations WHERE id = ?").get(Number(freshStarted.conversation_id));
        const oldEntries = checkDB.prepare("SELECT COUNT(*) as c FROM entries WHERE conversation_id = ?").get(Number(oldStarted.conversation_id)) as { c: number };
        const freshEntries = checkDB.prepare("SELECT COUNT(*) as c FROM entries WHERE conversation_id = ?").get(Number(freshStarted.conversation_id)) as { c: number };
        assert.equal(oldConv, undefined);
        assert.ok(freshConv);
        assert.equal(oldEntries.c, 0);
        assert.ok(freshEntries.c > 0);
      } finally {
        checkDB.close();
      }
    } finally {
      await runner.close();
    }
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
    await new Promise<void>((resolve, reject) => server.close((err) => (err ? reject(err) : resolve())));
  }
});

test("SkillCatalog discovers SKILL.md and preset overrides", () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "pi-durable-skills-"));
  const skillsDir = path.join(tmpDir, "skills");
  const presetsDir = path.join(tmpDir, "presets");
  fs.mkdirSync(path.join(skillsDir, "brainstorming"), { recursive: true });
  fs.mkdirSync(presetsDir, { recursive: true });
  fs.writeFileSync(
    path.join(skillsDir, "brainstorming", "SKILL.md"),
    "---\nname: brainstorming\ndescription: Clarify requirements and design before implementation.\n---\n# Brainstorming\n",
  );
  fs.writeFileSync(
    path.join(skillsDir, "skill-custom-check.md"),
    "---\nname: custom-check\ndescription: Custom flat skill.\n---\n# Custom Check\n",
  );
  fs.writeFileSync(path.join(presetsDir, "preset-superpowers.md"), "# Superpowers Local Override\n");

  try {
    const catalog = new SkillCatalog([skillsDir], presetsDir);
    const list = catalog.list();
    assert.deepEqual(
      list.map((s) => s.name),
      ["brainstorming", "custom-check"],
    );
    assert.equal(list[0].description, "Clarify requirements and design before implementation.");
    assert.ok(catalog.read("brainstorming")?.includes("# Brainstorming"));
    assert.equal(catalog.read("nonexistent"), undefined);
    assert.equal(catalog.readPreset("superpowers"), "# Superpowers Local Override");
    assert.ok(catalog.renderCatalogSummary().includes("`brainstorming`"));
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});
