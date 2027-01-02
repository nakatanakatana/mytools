import test from "node:test";
import assert from "node:assert/strict";
import http from "node:http";
import { authorizeRequest, createHTTPServer } from "./index.js";
import { DurableRunner } from "./runner.js";

test("authorizeRequest fails closed when token is empty unless explicitly allowed", () => {
  const req = { headers: {} } as http.IncomingMessage;
  assert.equal(authorizeRequest(req, "", false), false);
  assert.equal(authorizeRequest(req, "", true), true);
});

test("authorizeRequest handles multi-byte UTF-8 headers without throwing", () => {
  // 4-char ASCII secret vs 4-code-unit UTF-16 string that is >4 UTF-8 bytes
  const req = { headers: { "x-runner-token": "éééé" } } as unknown as http.IncomingMessage;
  assert.equal(authorizeRequest(req, "abcd", false), false);

  const validReq = { headers: { "x-runner-token": "secret-token" } } as unknown as http.IncomingMessage;
  assert.equal(authorizeRequest(validReq, "secret-token", false), true);
});

test("createHTTPServer rejects malformed Host header and unauthenticated requests without crashing", async () => {
  const runner = await DurableRunner.open({
    dbPath: ":memory:",
    bifrostUrl: "http://127.0.0.1:1/v1",
    defaultModel: "deepseek-v4.1-flash",
    agentgatewayUrl: "http://127.0.0.1:1",
    sandboxControlUrl: "http://127.0.0.1:1",
    runnerToken: "test-secret",
  });

  const server = createHTTPServer(runner, { authToken: "test-secret", allowUnauthenticated: false });
  await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));
  const addr = server.address();
  assert.ok(addr && typeof addr === "object");

  try {
    // Malformed Host header should not crash the server
    const statusMalformedHost = await new Promise<number>((resolve, reject) => {
      const req = http.request(
        {
          host: "127.0.0.1",
          port: addr.port,
          path: "/healthz",
          method: "GET",
          headers: { host: "bad host:invalid:port" },
        },
        (res) => {
          res.resume();
          res.on("end", () => resolve(res.statusCode ?? 0));
        },
      );
      req.on("error", reject);
      req.end();
    });
    assert.equal(statusMalformedHost, 200);

    // Missing token returns 401
    const unauthRes = await fetch(`http://127.0.0.1:${addr.port}/v1/runs`, {
      method: "POST",
      body: JSON.stringify({ run_id: "r1", prompt: "hi" }),
    });
    assert.equal(unauthRes.status, 401);

    // Non-ASCII token with same UTF-16 length returns 401 without crashing
    const nonAsciiRes = await fetch(`http://127.0.0.1:${addr.port}/v1/runs`, {
      method: "POST",
      headers: { "x-runner-token": "ééééééééééé" },
      body: JSON.stringify({ run_id: "r1", prompt: "hi" }),
    });
    assert.equal(nonAsciiRes.status, 401);
  } finally {
    await new Promise<void>((resolve, reject) => server.close((err) => (err ? reject(err) : resolve())));
    await runner.close();
  }
});
