import { concat, sha256, sha512, toRawBase64, utf8 } from "./bytes.js";
export const NAMESPACE = "tuios-trp-auth";
const MAGIC = utf8("SSHSIG");
export function u32(n) {
    const b = new Uint8Array(4);
    new DataView(b.buffer).setUint32(0, n >>> 0);
    return b;
}
export function sshString(b) {
    const v = typeof b === "string" ? utf8(b) : b;
    return concat(u32(v.length), v);
}
export function mpint(b) {
    let i = 0;
    while (i < b.length && b[i] === 0)
        i++;
    let v = b.subarray(i);
    if (v.length > 0 && v[0] & 0x80)
        v = concat(new Uint8Array([0]), v);
    return sshString(v);
}
export class SSHReader {
    b;
    i = 0;
    constructor(b) {
        this.b = b;
    }
    get rest() {
        return this.b.length - this.i;
    }
    u32() {
        if (this.rest < 4)
            throw new Error("truncated SSH data");
        const v = new DataView(this.b.buffer, this.b.byteOffset + this.i, 4).getUint32(0);
        this.i += 4;
        return v;
    }
    byte() {
        if (this.rest < 1)
            throw new Error("truncated SSH data");
        return this.b[this.i++];
    }
    string() {
        const n = this.u32();
        if (n > this.rest)
            throw new Error("truncated SSH string");
        const v = this.b.subarray(this.i, this.i + n);
        this.i += n;
        return v;
    }
    text() {
        return new TextDecoder().decode(this.string());
    }
}
export function keyType(publicBlob) {
    return new SSHReader(publicBlob).text();
}
export async function fingerprint(publicBlob) {
    return "SHA256:" + toRawBase64(await sha256(publicBlob));
}
export async function signProof(signer, msg, namespace = NAMESPACE) {
    const digest = await sha512(msg);
    const ns = sshString(namespace);
    const data = concat(MAGIC, ns, sshString(""), sshString("sha512"), sshString(digest));
    const sig = await signer.sign(data);
    return concat(MAGIC, u32(1), sshString(signer.publicBlob), ns, sshString(""), sshString("sha512"), sshString(sig));
}
