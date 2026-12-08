// A small async queue: push from one side, await next on the other.

export class Queue<T> {
  private items: T[] = [];
  private waiters: ((v: T | undefined) => void)[] = [];
  private ended = false;

  push(v: T): void {
    if (this.ended) return;
    const w = this.waiters.shift();
    if (w) w(v);
    else this.items.push(v);
  }

  /** End the queue: next returns undefined once the items are gone. */
  end(): void {
    this.ended = true;
    for (const w of this.waiters.splice(0)) w(undefined);
  }

  get isEnded(): boolean {
    return this.ended;
  }

  /** The next item, or undefined after end. Rejects after timeoutMs when given. */
  next(timeoutMs?: number): Promise<T | undefined> {
    if (this.items.length > 0) return Promise.resolve(this.items.shift());
    if (this.ended) return Promise.resolve(undefined);
    return new Promise((resolve, reject) => {
      let timer: ReturnType<typeof setTimeout> | undefined;
      const w = (v: T | undefined) => {
        if (timer !== undefined) clearTimeout(timer);
        resolve(v);
      };
      this.waiters.push(w);
      if (timeoutMs !== undefined) {
        timer = setTimeout(() => {
          const i = this.waiters.indexOf(w);
          if (i >= 0) this.waiters.splice(i, 1);
          reject(new TimeoutError(`nothing arrived in ${timeoutMs} ms`));
        }, timeoutMs);
      }
    });
  }
}

export class TimeoutError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "TimeoutError";
  }
}

/** Reject p with a TimeoutError after ms. */
export function withTimeout<T>(p: Promise<T>, ms: number | undefined, what: string): Promise<T> {
  if (ms === undefined) return p;
  let timer: ReturnType<typeof setTimeout>;
  return Promise.race([
    p,
    new Promise<never>((_, reject) => {
      timer = setTimeout(() => reject(new TimeoutError(`${what} took more than ${ms} ms`)), ms);
    }),
  ]).finally(() => clearTimeout(timer));
}
