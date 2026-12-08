// The key proof on a carrier without a TLS exporter, such as WebTransport in
// a browser (section 5.6 of docs/protocol/TRP.md).

import { concat, sha256, utf8 } from "./bytes.ts";

/** The label at the start of the binding value. */
export const BINDING_LABEL = "tuios-trp-wt/1";

/** The length of the nonce of an AuthChallenge. */
export const NONCE_LEN = 32;

/**
 * The value the key proof signs in place of the exporter value: the SHA-256
 * of the label, a zero byte, the nonce and the hash of the pinned
 * certificate.
 */
export function bindingValue(nonce: Uint8Array, certHash: Uint8Array): Promise<Uint8Array> {
  return sha256(concat(utf8(BINDING_LABEL), new Uint8Array([0]), nonce, certHash));
}
