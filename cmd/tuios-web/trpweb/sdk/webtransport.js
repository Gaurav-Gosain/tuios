import { ConnectionClosed, PinMismatch } from "./carrier.js";
import { fromHex } from "./bytes.js";
export const WEBTRANSPORT_PATH = "/trp";
export class NoWebTransport extends Error {
    constructor(message = "this browser has no WebTransport") {
        super(message);
        this.name = "NoWebTransport";
    }
}
export function hasWebTransport() {
    return typeof globalThis.WebTransport === "function";
}
export async function dialWebTransport(url, opts) {
    if (!hasWebTransport())
        throw new NoWebTransport();
    const certHash = typeof opts.certHash === "string" ? fromHex(opts.certHash) : opts.certHash;
    if (certHash.length !== 32)
        throw new PinMismatch("a certificate hash is 32 bytes");
    const wt = new WebTransport(url, {
        serverCertificateHashes: [{ algorithm: "sha-256", value: certHash }],
        allowPooling: false,
        requireUnreliable: false,
    });
    try {
        await wt.ready;
    }
    catch (e) {
        throw new ConnectionClosed(`cannot open a WebTransport session to ${url}: ${e.message ?? e}`);
    }
    return new WTConn(wt, certHash);
}
class WTConn {
    kind = "webtransport";
    certHash;
    closed;
    wt;
    incoming;
    nextOut = 1;
    nextIn = 0;
    localClose = false;
    constructor(wt, certHash) {
        this.wt = wt;
        this.certHash = certHash;
        this.incoming = wt.incomingBidirectionalStreams.getReader();
        this.closed = wt.closed.then((info) => {
            const remote = !this.localClose;
            return info.closeCode === 0 && info.reason === "" && !remote
                ? { reason: "", remote }
                : { code: info.closeCode, reason: info.reason ?? "", remote };
        }, (e) => ({ reason: e?.message ?? String(e), remote: !this.localClose }));
    }
    async openStream() {
        const s = await this.wt.createBidirectionalStream();
        const id = this.nextOut;
        this.nextOut += 2;
        return new WTStream(s, id);
    }
    async acceptStream() {
        try {
            const r = await this.incoming.read();
            if (r.done)
                return null;
            const id = this.nextIn;
            this.nextIn += 2;
            return new WTStream(r.value, id);
        }
        catch {
            return null;
        }
    }
    exportKeyingMaterial() {
        return undefined;
    }
    close(code, reason) {
        this.localClose = true;
        try {
            this.wt.close({ closeCode: code, reason });
        }
        catch {
        }
    }
}
class WTStream {
    id;
    reader;
    writer;
    ended = false;
    constructor(s, id) {
        this.id = id;
        this.reader = s.readable.getReader();
        this.writer = s.writable.getWriter();
    }
    async read() {
        const r = await this.reader.read();
        if (r.done)
            return null;
        return r.value;
    }
    async write(b) {
        await this.writer.write(b);
    }
    async closeWrite() {
        if (this.ended)
            return;
        this.ended = true;
        await this.writer.close();
    }
    close() {
        void this.closeWrite().catch(() => { });
        void this.reader.cancel().catch(() => { });
    }
    abort(code = 0) {
        this.ended = true;
        void this.writer.abort(new WebTransportError("reset", { streamErrorCode: code & 0xff })).catch(() => { });
        void this.reader.cancel().catch(() => { });
    }
}
