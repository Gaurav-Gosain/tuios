import assert from "node:assert/strict";
import test from "node:test";
import worker from "./worker.mjs";

test("rejects a tour that does not fit", async () => {
  const env = { ASSETS: { fetch: () => assert.fail("Unexpected tour request") } };
  for (const query of ["cols=79&rows=24", "cols=80&rows=23"]) {
    const req = new Request("https://example.org/tour?" + query);
    const res = await worker.fetch(req, env);
    assert.equal(res.status, 400);
    assert.match(await res.text(), /80 columns and 24 rows/);
  }
});
