import { concat, toBase64 } from "./bytes.js";
import { sshString } from "./sshsig.js";
export class WebCryptoSigner {
    publicBlob;
    comment;
    keys;
    constructor(keys, rawPublic, comment) {
        this.keys = keys;
        this.comment = comment;
        this.publicBlob = concat(sshString("ssh-ed25519"), sshString(rawPublic));
    }
    static async generate(comment = "") {
        const keys = (await crypto.subtle.generateKey({ name: "Ed25519" }, false, ["sign", "verify"]));
        return WebCryptoSigner.fromKeys(keys, comment);
    }
    static async fromKeys(keys, comment = "") {
        const raw = new Uint8Array(await crypto.subtle.exportKey("raw", keys.publicKey));
        if (raw.length !== 32)
            throw new Error("the public key is not an Ed25519 key");
        return new WebCryptoSigner(keys, raw, comment);
    }
    async sign(data) {
        const sig = new Uint8Array(await crypto.subtle.sign({ name: "Ed25519" }, this.keys.privateKey, data));
        return concat(sshString("ssh-ed25519"), sshString(sig));
    }
    authorizedKey() {
        return `ssh-ed25519 ${toBase64(this.publicBlob)}${this.comment ? " " + this.comment : ""}`;
    }
}
const DB_VERSION = 1;
const STORE = "keys";
function request(r) {
    return new Promise((resolve, reject) => {
        r.onsuccess = () => resolve(r.result);
        r.onerror = () => reject(r.error);
    });
}
function openDB(name) {
    const r = indexedDB.open(name, DB_VERSION);
    r.onupgradeneeded = () => {
        r.result.createObjectStore(STORE);
    };
    return request(r);
}
export async function browserKey(name = "tuios-trp", comment = "browser") {
    const db = await openDB(name);
    try {
        const got = (await request(db.transaction(STORE, "readonly").objectStore(STORE).get("ed25519")));
        if (got?.privateKey && got.publicKey)
            return await WebCryptoSigner.fromKeys(got, comment);
        const s = await WebCryptoSigner.generate(comment);
        await request(db.transaction(STORE, "readwrite").objectStore(STORE).put(s.keys, "ed25519"));
        return s;
    }
    finally {
        db.close();
    }
}
