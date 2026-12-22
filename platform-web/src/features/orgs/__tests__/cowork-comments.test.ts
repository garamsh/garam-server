import { HttpResponse, http } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import { commentMethods } from "@/features/orgs/api/cowork-comments";
import { createCoworkPort, LIVE_MS } from "@/features/orgs/api/cowork-port";
import { forgetSends } from "@/features/orgs/api/cowork-sends";
import { dropUnsent, replyStore } from "@/features/orgs/api/cowork-unsent";
import { CALL_WAIT_MS, inTime } from "@/features/orgs/api/cowork-wait";
import { coworkPage } from "@/testing/mocks/cowork";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const PAGE = `${API_URL}/v1/orgs/acme/cowork/pages/p1`;
const COMMENTS = `${API_URL}/v1/orgs/acme/cowork/nodes/p1/comments`;
const AT = "2026-12-20T09:00:00Z";

const port = () => createCoworkPort("acme", { timeZone: "Asia/Seoul" });

const page = (version: number, revision: number) =>
  coworkPage({
    id: "p1",
    title: "Plan",
    body: "alpha",
    version,
    commentsState: { open: 1, revision },
  });

afterEach(() => {
  vi.useRealTimers();
  forgetSends();
});

describe("a comment call", () => {
  const first = {
    id: "c-1",
    author: "grn:root/iam/user/bob",
    name: "Bob",
    bot: false,
    body: "Firm?",
    at: AT,
  };

  it("reads a conversation in the screens' shape", async () => {
    let asked = "";
    server.use(
      http.get(COMMENTS, ({ request }) => {
        asked = new URL(request.url).search;
        return HttpResponse.json({
          comments: [first, { ...first, id: "c-2", thread: "c-1" }],
          threads: [
            {
              id: "c-1",
              first,
              count: 2,
              lastAt: AT,
              place: { quote: "alpha", start: 0, end: 5 },
            },
          ],
          version: 3,
          revision: 7,
          nextPageToken: "more",
        });
      }),
    );

    const list = await commentMethods({ org: "acme" }).listComments("p1", {
      thread: "c-1",
      after: "here",
    });

    expect(asked).toBe("?thread=c-1&pageToken=here");
    expect(list).toMatchObject({
      version: 3,
      revision: 7,
      next: "more",
      comments: [
        { id: "c-1", thread: "c-1" },
        { id: "c-2", thread: "c-1" },
      ],
      threads: [
        {
          id: "c-1",
          count: 2,
          lastAt: Date.parse(AT),
          place: { quote: "alpha", start: 0, end: 5 },
        },
      ],
    });
  });

  it("says what became of a comment", async () => {
    const bob = { id: first.author, name: "Bob", bot: false };
    server.use(
      http.get(COMMENTS, () =>
        HttpResponse.json({
          comments: [
            {
              ...first,
              editedAt: AT,
              deleted: true,
              resolved: { by: bob, at: AT },
              unreached: ["grn:root/iam/user/eve"],
            },
          ],
          threads: [],
        }),
      ),
    );

    const list = await commentMethods({ org: "acme" }).listComments("p1");

    expect(list.comments[0]).toMatchObject({
      editedAt: Date.parse(AT),
      deleted: true,
      resolved: { by: bob, at: Date.parse(AT) },
      unreached: ["grn:root/iam/user/eve"],
    });
  });

  it("resolves a conversation and deletes a comment", async () => {
    const asked: unknown[] = [];
    server.use(
      http.patch(`${COMMENTS}/c-1`, async ({ request }) => {
        asked.push(await request.json());
        return HttpResponse.json(first);
      }),
      http.delete(`${COMMENTS}/c-1`, () => {
        asked.push("delete");
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const comments = commentMethods({ org: "acme" });

    await comments.resolveThread("p1", "c-1", true);
    await comments.deleteComment("p1", "c-1");

    expect(asked).toEqual([{ resolved: true }, "delete"]);
  });

  it("is refused with the status and garam's name for why", async () => {
    server.use(
      http.post(COMMENTS, () =>
        problem(412, "failed_precondition", "They changed.", {
          reason: "cowork.quote_changed",
        }),
      ),
    );

    await expect(
      commentMethods({ org: "acme" }).addComment("p1", { body: "x" }),
    ).rejects.toMatchObject({ status: 412, code: "cowork.quote_changed" });
  });

  it("ends where no answer comes", async () => {
    vi.useFakeTimers();
    const call = inTime(new Promise(() => {}));
    const ended = expect(call).rejects.toMatchObject({ status: 0 });

    await vi.advanceTimersByTimeAsync(CALL_WAIT_MS);

    await ended;
  });
});

describe("an open page with conversations", () => {
  function watch(answer: () => Response | Promise<Response>) {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    server.use(http.get(PAGE, answer));
  }

  it("tells the screen of what was said, over the same version", async () => {
    let revision = 1;
    watch(() => HttpResponse.json(page(1, revision)));
    const door = port();
    await door.getPage("p1");
    const seen: unknown[] = [];
    const live = door.openLive("p1", (made) => seen.push(made.commentsState));
    revision = 2;

    await vi.advanceTimersByTimeAsync(LIVE_MS);

    await vi.waitFor(() => expect(seen).toEqual([{ open: 1, revision: 2 }]));
    live.close();
  });

  it("compares with what the screen was told, not with a list read since", async () => {
    let revision = 1;
    watch(() => HttpResponse.json(page(1, revision)));
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/cowork/pages`, () =>
        HttpResponse.json({ pages: [page(1, 2)] }),
      ),
    );
    const door = port();
    await door.getPage("p1");
    const seen: number[] = [];
    const live = door.openLive("p1", (made) =>
      seen.push(made.commentsState!.revision),
    );
    revision = 2;
    await door.listPages(null);

    await vi.advanceTimersByTimeAsync(LIVE_MS);

    await vi.waitFor(() => expect(seen).toEqual([2]));
    live.close();
  });

  it("reads again only once the read before has ended", async () => {
    let reads = 0;
    const held: { read?: Promise<void> } = {};
    let release = () => {};
    watch(async () => {
      reads++;
      await held.read;
      return HttpResponse.json(page(1, 1));
    });
    const door = port();
    await door.getPage("p1");
    held.read = new Promise((resolve) => (release = resolve));
    const live = door.openLive("p1", () => {});

    await vi.advanceTimersByTimeAsync(LIVE_MS);
    await vi.waitFor(() => expect(reads).toBe(2));
    await vi.advanceTimersByTimeAsync(LIVE_MS * 2);
    // The server is given the time to hear a read that should not be.
    await new Promise((resolve) => setTimeout(resolve, 100));

    expect(reads).toBe(2);
    release();
    live.close();
  });
});

describe("a comment sent and not answered", () => {
  const writer = "grn:root/iam/user/ada";
  const kept = {
    id: "c-9",
    author: writer,
    name: "Ada",
    bot: false,
    body: "Yes",
    at: AT,
  };
  const spot = { quote: "alpha", version: 1, at: 0 };

  /** A write that is answered only when the test says, and the list. */
  function slow(before: object[] = []) {
    const comments: object[] = [...before];
    const places = new Map<object, object>();
    const posts = { count: 0 };
    let answer = () => {};
    server.use(
      http.get(COMMENTS, () =>
        HttpResponse.json({
          comments,
          threads: comments.map((first) => ({
            id: (first as { id: string }).id,
            first,
            count: 1,
            lastAt: AT,
            place: places.get(first),
          })),
          version: 1,
          revision: 1,
        }),
      ),
      http.post(COMMENTS, async () => {
        posts.count++;
        await new Promise<void>((done) => (answer = done));
        return HttpResponse.json(kept);
      }),
    );
    const port = commentMethods({ org: "acme" }, writer);
    const send = (place?: typeof spot) =>
      port.addComment("p1", { body: "Yes", place });
    // Sends, and waits out the time a call may take.
    const unanswered = async (place?: typeof spot) => {
      const sent = send(place).catch((error: unknown) => error);
      await vi.waitFor(() => expect(posts.count).toBeGreaterThan(0));
      await vi.advanceTimersByTimeAsync(CALL_WAIT_MS);
      expect(await sent).toMatchObject({ status: 0 });
    };
    // Sends, the conversation holding `made` before the time runs out.
    const sendWhile = async (made: object[], place?: typeof spot) => {
      const sent = send(place).catch((error: unknown) => error);
      await vi.waitFor(() => expect(posts.count).toBe(1));
      comments.push(...made);
      await vi.advanceTimersByTimeAsync(CALL_WAIT_MS);
      return sent;
    };
    return {
      comments,
      places,
      posts,
      send,
      unanswered,
      sendWhile,
      answer: () => answer(),
    };
  }

  const clock = () =>
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });

  it("is not posted again while it is on its way", async () => {
    clock();
    const { posts, unanswered } = slow();

    await unanswered();
    await unanswered();

    expect(posts.count).toBe(1);
  });

  it("is taken as sent once the conversation holds it", async () => {
    clock();
    const { comments, posts, send, unanswered } = slow();
    await unanswered();
    comments.push(kept);

    const again = send();
    await vi.advanceTimersByTimeAsync(CALL_WAIT_MS);

    await expect(again).resolves.toMatchObject({ id: "c-9" });
    expect(posts.count).toBe(1);
  });

  it("is taken as sent where it is there as the time runs out", async () => {
    clock();
    const { sendWhile } = slow();

    expect(await sendWhile([kept])).toMatchObject({ id: "c-9" });
  });

  it("takes the late answer of the first call, once", async () => {
    clock();
    const { posts, send, unanswered, answer } = slow();
    await unanswered();
    answer();

    await expect(send()).resolves.toMatchObject({ id: "c-9" });
    expect(posts.count).toBe(1);

    const next = send();
    await vi.waitFor(() => expect(posts.count).toBe(2));
    answer();
    await expect(next).resolves.toMatchObject({ id: "c-9" });
  });

  it.each([
    ["emptied", () => replyStore.dropReply(`${writer} acme page/p1`)],
    ["changed", () => replyStore.keepReply(`${writer} acme page/p1`, "No")],
  ])("is posted anew once its box was %s", async (_, rewrite) => {
    vi.stubGlobal("localStorage", storage());
    clock();
    const { posts, send, unanswered, answer } = slow();
    await unanswered();
    answer();
    await rewrite();

    const next = send();
    await vi.waitFor(() => expect(posts.count).toBe(2));
    answer();
    await expect(next).resolves.toMatchObject({ id: "c-9" });
    vi.unstubAllGlobals();
  });

  it("is not posted anew while the first is still on its way", async () => {
    vi.stubGlobal("localStorage", storage());
    clock();
    const { posts, unanswered } = slow();
    await unanswered();
    await replyStore.dropReply(`${writer} acme page/p1`);

    await unanswered();

    expect(posts.count).toBe(1);
    vi.unstubAllGlobals();
  });

  it("is forgotten as the person signs out", async () => {
    vi.stubGlobal("localStorage", storage());
    clock();
    const { posts, send, unanswered, answer } = slow();
    await unanswered();
    dropUnsent();

    const next = send();
    await vi.waitFor(() => expect(posts.count).toBe(2));
    answer();
    await expect(next).resolves.toMatchObject({ id: "c-9" });
    vi.unstubAllGlobals();
  });

  it("is not taken for the same words said before", async () => {
    clock();
    const { unanswered } = slow([{ ...kept, id: "c-1" }]);

    await unanswered();
  });

  it("is not taken for another person's same words", async () => {
    clock();
    const { sendWhile } = slow();

    expect(
      await sendWhile([{ ...kept, author: "grn:root/iam/user/bob" }]),
    ).toMatchObject({ status: 0 });
  });

  it("is not taken for one of two", async () => {
    clock();
    const { sendWhile } = slow();

    expect(await sendWhile([kept, { ...kept, id: "c-10" }])).toMatchObject({
      status: 0,
    });
  });

  it.each([
    ["at its place", { quote: "alpha", start: 0 }, { id: "c-9" }],
    ["on the same words elsewhere", { quote: "alpha", start: 9 }, undefined],
    ["on other words", { quote: "beta", start: 0 }, undefined],
    ["on the whole page", undefined, undefined],
  ])("is looked for %s", async (_, at, taken) => {
    clock();
    const { places, sendWhile } = slow();
    const made = { ...kept };
    if (at) places.set(made, at);

    expect(await sendWhile([made], spot)).toMatchObject(taken ?? { status: 0 });
  });
});

/** A browser's storage, which a test in Node has none of. */
function storage() {
  return {
    length: 0,
    key: () => null,
    getItem: () => null,
    setItem: () => {},
    removeItem: () => {},
  };
}
