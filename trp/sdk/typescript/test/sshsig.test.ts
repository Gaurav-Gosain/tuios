// Key proofs made by the SDK verify with ssh-keygen -Y, for each key type.

import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { NAMESPACE, fingerprint, loadKey, signProof, toBase64, utf8 } from "../src/node.ts";

function armor(blob: Uint8Array): string {
  const b64 = toBase64(blob);
  const lines = b64.match(/.{1,70}/g) ?? [];
  return "-----BEGIN SSH SIGNATURE-----\n" + lines.join("\n") + "\n-----END SSH SIGNATURE-----\n";
}

for (const [type, bits] of [["ed25519", ""], ["ecdsa", "256"], ["ecdsa", "384"], ["ecdsa", "521"], ["rsa", "3072"]] as const) {
  test(`a proof by an ${type}${bits} key verifies with ssh-keygen`, async () => {
    const dir = mkdtempSync(join(tmpdir(), "trp-sshsig-"));
    try {
      const key = join(dir, "key");
      const args = ["-q", "-t", type, "-N", "", "-C", "test", "-f", key];
      if (bits) args.push("-b", bits);
      execFileSync("ssh-keygen", args);
      const signer = loadKey(key);
      const pub = readFileSync(key + ".pub", "utf8").trim().split(/\s+/);
      assert.equal(toBase64(signer.publicBlob), pub[1]);
      const fp = execFileSync("ssh-keygen", ["-l", "-f", key + ".pub"], { encoding: "utf8" }).split(/\s+/)[1];
      assert.equal(await fingerprint(signer.publicBlob), fp);

      const msg = utf8("the 32-byte binding of one connection");
      writeFileSync(join(dir, "msg"), msg);
      writeFileSync(join(dir, "sig"), armor(await signProof(signer, msg)));
      const check = (ns: string, file: string) =>
        execFileSync("ssh-keygen", ["-Y", "check-novalidate", "-n", ns, "-s", join(dir, "sig")], { input: readFileSync(join(dir, file)) });
      check(NAMESPACE, "msg");
      // The negative controls: another namespace and other data do not verify.
      assert.throws(() => check("git", "msg"));
      writeFileSync(join(dir, "other"), utf8("other data"));
      assert.throws(() => check(NAMESPACE, "other"));
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  });
}
