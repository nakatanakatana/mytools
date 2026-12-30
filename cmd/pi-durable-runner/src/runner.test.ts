import test from "node:test";
import assert from "node:assert/strict";
import http from "node:http";
import { AgentGatewayMCPClient } from "./mcp.js";
import { DurableRunner, buildBifrostModels } from "./runner.js";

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

test("buildBifrostModels registers bifrost provider with compat flags and x-opencode-session header", async () => {
  let seenSessionHeader: string | undefined;
  let seenBody: Record<string, unknown> | undefined;
  const mockBifrost = http.createServer((req, res) => {
    seenSessionHeader = req.headers["x-opencode-session"] as string | undefined;
    let body = "";
    req.on("data", (chunk) => {
      body += chunk;
    });
    req.on("end", () => {
      seenBody = JSON.parse(body) as Record<string, unknown>;
      res.writeHead(200, { "content-type": "text/event-stream" });
      res.write(
        `data: ${JSON.stringify({
          id: "chatcmpl-test",
          object: "chat.completion.chunk",
          created: 1700000000,
          model: "deepseek-v4.1-flash",
          choices: [{ index: 0, delta: { role: "assistant", content: "ok" }, finish_reason: "stop" }],
        })}\n\n`,
      );
      res.write("data: [DONE]\n\n");
      res.end();
    });
  });

  await new Promise<void>((resolve) => mockBifrost.listen(0, "127.0.0.1", resolve));
  const addr = mockBifrost.address();
  assert.ok(addr && typeof addr === "object");

  try {
    const models = buildBifrostModels(`http://127.0.0.1:${addr.port}/v1`, "", "deepseek-v4.1-flash");
    const model = models.getModel("bifrost", "deepseek-v4.1-flash");
    assert.ok(model);
    assert.equal(model.api, "openai-completions");
    const compat = model.compat as { supportsDeveloperRole?: boolean; supportsStore?: boolean } | undefined;
    assert.equal(compat?.supportsDeveloperRole, false);
    assert.equal(compat?.supportsStore, false);
    assert.equal(model.headers?.["x-opencode-session"], "pi-durable-runner");

    const runner = await DurableRunner.open({
      dbPath: ":memory:",
      bifrostUrl: `http://127.0.0.1:${addr.port}/v1`,
      defaultModel: "deepseek-v4.1-flash",
      agentgatewayUrl: "http://127.0.0.1:1",
      sandboxControlUrl: "http://127.0.0.1:1",
      runnerToken: "test-token",
      models,
    });
    try {
      await runner.startRun({ run_id: "run-hdr-test", prompt: "hello" });
      await runner.waitForIdle();
      assert.ok(seenSessionHeader && seenSessionHeader.length > 0, "x-opencode-session header must be sent");
      assert.equal(seenBody?.store, undefined, "store field must not be sent");
      const events = runner.listEvents("run-hdr-test");
      assert.ok(events.some((e) => e.kind === "assistant" && e.detail.includes("ok")));
    } finally {
      await runner.close();
    }
  } finally {
    await new Promise<void>((resolve, reject) => mockBifrost.close((err) => (err ? reject(err) : resolve())));
  }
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
