// A Server Action queues behind the one before it, but a read is a GET
// and would pass it. A read asked for after a write is therefore held
// for that write, so it answers what the write left; reads are not held
// for one another.

/**
 * The longest a write holds reads back, past the fifteen seconds a write
 * is given: one may never be answered.
 */
export const HELD_MS = 16_000;

const writing = new Set<Promise<void>>();

function written<T>(write: Promise<T>): Promise<T> {
  const held = new Promise<void>((resolve) => {
    const timer = setTimeout(resolve, HELD_MS);
    const settled = () => {
      clearTimeout(timer);
      resolve();
    };
    write.then(settled, settled);
  });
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
