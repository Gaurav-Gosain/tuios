// The Node entry point: everything of index.ts, the TCP carrier and SSH keys.

import { Client } from "./client.ts";
import type { SessionOptions } from "./client.ts";
import { dialTCP, parsePin, DEFAULT_PORT } from "./tcp.ts";
import { defaultSigners } from "./keys.ts";
import type { Signer } from "./sshsig.ts";

export * from "./index.ts";
export * from "./keys.ts";
export * from "./tcp.ts";

/** Read tuios://host[:port]/session, host:port or host. Returns host, port and session. */
export function parseTarget(target: string): { host: string; port: number; session: string } {
  const t = target.includes("://") ? target : "tuios://" + target;
  let u: URL;
  try {
    u = new URL(t);
  } catch {
    throw new Error(`${JSON.stringify(target)} is not a tuios:// URI`);
  }
  if (u.protocol !== "tuios:") throw new Error(`${JSON.stringify(target)} is not a tuios:// URI`);
  const host = u.hostname.replace(/^\[|\]$/g, "");
  if (!host) throw new Error(`${JSON.stringify(target)} names no host`);
  return { host, port: u.port ? Number(u.port) : DEFAULT_PORT, session: decodeURIComponent(u.pathname.replace(/^\/+|\/+$/g, "")) };
}

/** Options of connect: the session options, the pin, and the keys. */
export interface ConnectOptions extends Omit<SessionOptions, "signers" | "session" | "pin"> {
  /** The pin of the server key, SHA256: and 43 base64 characters. */
  pin: string | Uint8Array;
  /** The keys to prove. Default: the keys of ssh-agent and the default key files. */
  signers?: Signer[];
}

/**
 * Connect to target over TLS and TCP, check the server key against pin and
 * prove an SSH key.
 */
export async function connect(target: string, opts: ConnectOptions): Promise<Client> {
  const { host, port, session } = parseTarget(target);
  const pin = typeof opts.pin === "string" ? parsePin(opts.pin) : opts.pin;
  const signers = opts.signers ?? (await defaultSigners());
  const conn = await dialTCP(host, port, pin, { timeoutMs: opts.timeoutMs });
  return Client.start(conn, { ...opts, pin, signers, session });
}
