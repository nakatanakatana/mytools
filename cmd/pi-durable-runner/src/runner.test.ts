import test from "node:test";
import assert from "node:assert/strict";
import { parseMCPBody } from "./mcp.js";
import { DurableRunner, buildBifrostModels } from "./runner.js";

test("parseMCPBody parses plain JSON and SSE payloads", () => {
  const plain = parseMCPBody(`{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`);
  assert.deepEqual(plain.result, { ok: true });

  const sse = parseMCPBody(`event: message\ndata: {"jsonrpc":"2.0","id":2,"result":{"tools":[]}}\n\n`);
  assert.deepEqual(sse.result, { tools: [] });
});

test("buildBifrostModels registers bifrost provider and default model", () => {
  const models = buildBifrostModels("http://bifrost.proxy.svc.cluster.local:8080/v1", "", "deepseek-v4.1-flash");
  const model = models.getModel("bifrost", "deepseek-v4.1-flash");
  assert.ok(model);
  assert.equal(model.api, "openai-completions");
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
