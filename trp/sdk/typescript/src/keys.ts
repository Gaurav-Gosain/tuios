// SSH keys for Node: OpenSSH private key files and ssh-agent.

import { createPrivateKey, sign as nodeSign } from "node:crypto";
import type { KeyObject } from "node:crypto";
import { readFileSync } from "node:fs";
import { createConnection } from "node:net";
import { homedir } from "node:os";
import { join } from "node:path";
import { concat, fromBase64, utf8 } from "./bytes.ts";
import { SSHReader, keyType, mpint, sshString, u32 } from "./sshsig.ts";
import type { Signer } from "./sshsig.ts";

function b64url(b: Uint8Array): string {
  return Buffer.from(b).toString("base64url");
}

function unsigned(b: Uint8Array): Uint8Array {
  let i = 0;
  while (i < b.length - 1 && b[i] === 0) i++;
  return b.subarray(i);
}

function bigOf(b: Uint8Array): bigint {
  let v = 0n;
  for (const x of b) v = (v << 8n) | BigInt(x);
  return v;
}

function bytesOf(v: bigint, len?: number): Uint8Array {
  const out: number[] = [];
  while (v > 0n) {
    out.unshift(Number(v & 255n));
    v >>= 8n;
  }
  while (len !== undefined && out.length < len) out.unshift(0);
  return new Uint8Array(out);
}

const CURVES: Record<string, { crv: string; hash: string; size: number }> = {
  nistp256: { crv: "P-256", hash: "sha256", size: 32 },
  nistp384: { crv: "P-384", hash: "sha384", size: 48 },
  nistp521: { crv: "P-521", hash: "sha512", size: 66 },
};

/** A signer for a private key held in this process. */
export class KeySigner implements Signer {
  readonly publicBlob: Uint8Array;
  readonly comment: string;
  private key: KeyObject;
  private type: string;

  constructor(key: KeyObject, publicBlob: Uint8Array, comment = "") {
    this.key = key;
    this.publicBlob = publicBlob;
    this.comment = comment;
    this.type = keyType(publicBlob);
  }

  async sign(data: Uint8Array): Promise<Uint8Array> {
    if (this.type === "ssh-ed25519") return concat(sshString("ssh-ed25519"), sshString(nodeSign(null, data, this.key)));
    if (this.type === "ssh-rsa") return concat(sshString("rsa-sha2-512"), sshString(nodeSign("sha512", data, this.key)));
    const curve = CURVES[this.type.replace("ecdsa-sha2-", "")];
    if (!curve) throw new Error(`the key type ${this.type} is not supported`);
    const sig = nodeSign(curve.hash, data, { key: this.key, dsaEncoding: "ieee-p1363" });
    const r = sig.subarray(0, curve.size);
    const s = sig.subarray(curve.size);
    return concat(sshString(this.type), sshString(concat(mpint(r), mpint(s))));
  }
}

/** Parse an OpenSSH private key file. A key with a passphrase is refused: use ssh-agent for it. */
export function parseKey(text: string, comment = ""): KeySigner {
  const m = /-----BEGIN OPENSSH PRIVATE KEY-----([\s\S]*?)-----END OPENSSH PRIVATE KEY-----/.exec(text);
  if (!m) throw new Error("the file is not an OpenSSH private key");
  const raw = fromBase64(m[1]!.replace(/\s+/g, ""));
  const magic = utf8("openssh-key-v1\0");
  if (raw.length < magic.length || !magic.every((b, i) => raw[i] === b)) throw new Error("the file is not an OpenSSH private key");
  const r = new SSHReader(raw.subarray(magic.length));
  const cipher = r.text();
  r.string(); // kdf name
  r.string(); // kdf options
  if (cipher !== "none") throw new Error("the key has a passphrase: add it to ssh-agent");
  if (r.u32() !== 1) throw new Error("the file holds more than one key");
  const publicBlob = r.string().slice();
  const p = new SSHReader(r.string());
  if (p.u32() !== p.u32()) throw new Error("the private key is corrupt");
  const type = p.text();
  let key: KeyObject;
  if (type === "ssh-ed25519") {
    const pub = p.string();
    const priv = p.string();
    key = createPrivateKey({ key: { kty: "OKP", crv: "Ed25519", d: b64url(priv.subarray(0, 32)), x: b64url(pub) }, format: "jwk" });
  } else if (type.startsWith("ecdsa-sha2-")) {
    const curve = CURVES[p.text()];
    if (!curve) throw new Error("the ECDSA curve is not supported");
    const q = p.string();
    const d = bytesOf(bigOf(p.string()), curve.size);
    const x = q.subarray(1, 1 + curve.size);
    const y = q.subarray(1 + curve.size);
    key = createPrivateKey({ key: { kty: "EC", crv: curve.crv, x: b64url(x), y: b64url(y), d: b64url(d) }, format: "jwk" });
  } else if (type === "ssh-rsa") {
    const n = bigOf(p.string());
    const e = bigOf(p.string());
    const d = bigOf(p.string());
    const iqmp = bigOf(p.string());
    const pp = bigOf(p.string());
    const q = bigOf(p.string());
    const jwk = {
      kty: "RSA",
      n: b64url(unsigned(bytesOf(n))),
      e: b64url(unsigned(bytesOf(e))),
      d: b64url(bytesOf(d)),
      p: b64url(bytesOf(pp)),
      q: b64url(bytesOf(q)),
      dp: b64url(bytesOf(d % (pp - 1n))),
      dq: b64url(bytesOf(d % (q - 1n))),
      qi: b64url(bytesOf(iqmp)),
    };
    key = createPrivateKey({ key: jwk, format: "jwk" });
  } else {
    throw new Error(`the key type ${type} is not supported`);
  }
  return new KeySigner(key, publicBlob, comment);
}

/** Load an OpenSSH private key file. */
export function loadKey(path: string): KeySigner {
  return parseKey(readFileSync(path, "utf8"), path);
}

const AGENT_REQUEST_IDENTITIES = 11;
const AGENT_IDENTITIES_ANSWER = 12;
const AGENT_SIGN_REQUEST = 13;
const AGENT_SIGN_RESPONSE = 14;
const AGENT_RSA_SHA2_512 = 4;

function agentCall(sock: string, msg: Uint8Array): Promise<Uint8Array> {
  return new Promise((resolve, reject) => {
    const c = createConnection(sock);
    let buf = Buffer.alloc(0);
    c.on("error", reject);
    c.on("connect", () => c.write(sshString(msg)));
    c.on("data", (d: Buffer) => {
      buf = Buffer.concat([buf, d]);
      if (buf.length < 4) return;
      const n = buf.readUInt32BE(0);
      if (n > 256 * 1024) {
        c.destroy();
        reject(new Error("the ssh-agent answer is too long"));
        return;
      }
      if (buf.length >= 4 + n) {
        c.end();
        resolve(new Uint8Array(buf.subarray(4, 4 + n)));
      }
    });
    c.on("end", () => reject(new Error("ssh-agent closed the connection")));
  });
}

/** A signer for a key held by ssh-agent. */
export class AgentSigner implements Signer {
  readonly publicBlob: Uint8Array;
  readonly comment: string;
  private sock: string;

  constructor(sock: string, publicBlob: Uint8Array, comment: string) {
    this.sock = sock;
    this.publicBlob = publicBlob;
    this.comment = comment;
  }

  async sign(data: Uint8Array): Promise<Uint8Array> {
    const flags = keyType(this.publicBlob) === "ssh-rsa" ? AGENT_RSA_SHA2_512 : 0;
    const req = concat(new Uint8Array([AGENT_SIGN_REQUEST]), sshString(this.publicBlob), sshString(data), u32(flags));
    const ans = await agentCall(this.sock, req);
    if (ans[0] !== AGENT_SIGN_RESPONSE) throw new Error("ssh-agent refused to sign");
    const r = new SSHReader(ans.subarray(1));
    return r.string().slice();
  }
}

/** The keys of the ssh-agent at sock, or at SSH_AUTH_SOCK. Empty when none runs. */
export async function agentSigners(sock = process.env.SSH_AUTH_SOCK): Promise<AgentSigner[]> {
  if (!sock) return [];
  let ans: Uint8Array;
  try {
    ans = await agentCall(sock, new Uint8Array([AGENT_REQUEST_IDENTITIES]));
  } catch {
    return [];
  }
  if (ans[0] !== AGENT_IDENTITIES_ANSWER) return [];
  const r = new SSHReader(ans.subarray(1));
  const count = r.u32();
  const out: AgentSigner[] = [];
  for (let i = 0; i < Math.min(count, 64); i++) {
    const blob = r.string().slice();
    const comment = r.text();
    if (keyType(blob).endsWith("-cert-v01@openssh.com")) continue;
    out.push(new AgentSigner(sock, blob, comment));
  }
  return out;
}

/** The keys of ssh-agent, then ~/.ssh/id_ed25519, id_ecdsa and id_rsa that have no passphrase. */
export async function defaultSigners(): Promise<Signer[]> {
  const out: Signer[] = [...(await agentSigners())];
  const seen = new Set(out.map((s) => Buffer.from(s.publicBlob).toString("hex")));
  for (const name of ["id_ed25519", "id_ecdsa", "id_rsa"]) {
    let s: KeySigner;
    try {
      s = loadKey(join(homedir(), ".ssh", name));
    } catch {
      continue;
    }
    const k = Buffer.from(s.publicBlob).toString("hex");
    if (!seen.has(k)) {
      seen.add(k);
      out.push(s);
    }
  }
  return out;
}
