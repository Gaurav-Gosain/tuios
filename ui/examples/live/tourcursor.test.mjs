import assert from "node:assert/strict";
import test from "node:test";
import worker from "./worker.mjs";

test("leaves the cursor visible on interruption", async () => {
  const req = new Request("https://example.org/tour?cols=80&rows=24");
  const env = { ASSETS: { fetch: () => new Response("page") } };
  const res = await worker.fetch(req, env);
  assert.equal(res.status, 200);
  const reader = res.body.getReader();
  const { value } = await reader.read();
  await reader.cancel();
  const start = new TextDecoder().decode(value);
  assert.ok(start.includes("\x1b[2J"));
  assert.ok(!start.includes("\x1b[?25l"));
});
