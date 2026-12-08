const enc = new TextEncoder();
const dec = new TextDecoder();
export function utf8(s) {
    return enc.encode(s);
}
export function fromUTF8(b) {
    return dec.decode(b);
}
export function concat(...parts) {
    let n = 0;
    for (const p of parts)
        n += p.length;
    const out = new Uint8Array(n);
    let i = 0;
    for (const p of parts) {
        out.set(p, i);
        i += p.length;
    }
    return out;
}
export function equal(a, b) {
    if (a.length !== b.length)
        return false;
    let d = 0;
    for (let i = 0; i < a.length; i++)
        d |= a[i] ^ b[i];
    return d === 0;
}
export function toHex(b) {
    let s = "";
    for (const x of b)
        s += x.toString(16).padStart(2, "0");
    return s;
}
export function fromHex(s) {
    if (s.length % 2 !== 0 || !/^[0-9a-fA-F]*$/.test(s))
        throw new Error("not hex");
    const out = new Uint8Array(s.length / 2);
    for (let i = 0; i < out.length; i++)
        out[i] = parseInt(s.slice(2 * i, 2 * i + 2), 16);
    return out;
}
const B64 = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
export function toBase64(b) {
    let s = "";
    let i = 0;
    for (; i + 2 < b.length; i += 3) {
        const n = (b[i] << 16) | (b[i + 1] << 8) | b[i + 2];
        s += B64[n >> 18] + B64[(n >> 12) & 63] + B64[(n >> 6) & 63] + B64[n & 63];
    }
    if (i < b.length) {
        const n = (b[i] << 16) | ((b[i + 1] ?? 0) << 8);
        s += B64[n >> 18] + B64[(n >> 12) & 63];
        s += i + 1 < b.length ? B64[(n >> 6) & 63] + "=" : "==";
    }
    return s;
}
export function fromBase64(s) {
    let t = s.replace(/-/g, "+").replace(/_/g, "/");
    if (!/^[A-Za-z0-9+/]*={0,2}$/.test(t))
        throw new Error("not base64");
    t = t.replace(/=+$/, "");
    if (t.length % 4 === 1)
        throw new Error("not base64");
    const out = new Uint8Array(Math.floor((t.length * 3) / 4));
    let o = 0;
    for (let i = 0; i < t.length; i += 4) {
        const a = B64.indexOf(t[i]);
        const b = B64.indexOf(t[i + 1]);
        const c = i + 2 < t.length ? B64.indexOf(t[i + 2]) : 0;
        const d = i + 3 < t.length ? B64.indexOf(t[i + 3]) : 0;
        const n = (a << 18) | (b << 12) | (c << 6) | d;
        out[o++] = n >> 16;
        if (i + 2 < t.length)
            out[o++] = (n >> 8) & 255;
        if (i + 3 < t.length)
            out[o++] = n & 255;
    }
    return out;
}
export function toRawBase64(b) {
    return toBase64(b).replace(/=+$/, "");
}
export async function sha256(b) {
    return new Uint8Array(await crypto.subtle.digest("SHA-256", b));
}
export async function sha512(b) {
    return new Uint8Array(await crypto.subtle.digest("SHA-512", b));
}
