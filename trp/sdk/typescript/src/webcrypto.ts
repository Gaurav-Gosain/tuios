// An SSH key in WebCrypto, for a browser: an Ed25519 key that the page
// cannot read out, kept in IndexedDB. Its public key goes into
// authorized_keys on the server like any other SSH key.

import { concat, toBase64 } from "./bytes.ts";
import { sshString } from "./sshsig.ts";
import type { Signer } from "./sshsig.ts";

/** An Ed25519 key in WebCrypto as an SSH signer. */
export class WebCryptoSigner implements Signer {
  readonly publicBlob: Uint8Array;
  readonly comment: string;
  /** The key pair. The private key cannot be exported. */
  readonly keys: CryptoKeyPair;

  private constructor(keys: CryptoKeyPair, rawPublic: Uint8Array, comment: string) {
    this.keys = keys;
    this.comment = comment;
    this.publicBlob = concat(sshString("ssh-ed25519"), sshString(rawPublic));
  }

  /** Make a new key. The private key cannot be exported. */
  static async generate(comment = ""): Promise<WebCryptoSigner> {
    const keys = (await crypto.subtle.generateKey({ name: "Ed25519" }, false, ["sign", "verify"])) as CryptoKeyPair;
    return WebCryptoSigner.fromKeys(keys, comment);
  }

  /** Wrap a key pair, such as one read back from IndexedDB. */
  static async fromKeys(keys: CryptoKeyPair, comment = ""): Promise<WebCryptoSigner> {
    const raw = new Uint8Array(await crypto.subtle.exportKey("raw", keys.publicKey));
    if (raw.length !== 32) throw new Error("the public key is not an Ed25519 key");
    return new WebCryptoSigner(keys, raw, comment);
  }

  async sign(data: Uint8Array): Promise<Uint8Array> {
    const sig = new Uint8Array(await crypto.subtle.sign({ name: "Ed25519" }, this.keys.privateKey, data as Uint8Array<ArrayBuffer>));
    return concat(sshString("ssh-ed25519"), sshString(sig));
  }

  /** The line for an authorized_keys file. */
  authorizedKey(): string {
    return `ssh-ed25519 ${toBase64(this.publicBlob)}${this.comment ? " " + this.comment : ""}`;
  }
}

const DB_VERSION = 1;
const STORE = "keys";

function request<T>(r: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    r.onsuccess = () => resolve(r.result);
    r.onerror = () => reject(r.error);
  });
}

function openDB(name: string): Promise<IDBDatabase> {
  const r = indexedDB.open(name, DB_VERSION);
  r.onupgradeneeded = () => {
    r.result.createObjectStore(STORE);
  };
  return request(r);
}

/**
 * The key of this browser under name, from IndexedDB, or a new key that is
 * then kept there. The private key never leaves WebCrypto.
 */
export async function browserKey(name = "tuios-trp", comment = "browser"): Promise<WebCryptoSigner> {
  const db = await openDB(name);
  try {
    const got = (await request(db.transaction(STORE, "readonly").objectStore(STORE).get("ed25519"))) as CryptoKeyPair | undefined;
    if (got?.privateKey && got.publicKey) return await WebCryptoSigner.fromKeys(got, comment);
    const s = await WebCryptoSigner.generate(comment);
    await request(db.transaction(STORE, "readwrite").objectStore(STORE).put(s.keys, "ed25519"));
    return s;
  } finally {
    db.close();
  }
}
