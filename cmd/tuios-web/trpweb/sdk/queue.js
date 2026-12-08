export class Queue {
    items = [];
    waiters = [];
    ended = false;
    push(v) {
        if (this.ended)
            return;
        const w = this.waiters.shift();
        if (w)
            w(v);
        else
            this.items.push(v);
    }
    end() {
        this.ended = true;
        for (const w of this.waiters.splice(0))
            w(undefined);
    }
    get isEnded() {
        return this.ended;
    }
    next(timeoutMs) {
        if (this.items.length > 0)
            return Promise.resolve(this.items.shift());
        if (this.ended)
            return Promise.resolve(undefined);
        return new Promise((resolve, reject) => {
            let timer;
            const w = (v) => {
                if (timer !== undefined)
                    clearTimeout(timer);
                resolve(v);
            };
            this.waiters.push(w);
            if (timeoutMs !== undefined) {
                timer = setTimeout(() => {
                    const i = this.waiters.indexOf(w);
                    if (i >= 0)
                        this.waiters.splice(i, 1);
                    reject(new TimeoutError(`nothing arrived in ${timeoutMs} ms`));
                }, timeoutMs);
            }
        });
    }
}
export class TimeoutError extends Error {
    constructor(message) {
        super(message);
        this.name = "TimeoutError";
    }
}
export function withTimeout(p, ms, what) {
    if (ms === undefined)
        return p;
    let timer;
    return Promise.race([
        p,
        new Promise((_, reject) => {
            timer = setTimeout(() => reject(new TimeoutError(`${what} took more than ${ms} ms`)), ms);
        }),
    ]).finally(() => clearTimeout(timer));
}
