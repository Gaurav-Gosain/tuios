// Connect to a tuios server, list the panes of the session, and read one.
//
//   node examples/list-and-read.ts tuios://buildbox:7878/work --pin SHA256:... --window build
//
// --type types a line into the pane first, then waits for its output.

import { parseArgs } from "node:util";
import { connect, fromUTF8, loadKey } from "../src/node.ts";

const { positionals, values } = parseArgs({
  allowPositionals: true,
  options: {
    pin: { type: "string" },
    key: { type: "string" },
    window: { type: "string" },
    type: { type: "string" },
  },
});
const target = positionals[0];
if (!target || !values.pin || !values.window) {
  console.error("usage: list-and-read.ts tuios://host[:port]/session --pin SHA256:... --window NAME [--key FILE] [--type TEXT]");
  process.exit(2);
}

const c = await connect(target, { pin: values.pin, signers: values.key ? [loadKey(values.key)] : undefined });
const windows = (await c.call("list-windows", c.session ? { session: c.session } : {})).windows ?? [];
console.log("panes:");
for (const w of windows) console.log("  " + (w.custom_name || w.name || w.title) + "  " + (w.id ?? ""));

const ps = await c.streamPane(values.window);
if (values.type) {
  await ps.write(values.type + "\r");
  // The shell echoes the line as typed, so wait for its output: a line that
  // the echo alone does not hold.
  const want = values.type.replace(/^echo /, "").replace(/\$\(\((\d+)\*(\d+)\)\)/, (_, x, y) => String(Number(x) * Number(y)));
  await ps.expect(want, 15_000);
} else {
  await ps.next(5_000);
}
const text = fromUTF8(ps.text);
console.log("screen of " + values.window + " (" + ps.cols + "x" + ps.rows + "):");
console.log(text.replace(/\x1b\[[0-9;?]*[A-Za-z]/g, "").split(/\r?\n/).slice(-10).join("\n"));
ps.close();
c.close();
process.exit(0);
