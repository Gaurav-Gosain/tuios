import { concat, sha256, utf8 } from "./bytes.js";
export const BINDING_LABEL = "tuios-trp-wt/1";
export const NONCE_LEN = 32;
export function bindingValue(nonce, certHash) {
    return sha256(concat(utf8(BINDING_LABEL), new Uint8Array([0]), nonce, certHash));
}
