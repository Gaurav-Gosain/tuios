import { FrameReader, Type, encode as encodeFrame } from "./frame.js";
import { Input, InputAck, PaneOutputHeader } from "./messages.js";
import { concat, fromUTF8, utf8 } from "./bytes.js";
import { withTimeout } from "./queue.js";
const MAX_STREAM_FRAME = 16 << 20;
export const MAX_INPUT = 64 << 10;
const MAX_TEXT = 1 << 20;
export class StreamRefused extends Error {
    error;
    constructor(message, error) {
        super(message);
        this.name = "StreamRefused";
        this.error = error;
    }
}
function parsePaneFrame(t, p) {
    const dv = new DataView(p.buffer, p.byteOffset, p.byteLength);
    const need = (n) => {
        if (p.length < n)
            throw new Error(`stream-pane frame ${String.fromCharCode(t)} is too short`);
    };
    switch (String.fromCharCode(t)) {
        case "S":
            need(12);
            return { kind: "snapshot", seq: dv.getBigUint64(0), cols: dv.getUint16(8), rows: dv.getUint16(10), data: p.slice(12) };
        case "O":
            need(8);
            return { kind: "output", seq: dv.getBigUint64(0), data: p.slice(8) };
        case "R":
            need(12);
            return { kind: "resize", seq: dv.getBigUint64(0), cols: dv.getUint16(8), rows: dv.getUint16(10) };
        case "H":
            need(8);
            return { kind: "history", rowId: dv.getBigUint64(0) };
        case "E": {
            let v = {};
            try {
                v = JSON.parse(fromUTF8(p));
            }
            catch {
                v = {};
            }
            return { kind: "error", code: String(v.code ?? ""), message: String(v.message ?? fromUTF8(p)) };
        }
        case "X":
            return { kind: "exit", reason: fromUTF8(p) };
        default:
            return { kind: "unknown", type: t, payload: p };
    }
}
function indexOf(hay, needle) {
    outer: for (let i = 0; i + needle.length <= hay.length; i++) {
        for (let j = 0; j < needle.length; j++)
            if (hay[i + j] !== needle[j])
                continue outer;
        return i;
    }
    return -1;
}
export class PaneStream {
    info;
    window;
    seq;
    cols;
    rows;
    exit;
    st;
    r;
    textBuf = new Uint8Array(0);
    constructor(st, r, info) {
        this.st = st;
        this.r = r;
        this.info = info;
        this.window = String(info.window ?? "");
        this.seq = BigInt(Number(info.seq ?? 0));
        this.cols = Number(info.cols ?? 0);
        this.rows = Number(info.rows ?? 0);
    }
    static async start(st, params) {
        const r = new FrameReader(st);
        await st.write(utf8(JSON.stringify({ id: 1, verb: "stream-pane", params }) + "\n"));
        const line = await r.readLine();
        if (line === null)
            throw new StreamRefused("the daemon stream ended before the stream-pane reply");
        const reply = JSON.parse(fromUTF8(line));
        const err = reply.error;
        if (err) {
            const msg = typeof err === "object" && err !== null ? String(err.message ?? "stream-pane failed") : String(err);
            st.abort();
            throw new StreamRefused(msg, err);
        }
        return new PaneStream(st, r, reply.result ?? {});
    }
    async next(timeoutMs) {
        return withTimeout(this.read(), timeoutMs, "the next stream-pane frame");
    }
    async read() {
        if (this.exit)
            return undefined;
        const head = await this.r.readExactly(5);
        if (head === null)
            return undefined;
        const n = new DataView(head.buffer, head.byteOffset, 5).getUint32(1);
        if (n > MAX_STREAM_FRAME)
            throw new Error(`a stream-pane frame of ${n} bytes is too long`);
        const payload = n === 0 ? new Uint8Array(0) : await this.r.readExactly(n);
        if (payload === null)
            return undefined;
        const f = parsePaneFrame(head[0], payload);
        switch (f.kind) {
            case "snapshot":
                this.seq = f.seq;
                this.cols = f.cols;
                this.rows = f.rows;
                this.textBuf = f.data;
                break;
            case "output":
                this.seq = f.seq;
                this.textBuf = concat(this.textBuf, f.data);
                if (this.textBuf.length > MAX_TEXT)
                    this.textBuf = this.textBuf.slice(this.textBuf.length - MAX_TEXT);
                break;
            case "resize":
                this.seq = f.seq;
                this.cols = f.cols;
                this.rows = f.rows;
                break;
            case "exit":
                this.exit = f;
                break;
        }
        return f;
    }
    async *[Symbol.asyncIterator]() {
        for (;;) {
            const f = await this.read();
            if (f === undefined)
                return;
            yield f;
        }
    }
    get text() {
        return this.textBuf;
    }
    async expect(needle, timeoutMs = 10_000) {
        const n = typeof needle === "string" ? utf8(needle) : needle;
        const run = async () => {
            while (indexOf(this.textBuf, n) < 0) {
                if ((await this.read()) === undefined)
                    throw new Error(`the pane stream ended before ${JSON.stringify(fromUTF8(n))} appeared`);
            }
            return this.textBuf;
        };
        return withTimeout(run(), timeoutMs, "the expected output");
    }
    async frame(t, payload) {
        const h = new Uint8Array(5);
        h[0] = t.charCodeAt(0);
        new DataView(h.buffer).setUint32(1, payload.length);
        await this.st.write(concat(h, payload));
    }
    async write(data) {
        const b = typeof data === "string" ? utf8(data) : data;
        for (let i = 0; i < b.length; i += MAX_INPUT)
            await this.frame("I", b.subarray(i, i + MAX_INPUT));
    }
    async lease(cols, rows) {
        const p = new Uint8Array(4);
        new DataView(p.buffer).setUint16(0, cols);
        new DataView(p.buffer).setUint16(2, rows);
        await this.frame("L", p);
    }
    async shown(state) {
        await this.frame("F", new Uint8Array([state]));
    }
    close() {
        this.st.abort();
    }
}
export class PaneOutput {
    pane;
    seq;
    gap;
    replay;
    attach;
    st;
    r;
    constructor(h, attach, st, r) {
        this.pane = h.pane;
        this.seq = h.seq;
        this.gap = h.gap;
        this.replay = h.replay;
        this.attach = attach;
        this.st = st;
        this.r = r;
    }
    static async open(op, st, r) {
        const f = await r.read();
        if (f === null || f.type !== Type.PANE_OUTPUT_HEADER)
            throw new Error("a pane-output stream does not start with PaneOutputHeader");
        return new PaneOutput(PaneOutputHeader.decode(f.body), op.transfer, st, r);
    }
    async read(timeoutMs) {
        const run = async () => {
            for (;;) {
                let f;
                try {
                    f = await this.r.read();
                }
                catch {
                    return null;
                }
                if (f === null)
                    return null;
                if (f.type !== Type.PANE_OUTPUT)
                    continue;
                this.seq += BigInt(f.body.length);
                return f.body;
            }
        };
        return withTimeout(run(), timeoutMs, "the next pane output");
    }
    async *[Symbol.asyncIterator]() {
        for (;;) {
            const b = await this.read();
            if (b === null)
                return;
            yield b;
        }
    }
    close() {
        this.st.abort();
    }
}
export class InputLog {
    static MAX_HELD = 4096;
    nextSeq = 1n;
    acked = 0n;
    held = [];
    waiters = [];
    add(data) {
        const inp = Input.create({ seq: this.nextSeq, data: data.slice() });
        this.nextSeq++;
        this.held.push(inp);
        if (this.held.length > InputLog.MAX_HELD)
            this.held = this.held.slice(-InputLog.MAX_HELD);
        return inp;
    }
    ack(seq) {
        if (seq <= this.acked)
            return;
        this.acked = seq;
        this.held = this.held.filter((i) => i.seq > seq);
        this.changed();
    }
    waitChange() {
        return new Promise((r) => this.waiters.push(r));
    }
    changed() {
        for (const w of this.waiters.splice(0))
            w();
    }
}
export class InputStream {
    log;
    done;
    st;
    ended = false;
    sending = Promise.resolve();
    constructor(st, log) {
        this.st = st;
        this.log = log;
        for (const inp of log.held)
            this.queue(encodeFrame(Type.INPUT, Input.encode(inp)));
        this.done = this.readAcks();
    }
    queue(b) {
        this.sending = this.sending.then(() => this.st.write(b)).catch(() => { });
    }
    async readAcks() {
        const r = new FrameReader(this.st);
        try {
            for (;;) {
                const f = await r.read();
                if (f === null)
                    break;
                if (f.type === Type.INPUT_ACK)
                    this.log.ack(InputAck.decode(f.body).seq);
            }
        }
        catch {
        }
        this.ended = true;
        this.log.changed();
    }
    send(data) {
        const b = typeof data === "string" ? utf8(data) : data;
        if (b.length > MAX_INPUT)
            throw new Error("an Input holds at most 64 KiB");
        const inp = this.log.add(b);
        if (this.ended)
            throw new Error("the input stream ended; open a new one to send the held input");
        this.queue(encodeFrame(Type.INPUT, Input.encode(inp)));
        return inp.seq;
    }
    async waitAcked(seq, timeoutMs = 10_000) {
        const run = async () => {
            while (this.log.acked < seq) {
                if (this.ended)
                    throw new Error("the input stream ended before the ack");
                await this.log.waitChange();
            }
        };
        return withTimeout(run(), timeoutMs, "the input ack");
    }
    close() {
        void this.sending.then(() => this.st.closeWrite()).catch(() => { });
    }
}
