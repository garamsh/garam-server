import { afterEach, expect, test, vi } from "vitest";

import {
  Ended,
  events,
  follow,
  LONGEST_EVENT,
  SILENCE,
  STEADY,
  type Event,
} from "./stream";

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const bytes = (text: string) => new TextEncoder().encode(text);

test("events are read however their bytes are cut", async () => {
  const whole = bytes(
    ': hi\n\nevent: list\ndata: {"a":"가"}\n\nevent: ready\n',
  );
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      for (const byte of whole) controller.enqueue(new Uint8Array([byte]));
      controller.close();
    },
  });
  const read: Event[] = [];

  for await (const event of events(body, () => {})) read.push(event);

  // The last one had no blank line after it, so it never ended.
  expect(read).toEqual([{ name: "list", data: { a: "가" } }]);
});

// A garam whose streams say only what `first` holds.
function silent(first: string) {
  const fetch = vi.fn((_path: string, init?: RequestInit) =>
    Promise.resolve(
      new Response(
        new ReadableStream<Uint8Array>({
          start(controller) {
            if (first) controller.enqueue(bytes(first));
            init?.signal?.addEventListener("abort", () =>
              controller.error(new DOMException("aborted", "AbortError")),
            );
          },
        }),
      ),
    ),
  );
  vi.stubGlobal("fetch", fetch);
  return fetch;
}

test.each([
  ["from the start", ""],
  ["after a line", ": open\n\n"],
])("a stream silent %s is opened anew, ever later", async (_, first) => {
  vi.useFakeTimers();
  vi.spyOn(Math, "random").mockReturnValue(1);
  const fetch = silent(first);
  const stop = new AbortController();
  const broke = vi.fn();
  const running = follow("/s", stop.signal, async () => {}, broke);

  await vi.advanceTimersByTimeAsync(SILENCE);
  expect(broke).toHaveBeenCalledTimes(1);
  await vi.advanceTimersByTimeAsync(1000);
  expect(fetch).toHaveBeenCalledTimes(2);

  await vi.advanceTimersByTimeAsync(SILENCE + 1999);
  expect(fetch).toHaveBeenCalledTimes(2);
  await vi.advanceTimersByTimeAsync(1);
  expect(fetch).toHaveBeenCalledTimes(3);

  stop.abort();
  await running;
});

test.each([401, 403, 404])("a %i is not asked again", async (status) => {
  vi.stubGlobal(
    "fetch",
    vi.fn(() => Promise.resolve(new Response(null, { status }))),
  );

  const running = follow(
    "/s",
    new AbortController().signal,
    async () => {},
    () => {},
  );

  await expect(running).rejects.toEqual(new Ended(status));
});

async function all(...chunks: string[]) {
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      for (const chunk of chunks) controller.enqueue(bytes(chunk));
      controller.close();
    },
  });
  const read: Event[] = [];
  for await (const event of events(body, () => {})) read.push(event);
  return read;
}

const half = "a".repeat(LONGEST_EVENT / 2);

test.each([
  ["a line without an end", [`data: ${half}`, half]],
  ["an event of many lines", [`data: ${half}\n`, `data: ${half}\n`]],
])("%s past 256 KiB is not read", async (_, chunks) => {
  await expect(all("event: list\n", ...chunks)).rejects.toThrow("too long");
});

test("comment lines are no part of an event's length", async () => {
  const comment = `: ${half}\n`;

  const read = await all(comment, comment, comment, "event: a\ndata: 1\n\n");

  expect(read).toEqual([{ name: "a", data: 1 }]);
});

// Streams that say `ready` and end after `held` milliseconds.
function readies(held: number) {
  const fetch = vi.fn((_path: string, init?: RequestInit) =>
    Promise.resolve(
      new Response(
        new ReadableStream<Uint8Array>({
          start(controller) {
            controller.enqueue(bytes("event: ready\ndata: {}\n\n"));
            const later = setTimeout(() => controller.close(), held);
            init?.signal?.addEventListener("abort", () => {
              clearTimeout(later);
              controller.error(new DOMException("aborted", "AbortError"));
            });
          },
        }),
      ),
    ),
  );
  vi.stubGlobal("fetch", fetch);
  return fetch;
}

test.each([
  ["at once", 0, 2000],
  ["after a minute", STEADY, 1000],
])("a stream that ends %s after ready waits", async (_, held, second) => {
  vi.useFakeTimers();
  vi.spyOn(Math, "random").mockReturnValue(1);
  const fetch = readies(held);
  const stop = new AbortController();
  const running = follow(
    "/s",
    stop.signal,
    async () => {},
    () => {},
  );

  await vi.advanceTimersByTimeAsync(held + 1010);
  expect(fetch).toHaveBeenCalledTimes(2);
  await vi.advanceTimersByTimeAsync(held + second - 20);
  expect(fetch).toHaveBeenCalledTimes(2);
  await vi.advanceTimersByTimeAsync(30);
  expect(fetch).toHaveBeenCalledTimes(3);

  stop.abort();
  await running;
});
