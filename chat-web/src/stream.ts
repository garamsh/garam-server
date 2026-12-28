// The one connection a device holds to garam, as server-sent events. It
// is read with fetch and not with EventSource, which hides the comment
// lines that say a quiet connection still stands.

/** One event of a device's stream. */
export type Event = { name: string; data: unknown };

/** How long a stream may say nothing before it is opened anew. */
export const SILENCE = 90 * 1000;

const FIRST_WAIT = 1000;
const LONGEST_WAIT = 30 * 1000;

/**
 * How long a stream holds past `ready` before the next loss counts as
 * the first again.
 */
export const STEADY = 60 * 1000;

/** The longest line, and the longest event, that is read. */
export const LONGEST_EVENT = 256 * 1024;

/** How a stream ended where it is not opened again. */
export class Ended extends Error {
  constructor(readonly status: number) {
    super(`stream: ${status}`);
  }
}

/** Reads one response's events, telling of every chunk that came. */
export async function* events(
  body: ReadableStream<Uint8Array>,
  heard: () => void,
): AsyncGenerator<Event> {
  const reader = body.getReader();
  const decoder = new TextDecoder();
  let text = "";
  let name = "";
  let data: string[] = [];
  let held = 0;
  const bounded = (length: number) => {
    if (length > LONGEST_EVENT) throw new Error("stream: event too long");
  };
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) return;
      heard();
      text += decoder.decode(value, { stream: true });
      const lines = text.split("\n");
      text = lines.pop()!;
      for (const line of lines) {
        // A comment is no part of an event.
        if (!line.startsWith(":")) bounded((held += line.length));
        if (line === "") {
          if (name && data.length) {
            yield { name, data: JSON.parse(data.join("\n")) };
          }
          name = "";
          data = [];
          held = 0;
        } else if (line.startsWith("event:")) {
          name = line.slice(6).trim();
        } else if (line.startsWith("data:")) {
          data.push(line.slice(5).trimStart());
        }
      }
      bounded(held + text.length);
    }
  } finally {
    reader.cancel().catch(() => {});
  }
}

function pause(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    const over = () => {
      clearTimeout(timer);
      signal.removeEventListener("abort", over);
      resolve();
    };
    const timer = setTimeout(over, ms);
    signal.addEventListener("abort", over);
  });
}

/**
 * Holds the stream at `path` until `signal` aborts, opening it anew as
 * it breaks or falls silent: after 1 second at first, doubling to 30,
 * with a random part. Events are taken one after another. It throws
 * `Ended` where garam says the device may not follow it.
 */
export async function follow(
  path: string,
  signal: AbortSignal,
  take: (event: Event) => Promise<void>,
  broke: () => void,
): Promise<void> {
  let wait = FIRST_WAIT;
  while (!signal.aborted) {
    const connection = new AbortController();
    const stop = () => connection.abort();
    signal.addEventListener("abort", stop);
    let silence = setTimeout(stop, SILENCE);
    const heard = () => {
      clearTimeout(silence);
      silence = setTimeout(stop, SILENCE);
    };
    let ready: number | undefined;
    try {
      const response = await fetch(path, {
        cache: "no-store",
        signal: connection.signal,
      });
      if ([401, 403, 404].includes(response.status)) {
        throw new Ended(response.status);
      }
      if (response.ok && response.body) {
        for await (const event of events(response.body, heard)) {
          if (signal.aborted) return;
          // The silence counts while garam is waited for, not while
          // this side works.
          clearTimeout(silence);
          await take(event);
          heard();
          if (event.name === "ready") ready = Date.now();
        }
      }
    } catch (error) {
      if (error instanceof Ended) throw error;
    } finally {
      clearTimeout(silence);
      signal.removeEventListener("abort", stop);
      connection.abort();
    }
    if (signal.aborted) return;
    if (ready !== undefined && Date.now() - ready >= STEADY) {
      wait = FIRST_WAIT;
    }
    broke();
    await pause(wait * (0.5 + Math.random() / 2), signal);
    wait = Math.min(wait * 2, LONGEST_WAIT);
  }
}
