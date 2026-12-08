import { FrameReader, Family, Type, encode as encodeFrame } from "./frame.js";
import { ConnectionClosed } from "./carrier.js";
import { Auth, AuthChallenge, AuthResult, Error as ErrorMsg, Event, Hello, PaneSeq, Ping, Pong, StreamOpen, Verb, VerbResult, Welcome, } from "./messages.js";
import { fingerprint, signProof } from "./sshsig.js";
import { fromUTF8, utf8 } from "./bytes.js";
import { NONCE_LEN, bindingValue } from "./binding.js";
import { Queue, TimeoutError, withTimeout } from "./queue.js";
import { InputLog, InputStream, PaneOutput, PaneStream } from "./panes.js";
export const VERSION = "0.1.0";
export const BUILD = "tuios-trp-typescript/" + VERSION;
export const PROTOCOL_VERSION = 1n;
export const EXPORTER_LABEL = "EXPORTER-tuios-auth";
export const EXPORTER_LEN = 32;
export const MAX_AUTH_TRIES = 8;
export const HEARTBEAT_INTERVAL_MS = 15_000;
export const HEARTBEAT_MISSES = 2;
export const CAP_STATE_SYNC = 1n;
export const CODE_OK = 0;
export const CODE_PROTOCOL = 1;
export const CODE_NOT_AUTHORIZED = 2;
export const CODE_TIMEOUT = 3;
export const CODE_NOT_ALLOWED = 4;
export class ProtocolError extends ConnectionClosed {
    constructor(message) {
        super(message, CODE_PROTOCOL);
        this.name = "ProtocolError";
    }
}
export class NotAuthorized extends Error {
    constructor(message) {
        super(message);
        this.name = "NotAuthorized";
    }
}
export class VerbError extends Error {
    verb;
    result;
    constructor(verb, message, result) {
        super(message);
        this.name = "VerbError";
        this.verb = verb;
        this.result = result;
    }
    get code() {
        const r = this.result;
        if (typeof r === "object" && r !== null && typeof r.code === "string") {
            return r.code;
        }
        return undefined;
    }
}
async function challengeBinding(f, certHash) {
    if (f.type !== Type.AUTH_CHALLENGE)
        throw new ProtocolError(`the server sent frame type ${f.type} in place of an AuthChallenge`);
    const ch = AuthChallenge.decode(f.body);
    if (ch.nonce.length !== NONCE_LEN)
        throw new ProtocolError(`the AuthChallenge nonce is ${ch.nonce.length} bytes, not ${NONCE_LEN}`);
    return bindingValue(ch.nonce, certHash);
}
export class EventStream {
    result;
    q;
    constructor(q, result) {
        this.q = q;
        this.result = result;
    }
    next(timeoutMs) {
        return this.q.next(timeoutMs);
    }
    async *[Symbol.asyncIterator]() {
        for (;;) {
            const ev = await this.q.next();
            if (ev === undefined)
                return;
            yield ev;
        }
    }
}
function verbValue(name, res) {
    const result = res.result.length > 0 ? JSON.parse(fromUTF8(res.result)) : null;
    if (res.error)
        throw new VerbError(name, res.error, result);
    return result;
}
export class Client {
    conn;
    session = "";
    sessionId = new Uint8Array(0);
    resumeToken = new Uint8Array(0);
    resumed = false;
    caps = 0n;
    principal = "";
    keyFingerprint = "";
    rttMs;
    ctl;
    ctlReader;
    nextID = 1n;
    pending = new Map();
    events = new Map();
    paneOutputs = new Queue();
    lastRecv = Date.now();
    pingSeq = 0n;
    pings = new Map();
    beat;
    closeError;
    closedResolve;
    closedPromise;
    constructor(conn) {
        this.conn = conn;
        this.closedPromise = new Promise((r) => (this.closedResolve = r));
    }
    static async start(conn, opts) {
        if (opts.signers.length === 0)
            throw new NotAuthorized("no SSH key to prove: start ssh-agent or give a key");
        const c = new Client(conn);
        c.session = opts.session ?? "";
        try {
            await withTimeout(c.handshake(opts), opts.timeoutMs ?? 60_000, "the session setup");
        }
        catch (e) {
            conn.close(CODE_OK, "");
            throw e;
        }
        void c.readControl();
        void c.acceptStreams();
        void conn.closed.then((info) => {
            const err = info.code !== undefined && info.remote
                ? new ConnectionClosed(`the server closed the connection (code ${info.code})${info.reason ? ": " + info.reason : ""}`, info.code, info.reason)
                : new ConnectionClosed(info.reason || "the connection to the server ended");
            c.fail(err);
        });
        const interval = opts.heartbeatMs ?? HEARTBEAT_INTERVAL_MS;
        c.beat = setInterval(() => c.heartbeat(interval), interval);
        c.beat.unref?.();
        return c;
    }
    async handshake(opts) {
        this.ctl = await this.conn.openStream();
        this.ctlReader = new FrameReader(this.ctl);
        const hello = Hello.create({
            version: PROTOCOL_VERSION,
            caps: opts.caps ?? 0n,
            resumeToken: opts.resumeToken ?? new Uint8Array(0),
            panes: (opts.panes ?? []).map(([pane, seq]) => PaneSeq.create({ pane, seq })),
            build: opts.build ?? BUILD,
        });
        const first = encodeFrame(Type.STREAM_OPEN, StreamOpen.encode(StreamOpen.create({ family: Family.CONTROL })));
        const second = encodeFrame(Type.HELLO, Hello.encode(hello));
        const both = new Uint8Array(first.length + second.length);
        both.set(first);
        both.set(second, first.length);
        await this.ctl.write(both);
        let msg = this.conn.exportKeyingMaterial(EXPORTER_LABEL, EXPORTER_LEN);
        if (msg === undefined) {
            const certHash = this.conn.certHash;
            if (certHash === undefined && !opts.binding)
                throw new ProtocolError("the carrier has no TLS exporter and no other binding");
            const first = await this.nextControlFrame();
            msg = certHash !== undefined ? await challengeBinding(first, certHash) : await opts.binding(first);
        }
        let tries = 0;
        const refusals = [];
        for (const signer of opts.signers) {
            if (tries >= MAX_AUTH_TRIES)
                break;
            tries++;
            const proof = await signProof(signer, msg);
            await this.ctl.write(encodeFrame(Type.AUTH, Auth.encode(Auth.create({ sig: proof }))));
            for (;;) {
                const f = await this.nextControlFrame();
                if (f.type === Type.VERB_RESULT)
                    continue;
                if (f.type === Type.AUTH_RESULT) {
                    refusals.push(AuthResult.decode(f.body).message);
                    break;
                }
                if (f.type === Type.WELCOME) {
                    const wel = Welcome.decode(f.body);
                    if (wel.sessionId.length !== 16)
                        throw new ProtocolError("the server sent a session id that is not 16 bytes");
                    this.sessionId = wel.sessionId;
                    this.resumeToken = wel.resumeToken;
                    this.resumed = wel.resumed;
                    this.caps = wel.caps;
                    this.principal = wel.principal;
                    this.keyFingerprint = await fingerprint(signer.publicBlob);
                    return;
                }
                throw new ProtocolError(`the server sent frame type ${f.type} during the handshake`);
            }
        }
        const why = refusals.length > 0 ? refusals[refusals.length - 1] : "no key was tried";
        throw new NotAuthorized(`the server accepted none of the keys: ${why}`);
    }
    async nextControlFrame() {
        let f;
        try {
            f = await this.ctlReader.read();
        }
        catch (e) {
            if (e instanceof ConnectionClosed)
                throw e;
            f = null;
        }
        if (f === null) {
            const info = await Promise.race([this.conn.closed, new Promise((r) => setTimeout(() => r(undefined), 50))]);
            if (info?.code !== undefined) {
                throw new ConnectionClosed(`the server closed the connection (code ${info.code})${info.reason ? ": " + info.reason : ""}`, info.code, info.reason);
            }
            throw new ConnectionClosed("the connection to the server ended");
        }
        this.lastRecv = Date.now();
        return f;
    }
    async readControl() {
        try {
            for (;;) {
                const f = await this.nextControlFrame();
                switch (f.type) {
                    case Type.PING:
                        await this.send(Type.PONG, f.body);
                        break;
                    case Type.PONG: {
                        const p = Pong.decode(f.body);
                        const ms = Number(BigInt(Date.now()) * 1000000n - p.time) / 1e6;
                        if (p.seq === this.pingSeq)
                            this.rttMs = ms;
                        const w = this.pings.get(p.seq);
                        if (w) {
                            this.pings.delete(p.seq);
                            w.resolve(ms);
                        }
                        break;
                    }
                    case Type.VERB_RESULT: {
                        const res = VerbResult.decode(f.body);
                        const p = this.pending.get(res.id);
                        if (p) {
                            this.pending.delete(res.id);
                            p.resolve(res);
                        }
                        break;
                    }
                    case Type.ERROR: {
                        const e = ErrorMsg.decode(f.body);
                        throw new ConnectionClosed(`the server ended the session: ${e.message}`, e.code, e.message);
                    }
                }
            }
        }
        catch (e) {
            this.fail(e);
        }
    }
    heartbeat(interval) {
        if (this.closed)
            return;
        if (Date.now() - this.lastRecv > HEARTBEAT_MISSES * interval) {
            this.fail(new ConnectionClosed("the server stopped answering"));
            this.conn.close(CODE_TIMEOUT, "the server stopped answering");
            return;
        }
        this.pingSeq++;
        void this.send(Type.PING, Ping.encode(Ping.create({ seq: this.pingSeq, time: BigInt(Date.now()) * 1000000n }))).catch(() => { });
    }
    async ping(timeoutMs = 10_000) {
        this.pingSeq++;
        const seq = this.pingSeq;
        const p = new Promise((resolve, reject) => this.pings.set(seq, { resolve, reject }));
        try {
            await this.send(Type.PING, Ping.encode(Ping.create({ seq, time: BigInt(Date.now()) * 1000000n })));
            return await withTimeout(p, timeoutMs, "the ping");
        }
        finally {
            this.pings.delete(seq);
        }
    }
    fail(err) {
        if (this.closeError)
            return;
        if (!(err instanceof ConnectionClosed))
            err = new ProtocolError(err.message);
        this.closeError = err;
        if (this.beat !== undefined)
            clearInterval(this.beat);
        for (const p of this.pending.values())
            p.reject(err);
        this.pending.clear();
        for (const p of this.pings.values())
            p.reject(err);
        this.pings.clear();
        for (const q of this.events.values())
            q.end();
        this.paneOutputs.end();
        this.closedResolve();
    }
    async send(type, body) {
        if (this.closeError)
            throw this.closeError;
        await this.ctl.write(encodeFrame(type, body));
    }
    get closed() {
        return this.closeError !== undefined;
    }
    async waitClosed() {
        await this.closedPromise;
        return this.closeError;
    }
    close() {
        if (!this.closeError) {
            this.conn.close(CODE_OK, "");
            this.fail(new ConnectionClosed("the client closed the connection"));
        }
    }
    async verb(name, params, timeoutMs = 60_000) {
        const id = this.nextID++;
        const p = new Promise((resolve, reject) => this.pending.set(id, { name, resolve, reject }));
        const body = params ? utf8(JSON.stringify(params)) : new Uint8Array(0);
        try {
            await this.send(Type.VERB, Verb.encode(Verb.create({ id, name, params: body })));
            return await withTimeout(p, timeoutMs, `the verb ${name}`);
        }
        finally {
            this.pending.delete(id);
        }
    }
    async call(name, params, timeoutMs) {
        return verbValue(name, await this.verb(name, params, timeoutMs));
    }
    async subscribe(params, timeoutMs) {
        const id = this.nextID++;
        const q = this.eventsQueue(id);
        const p = new Promise((resolve, reject) => this.pending.set(id, { name: "subscribe", resolve, reject }));
        const body = params ? utf8(JSON.stringify(params)) : new Uint8Array(0);
        let res;
        try {
            await this.send(Type.VERB, Verb.encode(Verb.create({ id, name: "subscribe", params: body })));
            res = await withTimeout(p, timeoutMs ?? 60_000, "the verb subscribe");
        }
        catch (e) {
            this.events.delete(id);
            throw e;
        }
        finally {
            this.pending.delete(id);
        }
        try {
            return new EventStream(q, verbValue("subscribe", res));
        }
        catch (e) {
            this.events.delete(id);
            throw e;
        }
    }
    eventsQueue(id) {
        let q = this.events.get(id);
        if (!q) {
            q = new Queue();
            this.events.set(id, q);
        }
        return q;
    }
    async acceptStreams() {
        for (;;) {
            const st = await this.conn.acceptStream();
            if (st === null)
                return;
            void this.acceptStream(st);
        }
    }
    async acceptStream(st) {
        const r = new FrameReader(st);
        let op;
        try {
            const f = await withTimeout(r.read(), 10_000, "the StreamOpen frame");
            if (f === null || f.type !== Type.STREAM_OPEN || f.body.length > 256) {
                st.abort();
                return;
            }
            op = StreamOpen.decode(f.body);
        }
        catch {
            st.abort();
            return;
        }
        if (op.family === Family.EVENTS) {
            const q = this.eventsQueue(op.transfer);
            try {
                for (;;) {
                    const f = await r.read();
                    if (f === null)
                        break;
                    if (f.type === Type.EVENT)
                        q.push(Event.decode(f.body));
                }
            }
            catch {
            }
            q.end();
        }
        else if (op.family === Family.PANE_OUTPUT) {
            try {
                this.paneOutputs.push(await PaneOutput.open(op, st, r));
            }
            catch {
                st.abort();
            }
        }
        else {
            const e = ErrorMsg.create({ code: CODE_NOT_ALLOWED, message: "the client does not take this stream" });
            await st.write(encodeFrame(Type.ERROR, ErrorMsg.encode(e))).catch(() => { });
            await st.closeWrite().catch(() => { });
        }
    }
    async openStream(open) {
        if (this.closeError)
            throw this.closeError;
        const st = await this.conn.openStream();
        await st.write(encodeFrame(Type.STREAM_OPEN, StreamOpen.encode(open)));
        return st;
    }
    openDaemon() {
        return this.openStream(StreamOpen.create({ family: Family.DAEMON }));
    }
    async streamPane(window, params = {}) {
        const p = { window };
        if (this.session)
            p.session = this.session;
        Object.assign(p, params);
        return PaneStream.start(await this.openDaemon(), p);
    }
    async nextPaneOutput(timeoutMs) {
        const po = await this.paneOutputs.next(timeoutMs);
        if (po === undefined)
            throw this.closeError ?? new ConnectionClosed("the connection is closed");
        return po;
    }
    async openInput(pane, opts = {}) {
        const st = await this.openStream(StreamOpen.create({ family: Family.INPUT, pane, transfer: opts.attach ?? 0n }));
        return new InputStream(st, opts.log ?? new InputLog());
    }
}
export { TimeoutError };
