// A Server Action queues behind the one before it, but a read is a GET
// and would pass it. A read asked for after a write is therefore held
// for that write, so it answers what the write left; reads are not held
// for one another. Those who ask for one read while it is under way
// share its answer, unless a write was made since it was asked.

/**
 * The longest a write holds reads back, past the fifteen seconds a write
 * is given: one may never be answered.
 */
export const HELD_MS = 16_000;

/** The longest a read under way is joined: one may never be answered. */
export const JOINED_MS = 5_000;

const writing = new Set<Promise<void>>();
const under = new Map<string, Promise<unknown>>();

/** The read under way under `key`, or the one `send` starts. */
export function shared<T>(key: string, send: () => Promise<T>): Promise<T> {
  const found = under.get(key);
  if (found) return found as Promise<T>;
  const sent = send();
  under.set(key, sent);
  const leave = () => {
    clearTimeout(timer);
    if (under.get(key) === sent) under.delete(key);
  };
  const timer = setTimeout(leave, JOINED_MS);
  sent.then(leave, leave);
  return sent;
}

function written<T>(write: Promise<T>): Promise<T> {
  const held = new Promise<void>((resolve) => {
    const timer = setTimeout(resolve, HELD_MS);
    const settled = () => {
      clearTimeout(timer);
      resolve();
    };
    write.then(settled, settled);
  });
  // What was asked before this write may not hold what it leaves.
  under.clear();
  writing.add(held);
  void held.then(() => writing.delete(held));
  return write;
}

/** The writes under way as this is called; at once where there is none. */
export function afterWrites(): Promise<unknown> | undefined {
  return writing.size ? Promise.all(writing) : undefined;
}

/** The module's writes, each holding back the reads asked for after it. */
export function ordering<T extends object>(actions: T): T {
  return new Proxy({} as T, {
    get(_, name) {
      const write = Reflect.get(actions, name) as (
        ...args: unknown[]
      ) => Promise<unknown>;
      return (...args: unknown[]) => written(write(...args));
    },
  });
}
