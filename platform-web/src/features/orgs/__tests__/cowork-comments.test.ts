import { HttpResponse, http } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import { commentMethods } from "@/features/orgs/api/cowork-comments";
import { createCoworkPort, LIVE_MS } from "@/features/orgs/api/cowork-port";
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

afterEach(() => vi.useRealTimers());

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
