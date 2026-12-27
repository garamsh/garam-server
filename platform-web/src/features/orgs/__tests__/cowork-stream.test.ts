import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { createCoworkPort, LIVE_MS } from "@/features/orgs/api/cowork-port";
import {
  followPage,
  RETRY_MAX_MS,
  RETRY_MIN_MS,
  STREAM_IDLE_MS,
} from "@/features/orgs/api/cowork-stream";
import { coworkPage } from "@/testing/mocks/cowork";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

/** A stream the test writes to and ends. */
function stream() {
  let out!: ReadableStreamDefaultController<Uint8Array>;
  const made = { cancelled: false };
  const body = new ReadableStream<Uint8Array>({
    start: (controller) => void (out = controller),
    cancel: () => void (made.cancelled = true),
  });
  const write = (text: string) => out.enqueue(new TextEncoder().encode(text));
  return Object.assign(made, {
    reply: () =>
      new Response(body, {
        headers: { "Content-Type": "text/event-stream" },
      }),
    write,
    event: (name: string, data: object) =>
      write(`event: ${name}\ndata: ${JSON.stringify(data)}\n\n`),
    end: () => out.close(),
  });
}

const hidden = () => vi.spyOn(document, "hidden", "get");
const turned = () => document.dispatchEvent(new Event("visibilitychange"));

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("a page's stream", () => {
  let asked: number;
  let answer: () => Response;
  const told = { opened: vi.fn(), wrote: vi.fn(), ended: vi.fn() };

  beforeEach(() => {
    asked = 0;
    for (const one of Object.values(told)) one.mockReset();
    vi.useFakeTimers();
    // The longest wait the jitter allows.
    vi.spyOn(Math, "random").mockReturnValue(1);
    vi.stubGlobal("fetch", () => {
      asked += 1;
      return Promise.resolve().then(() => answer());
    });
  });

  const pass = (ms: number) => vi.advanceTimersByTimeAsync(ms);

  it("tells of a write to the page and of no other event", async () => {
    const open = stream();
    answer = open.reply;
    const follow = followPage("acme", "p1", told);
    await pass(0);
    expect(told.opened).toHaveBeenCalledTimes(1);

    open.write(": keepalive\n\n");
    open.event("writing", { blocks: [] });
    open.event("page", { page: "under", version: 2 });
    await pass(0);
    expect(told.wrote).not.toHaveBeenCalled();

    open.event("update", { revision: 1, update: "" });
    open.write('event: page\ndata: {"page":');
    open.write('"p1"}\n\n');
    await pass(0);
    expect(told.wrote).toHaveBeenCalledTimes(2);
    follow.close();
  });

  it("waits twice as long before each new try, to a limit", async () => {
    answer = () => new Response(null, { status: 503 });
    const follow = followPage("acme", "p1", told);
    await pass(0);
    let wait = RETRY_MIN_MS;
    for (let tries = 1; tries <= 8; tries += 1) {
      await pass(wait - 1);
      expect(asked).toBe(tries);
      await pass(1);
      expect(asked).toBe(tries + 1);
      wait = Math.min(wait * 2, RETRY_MAX_MS);
    }
    expect(told.ended).not.toHaveBeenCalled();
    follow.close();
    await pass(RETRY_MAX_MS * 2);
    expect(asked).toBe(9);
  });

  it.each([400, 401, 403, 404])("stops on a %i", async (status) => {
    answer = () => new Response(null, { status });
    const follow = followPage("acme", "p1", told);
    await pass(RETRY_MAX_MS * 2);
    expect(asked).toBe(1);
    expect(told.ended).toHaveBeenCalledTimes(1);
    follow.close();
  });

  it("connects again where the stream ends or says nothing", async () => {
    let open = stream();
    answer = () => open.reply();
    const follow = followPage("acme", "p1", told);
    await pass(0);
    open.end();
    await pass(0);
    expect(told.ended).toHaveBeenCalledTimes(1);
    open = stream();
    await pass(RETRY_MIN_MS);
    expect(asked).toBe(2);

    // A line keeps it; silence gives it up.
    await pass(STREAM_IDLE_MS - 1);
    open.write(": keepalive\n\n");
    await pass(STREAM_IDLE_MS - 1);
    expect(open.cancelled).toBe(false);
    const silent = open;
    open = stream();
    await pass(RETRY_MIN_MS * 4);
    expect(silent.cancelled).toBe(true);
    expect(asked).toBe(3);
    follow.close();
  });

  it("opens nothing in a hidden tab", async () => {
    answer = () => stream().reply();
    hidden().mockReturnValue(true);
    const follow = followPage("acme", "p1", told);
    await pass(RETRY_MAX_MS);
    expect(asked).toBe(0);
    follow.close();
  });

  it("stays closed where the word that it ended closes it", async () => {
    const open = stream();
    answer = open.reply;
    const follow = followPage("acme", "p1", told);
    told.ended.mockImplementation(() => follow.close());
    await pass(0);
    open.end();
    await pass(RETRY_MAX_MS);
    expect(asked).toBe(1);
  });

  it("holds no connection while the tab is hidden", async () => {
    let open = stream();
    answer = () => open.reply();
    const shown = hidden().mockReturnValue(false);
    const follow = followPage("acme", "p1", told);
    await pass(0);

    shown.mockReturnValue(true);
    turned();
    await pass(0);
    expect(open.cancelled).toBe(true);
    await pass(RETRY_MAX_MS * 2);
    expect(asked).toBe(1);

    open = stream();
    shown.mockReturnValue(false);
    turned();
    await pass(0);
    expect(asked).toBe(2);
    follow.close();
    expect(open.cancelled).toBe(true);
    await pass(RETRY_MAX_MS * 2);
    expect(asked).toBe(2);
  });
});

describe("an open page that is followed", () => {
  const BASE = `${API_URL}/v1/orgs/acme/cowork`;
  let version: number;
  let reads: number;
  let answer: () => Response | Promise<Response>;
  let open: ReturnType<typeof stream>;

  beforeEach(() => {
    version = 1;
    reads = 0;
    answer = () =>
      HttpResponse.json(coworkPage({ id: "p1", title: "Plan", version }));
    open = stream();
    server.use(
      http.get(`${BASE}/pages/p1`, () => {
        reads += 1;
        return answer();
      }),
      http.get("*/cowork/nodes/p1/live/stream", () => open.reply()),
    );
  });

  async function opened() {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    const door = createCoworkPort("acme", { timeZone: "Asia/Seoul" });
    await door.getPage("p1");
    const seen: number[] = [];
    const lost: (Error & { status?: number })[] = [];
    const live = door.openLive(
      "p1",
      (made) => seen.push(made.version),
      (error) => lost.push(error),
    );
    // The stream is open once the page is read to catch up with it.
    await vi.waitFor(() => expect(reads).toBe(2));
    return { door, live, seen, lost };
  }

  it("is read as soon as a write is told of", async () => {
    const { live, seen } = await opened();
    version = 2;
    open.event("update", { revision: 1, update: "" });
    await vi.waitFor(() => expect(seen).toEqual([2]));
    live.close();
  });

  it("is followed no more once closed", async () => {
    let asked: AbortSignal | undefined;
    server.use(
      http.get("*/cowork/nodes/p1/live/stream", ({ request }) => {
        asked = request.signal;
        return open.reply();
      }),
    );
    const { live } = await opened();
    expect(asked!.aborted).toBe(false);
    live.close();
    await vi.waitFor(() => expect(asked!.aborted).toBe(true));
  });

  it("is read again for a write told of during a read", async () => {
    const { live, seen } = await opened();
    let release!: () => void;
    const held = new Promise<void>((done) => void (release = done));
    const stale = version;
    answer = async () => {
      answer = () =>
        HttpResponse.json(coworkPage({ id: "p1", title: "Plan", version: 3 }));
      await held;
      return HttpResponse.json(
        coworkPage({ id: "p1", title: "Plan", version: stale }),
      );
    };
    open.event("update", { revision: 1, update: "" });
    await vi.waitFor(() => expect(reads).toBe(3));
    open.event("update", { revision: 2, update: "" });
    // The second event is read off the stream before the answer comes.
    await new Promise((done) => setTimeout(done, 50));
    release();
    await vi.waitFor(() => expect(seen).toEqual([3]));
    live.close();
  });

  it("is otherwise read on every third turn", async () => {
    const { live } = await opened();
    await vi.advanceTimersByTimeAsync(LIVE_MS * 2);
    await new Promise((done) => setTimeout(done, 50));
    expect(reads).toBe(2);
    await vi.advanceTimersByTimeAsync(LIVE_MS);
    await vi.waitFor(() => expect(reads).toBe(3));
    live.close();
  });

  it("is lost at once where the stream ends on a lost access", async () => {
    const { door, seen, lost } = await opened();
    answer = () => problem(403, "forbidden", "no");
    open.end();
    await vi.waitFor(() => expect(lost).toHaveLength(1));
    expect(lost[0]!.status).toBe(403);
    expect(door.wire("p1")).toBeUndefined();
    expect(seen).toEqual([]);
    expect(vi.getTimerCount()).toBe(0);
  });
});
