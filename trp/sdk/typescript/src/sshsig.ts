// SSH key proofs for TRP authentication (section 5.3 of the spec).
//
// A proof is an sshsig blob (PROTOCOL.sshsig in OpenSSH) with the namespace
// "tuios-trp-auth" over the 32-byte binding value of the connection: the TLS
// exporter value on QUIC and TCP. This module runs in Node and in a browser.
// Node keys (key files and ssh-agent) are in keys.ts.

import { concat, sha256, sha512, toRawBase64, utf8 } from "./bytes.ts";

export const NAMESPACE = "tuios-trp-auth";
const MAGIC = utf8("SSHSIG");

/** A key that can make an SSH signature. */
export interface Signer {
  /** The SSH wire form of the public key. */
  readonly publicBlob: Uint8Array;
  /** A name for the key in messages, such as the file it came from. */
  readonly comment: string;
  /** The SSH signature blob of data: a format string and the signature. */
  sign(data: Uint8Array): Promise<Uint8Array>;
}

export function u32(n: number): Uint8Array {
  const b = new Uint8Array(4);
  new DataView(b.buffer).setUint32(0, n >>> 0);
  return b;
}

export function sshString(b: Uint8Array | string): Uint8Array {
  const v = typeof b === "string" ? utf8(b) : b;
  return concat(u32(v.length), v);
}

/** An SSH mpint of the big-endian unsigned bytes b. */
export function mpint(b: Uint8Array): Uint8Array {
  let i = 0;
  while (i < b.length && b[i] === 0) i++;
  let v = b.subarray(i);
  if (v.length > 0 && v[0]! & 0x80) v = concat(new Uint8Array([0]), v);
  return sshString(v);
}

/** Reads SSH wire data. */
export class SSHReader {
  private b: Uint8Array;
  i = 0;

  constructor(b: Uint8Array) {
    this.b = b;
  }

  get rest(): number {
    return this.b.length - this.i;
  }

  u32(): number {
    if (this.rest < 4) throw new Error("truncated SSH data");
    const v = new DataView(this.b.buffer, this.b.byteOffset + this.i, 4).getUint32(0);
    this.i += 4;
    return v;
  }

  byte(): number {
    if (this.rest < 1) throw new Error("truncated SSH data");
    return this.b[this.i++]!;
  }

  string(): Uint8Array {
    const n = this.u32();
    if (n > this.rest) throw new Error("truncated SSH string");
    const v = this.b.subarray(this.i, this.i + n);
    this.i += n;
    return v;
  }

  text(): string {
    return new TextDecoder().decode(this.string());
  }
}

/** The key type of an SSH public key blob, such as ssh-ed25519. */
export function keyType(publicBlob: Uint8Array): string {
  return new SSHReader(publicBlob).text();
}

/** The SHA256 fingerprint of a public key, as ssh-keygen -l prints it. */
export async function fingerprint(publicBlob: Uint8Array): Promise<string> {
  return "SHA256:" + toRawBase64(await sha256(publicBlob));
}

/** Sign msg as a TRP key proof: an sshsig blob with SHA-512, under namespace. */
export async function signProof(signer: Signer, msg: Uint8Array, namespace = NAMESPACE): Promise<Uint8Array> {
  const digest = await sha512(msg);
  const ns = sshString(namespace);
  const data = concat(MAGIC, ns, sshString(""), sshString("sha512"), sshString(digest));
  const sig = await signer.sign(data);
  return concat(MAGIC, u32(1), sshString(signer.publicBlob), ns, sshString(""), sshString("sha512"), sshString(sig));
}
