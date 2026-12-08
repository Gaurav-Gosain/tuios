// The browser half of the SDK that Node can run: the binding value of
// section 5.6 against trp/testdata/binding.json, and a WebCrypto Ed25519 key
// whose proof verifies with ssh-keygen -Y.

import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { NAMESPACE, WebCryptoSigner, bindingValue, fingerprint, fromHex, signProof, toBase64, toHex } from "../src/index.ts";

interface BindingVector {
  name: string;
  nonce: string;
  cert_hash: string;
  value: string;
}

const vectors = (JSON.parse(readFileSync(new URL("../../../testdata/binding.json", import.meta.url), "utf8")) as { vectors: BindingVector[] }).vectors;

test("the binding vectors are there", () => {
  assert.ok(vectors.length >= 3);
});

for (const v of vectors) {
  test(`binding value: ${v.name}`, async () => {
    assert.equal(toHex(await bindingValue(fromHex(v.nonce), fromHex(v.cert_hash))), v.value);
  });
}

function armor(blob: Uint8Array): string {
  const lines = toBase64(blob).match(/.{1,70}/g) ?? [];
  return "-----BEGIN SSH SIGNATURE-----\n" + lines.join("\n") + "\n-----END SSH SIGNATURE-----\n";
}

test("a proof by a WebCrypto Ed25519 key verifies with ssh-keygen", async () => {
  const signer = await WebCryptoSigner.generate("browser");
  const line = signer.authorizedKey();
  assert.match(line, /^ssh-ed25519 [A-Za-z0-9+/]+=* browser$/);
  const dir = mkdtempSync(join(tmpdir(), "trp-webcrypto-"));
  try {
    writeFileSync(join(dir, "key.pub"), line + "\n");
    const fp = execFileSync("ssh-keygen", ["-l", "-f", join(dir, "key.pub")], { encoding: "utf8" }).split(/\s+/)[1];
    assert.equal(await fingerprint(signer.publicBlob), fp);
    const nonce = fromHex(vectors[0]!.nonce);
    const msg = await bindingValue(nonce, fromHex(vectors[0]!.cert_hash));
    writeFileSync(join(dir, "msg"), msg);
    writeFileSync(join(dir, "sig"), armor(await signProof(signer, msg)));
    writeFileSync(join(dir, "allowed"), `browser@test ${line}\n`);
    const check = (ns: string, file: string) =>
      execFileSync("ssh-keygen", ["-Y", "verify", "-f", join(dir, "allowed"), "-I", "browser@test", "-n", ns, "-s", join(dir, "sig")], { input: readFileSync(join(dir, file)) });
    check(NAMESPACE, "msg");
    // The negative controls: another namespace, and the binding value of
    // another nonce, do not verify.
    assert.throws(() => check("git", "msg"));
    const other = new Uint8Array(nonce);
    other[0]! ^= 1;
    writeFileSync(join(dir, "other"), await bindingValue(other, fromHex(vectors[0]!.cert_hash)));
    assert.throws(() => check(NAMESPACE, "other"));
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("the WebCrypto private key cannot be exported", async () => {
  const signer = await WebCryptoSigner.generate();
  await assert.rejects(crypto.subtle.exportKey("pkcs8", signer.keys.privateKey));
});
