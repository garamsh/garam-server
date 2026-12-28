import { afterEach, expect, test, vi } from "vitest";

import { Ended, events, follow, SILENCE, type Event } from "./stream";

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
