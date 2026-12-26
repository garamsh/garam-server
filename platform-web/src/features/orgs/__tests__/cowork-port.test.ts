import { HttpResponse, http } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import {
  CoworkError,
  createCoworkPort,
  LIVE_MS,
} from "@/features/orgs/api/cowork-port";
import { createTaskPort } from "@/features/orgs/api/cowork-tasks";
import { restoreCoworkNode } from "@/features/orgs/api/cowork-writes";
import { en } from "@/lib/messages/en";
import { coworkPage } from "@/testing/mocks/cowork";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const BASE = `${API_URL}/v1/orgs/acme/cowork`;
const PAGE = `${BASE}/pages/p1`;
const ALICE = "grn:root/iam/user/alice";
const AT = "2026-12-20T09:00:00Z";

const port = () => createCoworkPort("acme", { timeZone: "Asia/Seoul" });

const page = (over: Parameters<typeof coworkPage>[0] | object = {}) =>
  coworkPage({ id: "p1", title: "Plan", body: "alpha", ...over });

/** What each request to the server carried. */
type Sent = { method: string; path: string; body: unknown };

/** Answers one route and keeps what it was sent. */
function route(
  method: "get" | "post" | "put" | "patch" | "delete",
  url: string,
  answer: () => Response,
) {
  const sent: Sent[] = [];
  server.use(
    http[method](url, async ({ request }) => {
      const text = await request.text();
      sent.push({
        method: request.method,
        path: new URL(request.url).pathname,
        body: text === "" ? undefined : JSON.parse(text),
      });
      return answer();
    }),
  );
  return sent;
}

const versionOf = (version: number, at: string, body: string) => ({
  version,
  kind: "edit",
  title: "Plan",
  body,
  properties: {},
  editor: ALICE,
  authors: [ALICE],
  at,
});

/** Two kept versions of p1, the newest first as garam lists them. */
function history() {
  const old = versionOf(1, "2026-12-19T09:00:00Z", "alpha");
  const latest = versionOf(2, AT, "alpha\nbeta");
  server.use(
    http.get(`${PAGE}/versions`, () =>
      HttpResponse.json({ versions: [latest, old] }),
    ),
    http.get(`${PAGE}/versions/:version`, ({ params }) =>
      HttpResponse.json(params.version === "1" ? old : latest),
    ),
  );
}

const unavailable = () => problem(501, "cowork.unavailable", "Not built yet.");

/** The error a call threw, or a failure of the test where it did not. */
async function refused(run: Promise<unknown>) {
  const error = await run.then(
    () => {
      throw new Error("the call was answered");
    },
    (thrown: unknown) => thrown,
  );
  expect(error).toBeInstanceOf(CoworkError);
  return error as CoworkError;
}

afterEach(() => vi.useRealTimers());

describe("writing a page", () => {
  it("sends the lines as markdown over the version read", async () => {
    server.use(http.get(PAGE, () => HttpResponse.json(page({ version: 4 }))));
    const sent = route("patch", PAGE, () =>
      HttpResponse.json(page({ version: 5, body: "alpha!" })),
    );
    const door = port();
    const read = await door.getPage("p1");

    const written = await door.changePage(
      "p1",
      { blocks: [{ ...read.blocks[0]!, text: "alpha!" }] },
      read.version,
    );

    expect(sent.map(({ body }) => body)).toEqual([
      { version: 4, body: "alpha!" },
    ]);
    expect(written.blocks[0]!.id).toBe(read.blocks[0]!.id);
  });

  it("keeps a space typed after the title on the screen and sends no write of it", async () => {
    server.use(http.get(PAGE, () => HttpResponse.json(page())));
    let title = "";
    const sent = route("patch", PAGE, () =>
      HttpResponse.json(page({ version: 2, title })),
    );
    const door = port();
    const read = await door.getPage("p1");

    const spaced = await door.changePage("p1", { title: "Plan " }, 1);
    expect(sent).toEqual([]);
    expect(spaced).toMatchObject({ title: "Plan ", version: read.version });
    expect((await door.getPage("p1")).title).toBe("Plan ");

    title = "Plan two";
    const worded = await door.changePage("p1", { title: "Plan two " }, 1);
    expect(sent.map(({ body }) => body)).toEqual([
      { version: 1, title: "Plan two " },
    ]);
    expect(worded).toMatchObject({ title: "Plan two ", version: 2 });
  });

  it("says why a write was refused", async () => {
    server.use(http.get(PAGE, () => HttpResponse.json(page())));
    route("patch", PAGE, () => problem(403, "permission_denied", "no"));

    const error = await refused(port().changePage("p1", { title: "x" }, 1));

    expect(error.status).toBe(403);
  });

  it("writes a value again over the version another write made", async () => {
    let version = 1;
    server.use(
      http.get(PAGE, () => HttpResponse.json(page({ version: version++ }))),
    );
    let tries = 0;
    const sent = route("patch", `${PAGE}/properties`, () =>
      tries++ === 0
        ? problem(409, "conflict", "moved on")
        : HttpResponse.json(page({ version: 3 })),
    );

    await port().setPageValues("p1", {
      when: { start: "2026-12-20T18:00" },
    });

    const when = { start: "2026-12-20T09:00:00Z" };
    expect(sent.map(({ body }) => body)).toEqual([
      { version: 1, properties: { when } },
      { version: 2, properties: { when } },
    ]);
  });

  it("changes what a page says of its children over its version", async () => {
    server.use(http.get(PAGE, () => HttpResponse.json(page({ version: 7 }))));
    const sent = route("put", `${PAGE}/sheet`, () =>
      HttpResponse.json(page({ version: 8 })),
    );

    await port().changeSheet("p1", (sheet) => ({ ...sheet, template: "t1" }));

    expect(sent[0]!.body).toEqual({
      version: 7,
      sheet: { properties: [], views: [], template: "t1" },
    });
  });
});

describe("an open page", () => {
  it("hands on what another wrote, once, until it is closed", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    let version = 1;
    server.use(http.get(PAGE, () => HttpResponse.json(page({ version }))));
    const door = port();
    await door.getPage("p1");
    const seen: number[] = [];
    const live = door.openLive("p1", (made) => seen.push(made.version));
    version = 2;

    vi.advanceTimersByTime(LIVE_MS);
    await vi.waitFor(() => expect(seen).toEqual([2]));
    live.close();
    version = 3;
    vi.advanceTimersByTime(LIVE_MS * 3);

    expect(seen).toEqual([2]);
    expect(vi.getTimerCount()).toBe(0);
  });

  it("is not read while the tab is hidden, and at once when it is shown", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(false);
    let reads = 0;
    let version = 1;
    server.use(
      http.get(PAGE, () => {
        reads += 1;
        return HttpResponse.json(page({ version }));
      }),
    );
    const door = port();
    await door.getPage("p1");
    const seen: number[] = [];
    const live = door.openLive("p1", (made) => seen.push(made.version));
    version = 2;
    const before = reads;
    const shown = () => document.dispatchEvent(new Event("visibilitychange"));

    hidden.mockReturnValue(true);
    shown();
    await vi.advanceTimersByTimeAsync(LIVE_MS * 3);
    expect(reads).toBe(before);

    hidden.mockReturnValue(false);
    shown();
    await vi.waitFor(() => expect(seen).toEqual([2]));
    expect(reads).toBe(before + 1);

    live.close();
    shown();
    await vi.advanceTimersByTimeAsync(LIVE_MS);
    expect(reads).toBe(before + 1);
    hidden.mockRestore();
  });

  it.each([403, 404])(
    "says a page is lost on a %i, forgets it and stops",
    async (status) => {
      vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
      let answered = () => HttpResponse.json(page());
      server.use(http.get(PAGE, () => answered()));
      const door = port();
      await door.getPage("p1");
      const lost: (Error & { status?: number })[] = [];
      door.openLive(
        "p1",
        () => {},
        (error) => lost.push(error),
      );
      answered = () => problem(status, "not_found", "gone");

      vi.advanceTimersByTime(LIVE_MS);
      await vi.waitFor(() => expect(lost).toHaveLength(1));

      expect(lost[0]!.status).toBe(status);
      expect(door.wire("p1")).toBeUndefined();
      expect(vi.getTimerCount()).toBe(0);
    },
  );

  it("keeps a page a read of which only failed", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    let reads = 0;
    let answered = () => HttpResponse.json(page());
    server.use(
      http.get(PAGE, () => {
        reads += 1;
        return answered();
      }),
    );
    const door = port();
    await door.getPage("p1");
    const lost = vi.fn();
    const live = door.openLive("p1", () => {}, lost);
    for (const failed of [
      () => problem(503, "unavailable", "later"),
      () => HttpResponse.error(),
    ]) {
      answered = failed;
      const before = reads;
      await vi.waitFor(() => {
        vi.advanceTimersByTime(LIVE_MS);
        expect(reads).toBeGreaterThan(before);
      });
    }

    expect(lost).not.toHaveBeenCalled();
    expect(door.wire("p1")).toBeDefined();
    live.close();
  });
});

describe("sharing", () => {
  /** p1's sharing with these already held. */
  const held = (
    shares: { recipient: string; pageOnly?: boolean; role: string }[],
  ) =>
    route("get", `${BASE}/nodes/p1/sharing`, () =>
      HttpResponse.json({
        shares: shares.map((s) => ({
          id: s.recipient,
          name: "",
          bot: false,
          by: ALICE,
          at: AT,
          ...s,
        })),
        listedOnly: false,
        recipients: [],
      }),
    );
  const bob = "grn:root/iam/user/bob";
  const cora = "grn:root/iam/user/cora";

  it("sends who a page is shared with as one list, and whether only they reach it", async () => {
    held([]);
    const sent = route("put", `${BASE}/nodes/p1/sharing`, () =>
      HttpResponse.json({}),
    );

    await port().setSharing("p1", [{ who: bob, role: "view" }], true);

    expect(sent[0]!.body).toEqual({
      shares: [{ recipient: bob, role: "view", pageOnly: false }],
      listedOnly: true,
    });
  });

  it("sends the narrowing the screens set with their list", async () => {
    held([]);
    const sent = route("put", `${BASE}/nodes/p1/sharing`, () =>
      HttpResponse.json({}),
    );

    await port().setShares("p1", [], true);

    expect(sent[0]!.body).toEqual({ shares: [], listedOnly: true });
  });

  it("keeps a grant to one page alone, and widens it only to manage", async () => {
    held([
      { recipient: bob, role: "view", pageOnly: true },
      { recipient: cora, role: "edit", pageOnly: true },
    ]);
    const sent = route("put", `${BASE}/nodes/p1/sharing`, () =>
      HttpResponse.json({}),
    );

    await port().setShares("p1", [
      { who: bob, role: "comment" },
      { who: cora, role: "manage" },
    ]);

    expect(sent[0]!.body).toEqual({
      shares: [
        { recipient: bob, role: "comment", pageOnly: true },
        { recipient: cora, role: "manage", pageOnly: false },
      ],
    });
  });

  it("reads who manages a page, and that more were left than were asked about", async () => {
    route("get", `${BASE}/nodes/p1/sharing`, () =>
      HttpResponse.json({
        shares: [],
        listedOnly: false,
        recipients: [],
        managers: [bob],
        managersPartial: true,
      }),
    );

    expect(await port().managers("p1")).toEqual({
      who: [bob],
      partial: true,
    });
  });

  it("reads a page's sharing once for all who ask, until it is written", async () => {
    const read = held([]);
    route("put", `${BASE}/nodes/p1/sharing`, () => HttpResponse.json({}));
    const open = port();

    await Promise.all([open.sharing("p1"), open.listShares("p1")]);
    await open.sharing("p1");
    expect(read).toHaveLength(1);

    await open.setShares("p1", []);
    await open.sharing("p1");
    // One the write reads for itself, and one after it.
    expect(read).toHaveLength(3);
  });

  it("says why a move is refused for want of a manager", async () => {
    route("post", `${BASE}/pages/p1/move`, () =>
      problem(400, "invalid_argument", "no manager", {
        reason: "cowork.no_manager",
      }),
    );

    await expect(port().movePage("p1", "p2")).rejects.toThrow(
      en["cowork.noManagerMove"],
    );
  });

  it.each([
    ["cowork.page_only", "cowork.pageOnly", "post", "/pages/p1/move"],
    ["cowork.page_only", "cowork.pageOnly", "delete", "/pages/p1"],
    ["cowork.page_only", "cowork.pageOnly", "post", "/pages/p1/restore"],
    ["cowork.page_only", "cowork.pageOnly", "post", "/pages"],
    ["cowork.move_gains", "cowork.moveGains", "post", "/pages/p1/move"],
  ] as const)(
    "words the refusal %s as %s for %s %s",
    async (reason, key, method, path) => {
      route(method, `${BASE}${path}`, () =>
        problem(403, "permission_denied", "refused", { reason }),
      );
      const door = port();
      const sent = path.endsWith("/move")
        ? door.movePage("p1", "p2")
        : path.endsWith("/restore")
          ? door.restorePage("p1")
          : method === "delete"
            ? door.trashPage("p1")
            : door.createPage("p1");

      await expect(sent).rejects.toThrow(en[key]);
    },
  );

  it("words the refusal of bringing a page back out of the trash", async () => {
    route("post", `${BASE}/pages/p1/restore`, () =>
      problem(403, "permission_denied", "refused", {
        reason: "cowork.page_only",
      }),
    );
    const fields = new FormData();
    fields.set("org", "acme");
    fields.set("id", "p1");

    const state = await restoreCoworkNode({ status: "idle" }, fields);

    expect(state).toMatchObject({
      status: "error",
      message: en["cowork.pageOnly"],
    });
  });

  it("publishes and takes the link down", async () => {
    const url = `${BASE}/nodes/p1/publication`;
    const put = route("put", url, () => HttpResponse.json({}));
    const taken = route("delete", url, () => HttpResponse.json({}));
    const door = port();

    await door.publish("p1", true);
    await door.publish("p1", false);

    expect([put.length, taken.length]).toEqual([1, 1]);
  });
});

// The five operations garam answers cowork.unavailable until Cowork S5:
// each is sent as the contract says, and the refusal reaches the screen.
describe("listing a page's blocks", () => {
  it("reads them", async () => {
    const answer = { version: 2, blocks: [] };
    server.use(http.get(`${PAGE}/blocks`, () => HttpResponse.json(answer)));

    expect(await port().listBlocks("p1")).toEqual(answer);
  });

  it("passes the refusal on", async () => {
    server.use(http.get(`${PAGE}/blocks`, unavailable));

    expect((await refused(port().listBlocks("p1"))).status).toBe(501);
  });
});

describe("editing a page by its blocks", () => {
  const edit = { version: 2, blocks: [] };

  it("sends the edit", async () => {
    const sent = route("post", `${PAGE}/edits`, () =>
      HttpResponse.json({ outcome: "applied", version: 3 }),
    );

    expect(await port().editPage("p1", edit)).toEqual({
      outcome: "applied",
      version: 3,
    });
    expect(sent[0]!.body).toEqual(edit);
  });

  it("passes the refusal on", async () => {
    route("post", `${PAGE}/edits`, unavailable);

    expect((await refused(port().editPage("p1", edit))).status).toBe(501);
  });
});

describe("reverting a page", () => {
  it("names the version kept at that time, and the pages under it where asked", async () => {
    history();
    server.use(http.get(PAGE, () => HttpResponse.json(page({ version: 3 }))));
    const sent = route("post", `${PAGE}/revert`, () =>
      HttpResponse.json({ pages: [{ page: "p1", outcome: "changed" }] }),
    );

    await port().revertPage("p1", Date.parse(AT), { tree: true });

    expect(sent[0]!.body).toEqual({ version: 2, under: true });
  });

  it("passes the refusal on", async () => {
    history();
    route("post", `${PAGE}/revert`, unavailable);

    const error = await refused(port().revertPage("p1", Date.parse(AT)));

    expect(error.status).toBe(501);
  });
});

describe("taking a principal's changes back", () => {
  it("names who and since which version", async () => {
    history();
    server.use(http.get(PAGE, () => HttpResponse.json(page({ version: 3 }))));
    const sent = route("post", `${PAGE}/take-back`, () =>
      HttpResponse.json({ kept: [] }),
    );

    await port().takeBackChanges("p1", ALICE, Date.parse(AT));

    expect(sent[0]!.body).toEqual({ principal: ALICE, since: 2 });
  });

  it("passes the refusal on", async () => {
    history();
    route("post", `${PAGE}/take-back`, unavailable);

    const error = await refused(
      port().takeBackChanges("p1", ALICE, Date.parse(AT)),
    );

    expect(error.status).toBe(501);
  });
});

describe("a kept version", () => {
  it("is listed newest first, a line keeping its id across versions", async () => {
    history();

    const [latest, old] = await port().listVersions("p1");

    expect(latest!.at).toBe(Date.parse(AT));
    expect(latest!.blocks[0]!.id).toBe(old!.blocks[0]!.id);
  });

  it("is named by its number", async () => {
    history();
    const sent = route("put", `${PAGE}/versions/2/name`, () =>
      HttpResponse.json(versionOf(2, AT, "alpha")),
    );

    await port().nameVersion("p1", Date.parse(AT), "Draft");

    expect(sent[0]!.body).toEqual({ name: "Draft" });
  });

  it("passes the refusal of a name on", async () => {
    history();
    route("put", `${PAGE}/versions/2/name`, unavailable);

    const error = await refused(
      port().nameVersion("p1", Date.parse(AT), "Draft"),
    );

    expect(error.status).toBe(501);
  });
});

describe("duplicating a page", () => {
  const copy = (over: object) => page({ id: "p2", ...over });

  it("carries the page's own definitions and their values", async () => {
    const own = { id: "budget", name: "Budget", kind: "text" };
    const wire = {
      sheet: { properties: [], views: [], ownProperties: [own] },
      properties: { budget: "ten", status: "doing" },
    } as const;
    server.use(http.get(PAGE, () => HttpResponse.json(page(wire))));
    route("post", `${BASE}/pages`, () => HttpResponse.json(copy({})));
    server.use(http.get(`${BASE}/pages/p2`, () => HttpResponse.json(copy({}))));
    const sheets = route("put", `${BASE}/pages/p2/sheet`, () =>
      HttpResponse.json(copy({ version: 2 })),
    );
    const values = route("patch", `${BASE}/pages/p2/properties`, () =>
      HttpResponse.json(copy({ version: 3 })),
    );

    await port().duplicatePage("p1", "Plan copy", []);

    expect(sheets[0]!.body).toMatchObject({
      sheet: { ownProperties: [own] },
    });
    expect(values[0]!.body).toEqual({
      version: 2,
      properties: { budget: "ten" },
    });
  });

  it("keeps a canvas a canvas, with its drawing", async () => {
    const drawn = { kind: "canvas", body: "garam-canvas 1" } as const;
    server.use(http.get(PAGE, () => HttpResponse.json(page(drawn))));
    const sent = route("post", `${BASE}/pages`, () =>
      HttpResponse.json(copy(drawn)),
    );

    await port().duplicatePage("p1", "Plan copy", []);

    expect(sent[0]!.body).toMatchObject({
      kind: "canvas",
      body: "garam-canvas 1",
      title: "Plan copy",
      after: "p1",
    });
  });

  it("makes no page for a file, whose bytes a copy would not hold", async () => {
    const file = {
      kind: "file",
      body: undefined,
      file: { mediaType: "application/pdf", bytes: 5 },
    } as const;
    server.use(http.get(PAGE, () => HttpResponse.json(page(file))));
    const sent = route("post", `${BASE}/pages`, () =>
      HttpResponse.json(copy(file)),
    );

    await expect(port().duplicatePage("p1", "a copy.pdf", [])).rejects.toThrow(
      "not duplicated",
    );
    expect(sent).toEqual([]);
  });
});

describe("a table view garam keeps with no filter", () => {
  it("is read as one that filters and sorts nothing", async () => {
    const view = {
      id: "v",
      name: "All",
      layout: "table",
      filter: null,
      sort: null,
    };
    server.use(
      http.get(PAGE, () =>
        HttpResponse.json({
          ...page(),
          sheet: { properties: [], views: [view] },
        }),
      ),
    );
    const door = port();

    await door.getPage("p1");

    expect(door.wire("p1")!.sheet.views[0]).toMatchObject({
      filter: [],
      sort: [],
    });
  });
});

describe("a calendar", () => {
  const view = {
    id: "v",
    name: "Calendar",
    layout: "calendar",
    filter: [],
    sort: [],
    dateBy: "when",
  };
  const withCalendar = http.get(PAGE, () =>
    HttpResponse.json({
      ...page(),
      sheet: { properties: [], views: [view] },
    }),
  );

  it("asks for the days it shows, whole in the person's zone", async () => {
    server.use(withCalendar);
    const sent = route("post", `${PAGE}/views/v/query`, () =>
      HttpResponse.json({ pages: [] }),
    );

    await port().queryView("p1", "calendar", {
      days: { from: "2027-02-28", to: "2027-04-10" },
    });

    expect(sent[0]!.body).toMatchObject({
      from: "2027-02-27T15:00:00Z",
      to: "2027-04-10T14:59:00Z",
    });
  });
});

describe("what # offers", () => {
  it("is the pages the server finds for the words", async () => {
    server.use(
      http.get(`${BASE}/page-search`, ({ request }) =>
        HttpResponse.json({
          pages:
            new URL(request.url).searchParams.get("q") === "pla"
              ? [page()]
              : [],
        }),
      ),
    );

    expect(await port().findPages!("pla")).toEqual([
      { id: "p1", name: "Plan" },
    ]);
  });
});

describe("a page that is no task", () => {
  it("is handed to the shared screens as not found", async () => {
    route("get", `${PAGE}/task`, () =>
      problem(400, "invalid_request", "no task", { reason: "cowork.task" }),
    );

    await expect(createTaskPort("acme").getTask("p1")).rejects.toMatchObject({
      status: 404,
      code: "cowork.task",
    });
  });
});

describe("reads answered out of order", () => {
  it("keeps the newer version over an older answer that comes later", async () => {
    let release = () => {};
    const held = new Promise<void>((done) => (release = done));
    let asked = () => {};
    const listing = new Promise<void>((done) => (asked = done));
    server.use(
      http.get(`${BASE}/pages`, async () => {
        asked();
        await held;
        return HttpResponse.json({
          pages: [page({ version: 1, title: "Old", body: undefined })],
        });
      }),
    );
    route("get", PAGE, () =>
      HttpResponse.json(page({ version: 2, title: "New" })),
    );
    const cowork = port();

    const list = cowork.listPages(null);
    await listing;
    await cowork.getPage("p1");
    release();

    await expect(list).resolves.toMatchObject([{ title: "New" }]);
    expect(cowork.wire("p1")?.version).toBe(2);
  });

  it("takes the same version with newer comments", async () => {
    let revision = 0;
    route("get", PAGE, () =>
      HttpResponse.json(
        page({
          version: 2,
          commentsState: { revision: ++revision, open: revision },
        }),
      ),
    );
    const cowork = port();

    await cowork.getPage("p1");
    await cowork.getPage("p1");

    expect(cowork.wire("p1")?.commentsState?.revision).toBe(2);
  });
});

describe("a folder", () => {
  const list = {
    id: "list",
    name: "List",
    layout: "list",
    filter: [],
    sort: [],
  };
  const marked = {
    ...page(),
    sheet: { properties: [], views: [list], folder: true },
  };

  it("is made at the top, after the page named", async () => {
    const sent = route("post", `${BASE}/pages`, () =>
      HttpResponse.json(marked),
    );

    const made = await port().createPage(null, "p0", { folder: true });

    expect(sent[0]!.body).toEqual({ after: "p0", folder: true });
    expect(made.folder).toBe(true);
  });

  it("is refused where the server answers a sheet without the mark", async () => {
    route("post", `${BASE}/pages`, () => HttpResponse.json(page()));

    await expect(
      port().createPage(null, undefined, { folder: true }),
    ).rejects.toMatchObject({ code: "cowork.folder_unknown" });
  });

  it("is marked on the sheet the page has", async () => {
    route("get", PAGE, () =>
      HttpResponse.json({
        ...page({ version: 3 }),
        sheet: { properties: [], views: [list] },
      }),
    );
    const sent = route("put", `${PAGE}/sheet`, () =>
      HttpResponse.json({ ...marked, version: 4 }),
    );

    const made = await port().setFolder!("p1", true);

    expect(sent[0]!.body).toMatchObject({
      version: 3,
      sheet: { folder: true, views: [{ id: "list" }] },
    });
    expect(made.folder).toBe(true);
  });

  it("is unmarked without the old name the server answered", async () => {
    // A write that says both names and differs is refused (ADR-0439).
    route("get", PAGE, () =>
      HttpResponse.json({
        ...page({ version: 3 }),
        sheet: { properties: [], views: [list], folder: true, drawer: true },
      }),
    );
    const sent = route("put", `${PAGE}/sheet`, () =>
      HttpResponse.json(page({ version: 4 })),
    );

    await port().setFolder!("p1", false);

    const { sheet } = sent[0]!.body as { sheet: Record<string, unknown> };
    expect(sheet.folder).toBe(false);
    expect(sheet).not.toHaveProperty("drawer");
  });

  it("reads one answer of its list and names the next", async () => {
    route("get", PAGE, () => HttpResponse.json(marked));
    const sent = route("post", `${PAGE}/views/list/query`, () =>
      HttpResponse.json({ pages: [], nextPageToken: "more" }),
    );
    const cowork = port();

    const first = await cowork.queryView("p1", "list", {
      sort: { by: "order" },
    });
    await cowork.queryView("p1", "list", {
      sort: { by: "size", desc: true },
      after: first.next,
    });

    expect(sent).toHaveLength(2);
    expect(first.next).toBe("more");
    expect(sent[0]!.body).not.toHaveProperty("sort");
    expect(sent[1]!.body).toMatchObject({
      sort: [{ property: ".size", direction: "descending" }],
      pageToken: "more",
    });
  });

  it("reads one answer of the pages under one with no view of the layout", async () => {
    route("get", PAGE, () => HttpResponse.json(page()));
    const asked: string[] = [];
    server.use(
      http.get(`${BASE}/pages`, ({ request }) => {
        asked.push(new URL(request.url).search);
        return HttpResponse.json({ pages: [], nextPageToken: "more" });
      }),
    );
    const cowork = port();

    const first = await cowork.queryView("p1", "list");
    await cowork.queryView("p1", "list", { after: first.next });

    expect(asked).toEqual(["?parent=p1", "?parent=p1&pageToken=more"]);
  });
});

describe("the order of a table", () => {
  const byStatus = {
    id: "list",
    name: "List",
    layout: "list",
    filter: [{ property: "status", op: "equals", value: "done" }],
    sort: [],
  };
  const answers = () => {
    route("get", PAGE, () =>
      HttpResponse.json({
        ...page(),
        sheet: { properties: [], views: [byStatus] },
      }),
    );
    return route("post", `${PAGE}/views/list/query`, () =>
      HttpResponse.json({ pages: [] }),
    );
  };

  it("takes off the filter of a view it borrows", async () => {
    const sent = answers();

    await port().queryView("p1", "table", { sort: { by: "title" } });

    expect(sent[0]!.body).toMatchObject({ filter: [] });
  });

  it("leaves the filter of the view of its own layout", async () => {
    const sent = answers();

    await port().queryView("p1", "list", { sort: { by: "title" } });

    expect(sent[0]!.body).not.toHaveProperty("filter");
  });
});
