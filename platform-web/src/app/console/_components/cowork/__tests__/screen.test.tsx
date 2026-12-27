import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { dropPorts } from "@/app/console/_components/cowork/ports";
import { CoworkScreen } from "@/app/console/_components/cowork/screen";
import { askTitle } from "@/app/console/_components/cowork/new-page";
import { Toasts } from "@/app/console/_components/cowork/toasts";
import type { WirePage } from "@/features/orgs/actions";
import type { CoworkSharing } from "@/features/orgs";
import { coworkEn as en } from "@/lib/messages/cowork.en";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { answerCowork, coworkPage } from "@/testing/mocks/cowork";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";

const pushed = vi.hoisted(() => vi.fn());
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", async () => ({
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
  useRouter: () => ({ refresh: () => {}, push: pushed }),
  usePathname: () => "/console/orgs/acme/cowork/p-new",
}));

const BASE = `${API_URL}/v1/orgs/acme/cowork`;
const BOB = "grn:root/iam/user/bob";

const unsorted = { filter: [], sort: [] };
/** The sheet the server answers for a page nobody wrote one for. */
const untouched = {
  properties: [],
  views: [
    { id: "table", name: "table", layout: "table", ...unsorted },
    {
      id: "board",
      name: "board",
      layout: "board",
      groupBy: "status",
      ...unsorted,
    },
    {
      id: "calendar",
      name: "calendar",
      layout: "calendar",
      dateBy: "when",
      ...unsorted,
    },
  ],
} satisfies ReturnType<typeof coworkPage>["sheet"];
const page = (over: Parameters<typeof coworkPage>[0]) =>
  coworkPage({ body: "", sheet: untouched, ...over });

const TOP = page({ id: "p-top", title: "Plans" });

/** The tree as the server sends it, where not already read whole. */
let late: { tree: Promise<WirePage[] | null>; near: WirePage[] } | undefined;
afterEach(() => (late = undefined));

/** Draws the page `open` opened again, as the server does in a zone. */
let redraw: (timeZone: string) => void;

function open(
  id: string,
  pages: ReturnType<typeof coworkPage>[],
  // Pages the server holds that its tree leaves out.
  beside: ReturnType<typeof coworkPage>[] = [],
  // How the server answers a list, where not with the pages inside.
  query?: (asked: {
    pageToken?: string;
    sort?: unknown;
  }) => Response | Promise<Response>,
  // Who the page is shared with, as the server drew it.
  sharing: CoworkSharing | null = null,
  mayWrite = true,
) {
  answerCowork([...pages, ...beside]);
  server.use(
    http.post(
      `${BASE}/pages/:id/views/:view/query`,
      async ({ params, request }) => {
        if (query) return query((await request.json()) as never);
        return HttpResponse.json({
          pages: [...pages, ...beside].filter((p) => p.parent === params.id),
        });
      },
    ),
  );
  const wires = pages as unknown as WirePage[];
  const drawn = (timeZone: string) => (
    <LocaleProvider locale="en">
      <CoworkScreen
        org="acme"
        page={wires.find((w) => w.id === id)!}
        tree={late?.tree ?? wires}
        near={late?.near}
        people={[{ id: BOB, name: "Bob", bot: false, you: true, owner: false }]}
        teams={[]}
        timeZone={timeZone}
        mayWrite={mayWrite}
        commentsServed={false}
        sharing={sharing}
        messages={null}
        backlinks={[]}
        pinned={false}
        tasks={false}
      />
      <Toasts />
    </LocaleProvider>
  );
  const { rerender } = render(drawn("UTC"));
  redraw = (timeZone) => rerender(drawn(timeZone));
  return screen.findByRole("textbox", { name: en["cowork.w.title"] });
}

const tab = () =>
  screen.queryByRole("tab", { name: en["cowork.w.view.table"] });
const names = () =>
  screen.queryAllByRole("term").map((term) => term.textContent);

// A port outlives its route, and would carry one test's pages into the next.
afterEach(() => dropPorts());

beforeEach(() => {
  localStorage.clear();
  // jsdom lays nothing out, so a range has no box of its own.
  Range.prototype.getClientRects = () => [] as unknown as DOMRectList;
  Range.prototype.getBoundingClientRect = () => new DOMRect(0, 0, 0, 0);
});

describe("a page drawn again in the browser's time zone", () => {
  it("stays open as it was, with what was being written on it", async () => {
    await open("p-top", [
      page({ id: "p-top", title: "Plans", body: "Ship it" }),
    ]);
    const line = screen.getByRole("textbox", { name: en["cowork.w.block.p"] });
    // The read behind the page as it was drawn is over first.
    await new Promise((done) => setTimeout(done, 200));
    let read = 0;
    server.use(
      http.get(`${BASE}/pages/p-top`, () => {
        read += 1;
        return HttpResponse.json(TOP);
      }),
    );

    redraw("Asia/Seoul");
    await new Promise((done) => setTimeout(done, 200));

    expect(read).toBe(0);
    expect(line).toBeInTheDocument();
  });
});

describe("the address of a page", () => {
  const address = () => new URLSearchParams(window.location.search);
  const openList = () =>
    open("p-top", [TOP, page({ id: "p-in", title: "One", parent: "p-top" })]);
  const view = (name: "table" | "board") =>
    screen.findByRole("tab", { name: en[`cowork.w.view.${name}`] });

  it("names the view picked, and back shows the one before", async () => {
    await openList();
    const user = userEvent.setup();

    await user.click(await view("table"));
    await user.click(await view("board"));
    expect(address().get("view")).toBe("board");

    window.history.back();
    await waitFor(async () =>
      expect(await view("table")).toHaveAttribute("aria-selected", "true"),
    );
  });

  it("opens at the view it names, and at the page's own where unknown", async () => {
    window.history.replaceState(null, "", "/?view=board");
    await openList();

    expect(await view("board")).toHaveAttribute("aria-selected", "true");

    window.history.replaceState(null, "", "/?view=nonsense");
    await waitFor(async () =>
      expect(await view("table")).toHaveAttribute("aria-selected", "true"),
    );
  });

  it("names the history while it is open", async () => {
    await openList();
    const user = userEvent.setup();

    await user.click(screen.getByRole("button", { name: en["cowork.w.more"] }));
    await user.click(
      await screen.findByRole("menuitem", {
        name: new RegExp(en["cowork.w.history"]),
      }),
    );
    expect(address().has("history")).toBe(true);
    expect(await screen.findByRole("dialog")).toBeInTheDocument();

    window.history.back();
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(address().has("history")).toBe(false);
  });
});

describe("the ⋯ of a page", () => {
  it("keeps a favorite as the person's own", async () => {
    const kept: unknown[] = [];
    let read = false;
    server.use(
      http.get(`${API_URL}/v1/me/preferences`, () => {
        read = true;
        return HttpResponse.json({
          cowork: { acme: { favorites: ["p-other"] } },
        });
      }),
      http.patch(`${API_URL}/v1/me/preferences`, async ({ request }) => {
        kept.push(await request.json());
        return HttpResponse.json({});
      }),
    );
    await open("p-top", [TOP]);
    await vi.waitFor(() => expect(read).toBe(true));
    await new Promise((done) => setTimeout(done, 100));
    const user = userEvent.setup();

    await user.click(screen.getByRole("button", { name: en["cowork.w.more"] }));
    await user.click(
      screen.getByRole("menuitem", {
        name: new RegExp(`^${en["cowork.pin"]}`),
      }),
    );

    await vi.waitFor(() =>
      expect(kept).toEqual([
        { cowork: { acme: { favorites: ["p-other", "p-top"] } } },
      ]),
    );
  });

  it("takes the focus to the title where it was asked for", async () => {
    askTitle("p-top");
    const title = await open("p-top", [TOP]);

    await vi.waitFor(() => expect(title).toHaveFocus());
  });

  const menu = async (user: ReturnType<typeof userEvent.setup>) =>
    user.click(screen.getByRole("button", { name: en["cowork.w.more"] }));

  const item = (word: string) =>
    screen.queryByRole("menuitem", { name: new RegExp(`^${word}`) });

  it("holds the favourite, and leaves the export to the Share dialog", async () => {
    await open("p-top", [TOP]);
    const user = userEvent.setup();
    expect(screen.queryByRole("button", { name: en["cowork.pin"] })).toBeNull();

    await menu(user);
    expect(item(en["cowork.pin"])).toBeVisible();
    expect(item(en["cowork.export"])).toBeNull();
    expect(item(en["cowork.w.asMarkdown"])).toBeNull();
    expect(item(en["cowork.w.duplicate"])).toBeNull();
    await user.keyboard("{Escape}");
    await user.click(
      screen.getByRole("button", { name: en["cowork.w.share"] }),
    );
    expect(
      screen.getByRole("button", { name: en["cowork.w.asMarkdown"] }),
    ).toBeVisible();
    await user.click(screen.getByRole("button", { name: en["cowork.export"] }));

    expect(
      await screen.findByRole("link", { name: en["cowork.export.markdown"] }),
    ).toHaveAttribute(
      "href",
      "/console/orgs/acme/cowork/p-top/export?format=markdown",
    );
  });

  it("saves what was just typed before the page is exported", async () => {
    const title = await open("p-top", [TOP]);
    const user = userEvent.setup();
    const written = vi.fn();
    server.use(
      http.patch(`${BASE}/pages/p-top`, async ({ request }) => {
        written(await request.json());
        return HttpResponse.json(page({ id: "p-top", title: "Retro" }));
      }),
    );
    await user.click(
      screen.getByRole("button", { name: en["cowork.w.share"] }),
    );
    await user.click(screen.getByRole("button", { name: en["cowork.export"] }));
    const link = await screen.findByRole("link", {
      name: en["cowork.export.markdown"],
    });
    const downloaded = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => {});
    title.textContent = "Retro";
    fireEvent.input(title);
    expect(written).not.toHaveBeenCalled();
    fireEvent.click(link);

    await waitFor(() => expect(downloaded).toHaveBeenCalled());
    expect(written.mock.invocationCallOrder[0]).toBeLessThan(
      downloaded.mock.invocationCallOrder[0]!,
    );
    downloaded.mockRestore();
  });

  it("keeps the wide view in this browser and writes nothing to the page", async () => {
    await open("p-top", [TOP]);
    const user = userEvent.setup();
    let written = 0;
    server.use(
      http.patch(`${BASE}/pages/p-top`, () => {
        written += 1;
        return HttpResponse.json(TOP);
      }),
    );
    const wide = () =>
      screen.getByRole("menuitemcheckbox", {
        name: new RegExp(`^${en["cowork.w.wide"]}`),
      });

    await menu(user);
    expect(wide()).not.toBeChecked();
    await user.click(wide());

    expect(localStorage.getItem(`garam-cowork-wide:${BOB}:acme:p-top`)).toBe(
      "1",
    );
    cleanup();
    dropPorts();
    await open("p-top", [TOP]);
    await menu(user);
    expect(wide()).toBeChecked();
    expect(written).toBe(0);
  });
});

describe("a page with nothing inside", () => {
  it("shows no view and no table for the sheet the server answers it with", async () => {
    await open("p-top", [TOP]);

    expect(tab()).toBeNull();
    expect(screen.queryByRole("columnheader")).toBeNull();
    expect(
      screen.queryByRole("button", {
        name: new RegExp(en["cowork.w.addProperty"]),
      }),
    ).toBeNull();
  });

  it("shows the view once a page is inside it", async () => {
    await open("p-top", [
      TOP,
      page({ id: "p-in", title: "In", parent: "p-top" }),
    ]);

    await waitFor(() => expect(tab()).toBeInTheDocument());
  });

  it("keeps a table put on it from the / menu, under an ID of its own", async () => {
    const sheets: { views: { id: string; layout: string }[] }[] = [];
    await open("p-top", [TOP]);
    server.use(
      http.put(`${BASE}/pages/p-top/sheet`, async ({ request }) => {
        const { sheet } = (await request.json()) as { sheet: never };
        sheets.push(sheet);
        return HttpResponse.json({ ...TOP, sheet, version: 2 });
      }),
    );
    const user = userEvent.setup();
    const line = screen.getByRole("textbox", {
      name: en["cowork.w.block.p"],
    });
    await user.click(line);
    line.textContent = "/";
    const range = document.createRange();
    range.setStart(line.firstChild!, 1);
    getSelection()!.removeAllRanges();
    getSelection()!.addRange(range);
    line.dispatchEvent(new InputEvent("input", { bubbles: true }));
    await user.click(
      await screen.findByText(en["cowork.w.view.table"], { exact: true }),
    );

    await waitFor(() => expect(sheets).toHaveLength(1));
    expect(sheets[0].views.map((v) => v.layout)).toEqual([
      "table",
      "board",
      "calendar",
    ]);
    expect(sheets[0].views[0].id).not.toBe("table");
    expect(tab()).toBeInTheDocument();
  });
});

describe("a page's properties", () => {
  const CHILD = { id: "p-in", title: "In", parent: "p-top" };

  it("gives a page at the top one of its own, where the server keeps them", async () => {
    const sheets: { ownProperties: { name: string }[] }[] = [];
    const top = page({
      id: "p-top",
      title: "Top",
      sheet: { properties: [], views: [], ownProperties: [] },
    });
    await open("p-top", [top]);
    server.use(
      http.put(`${BASE}/pages/p-top/sheet`, async ({ request }) => {
        const { sheet } = (await request.json()) as { sheet: never };
        sheets.push(sheet);
        return HttpResponse.json({ ...top, sheet, version: 2 });
      }),
    );
    const user = userEvent.setup();
    await user.click(
      screen.getByRole("button", {
        name: new RegExp(en["cowork.w.addProperty"]),
      }),
    );
    // Nothing is above it to take up, so the button asks the name.
    await screen.findByRole("textbox", { name: en["cowork.w.propertyName"] });
    await user.keyboard("Budget{Enter}");

    await waitFor(() => expect(sheets).toHaveLength(1));
    expect(sheets[0]!.ownProperties.map((p) => p.name)).toEqual(["Budget"]);
    await waitFor(() => expect(names()).toEqual(["Budget"]));
  });

  it("renames and removes a property of the page's own", async () => {
    const sheets: { ownProperties: { name: string }[] }[] = [];
    let held = page({
      id: "p-top",
      title: "Top",
      sheet: {
        properties: [],
        views: [],
        ownProperties: [{ id: "budget", name: "Budget", kind: "text" }],
      },
      properties: { budget: "ten" },
    });
    await open("p-top", [held]);
    server.use(
      http.put(`${BASE}/pages/p-top/sheet`, async ({ request }) => {
        const { sheet } = (await request.json()) as { sheet: never };
        sheets.push(sheet);
        held = { ...held, sheet, version: held.version + 1 };
        return HttpResponse.json(held);
      }),
      http.get(`${BASE}/pages/p-top`, () => HttpResponse.json(held)),
    );
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Budget" }));
    await user.click(
      screen.getByRole("menuitem", { name: en["cowork.w.rename"] }),
    );
    const input = screen.getByRole("textbox", { name: en["cowork.w.rename"] });
    await user.clear(input);
    await user.keyboard("Cost{Enter}");
    await waitFor(() => expect(names()).toEqual(["Cost"]));

    await user.click(screen.getByRole("button", { name: "Cost" }));
    await user.click(
      screen.getByRole("menuitem", { name: en["cowork.w.removeProp"] }),
    );
    await waitFor(() => expect(sheets).toHaveLength(2));
    expect(sheets.map((s) => s.ownProperties.map((p) => p.name))).toEqual([
      ["Cost"],
      [],
    ]);
  });

  it("lists none without a value, and offers them to add", async () => {
    await open("p-in", [TOP, page(CHILD)]);

    expect(names()).toEqual([]);
    await userEvent.click(
      screen.getByRole("button", {
        name: new RegExp(en["cowork.w.addProperty"]),
      }),
    );
    expect(
      screen.getAllByRole("menuitem").map((item) => item.textContent),
    ).toEqual([
      en["cowork.prop.status"],
      en["cowork.prop.assignee"],
      en["cowork.prop.due"],
      en["cowork.prop.when"],
      en["cowork.w.newProperty"],
    ]);
  });

  it("lists the status and the assignee of a task", async () => {
    await open("p-in", [
      TOP,
      page({ ...CHILD, properties: { status: "doing", assignee: BOB } }),
    ]);

    expect(names()).toEqual([
      en["cowork.prop.status"],
      en["cowork.prop.assignee"],
    ]);
  });
});

describe("an empty page started from a built-in template", () => {
  /** An empty page whose writes are kept, one version a write. */
  async function empty(id: string) {
    let kept = page({ id, title: "" });
    await open(id, [kept]);
    const stale = vi.fn();
    const read = vi.fn();
    const written = vi.fn();
    // Another writer adds a view as the next title or body is kept.
    let theirs = false;
    let release = () => {};
    const held = new Promise<void>((done) => (release = done));
    const sheetAsked = vi.fn();
    const keep = (version: number, over: object) => {
      if (version !== kept.version) {
        stale();
        return problem(409, "conflict", "stale");
      }
      kept = { ...kept, ...over, version: kept.version + 1 };
      return HttpResponse.json(kept);
    };
    server.use(
      http.get(`${BASE}/pages/${id}`, () => {
        read();
        return HttpResponse.json(kept);
      }),
      http.patch(`${BASE}/pages/${id}`, async ({ request }) => {
        const { version, title, body } = (await request.json()) as Partial<
          typeof kept
        > & { version: number };
        const answer = keep(version, {
          ...(title !== undefined && title !== null && { title }),
          ...(body !== undefined && body !== null && { body }),
        });
        if (!theirs) return answer;
        theirs = false;
        const [first] = kept.sheet.views;
        kept = {
          ...kept,
          sheet: {
            ...kept.sheet,
            views: [...kept.sheet.views, { ...first!, id: "theirs" }],
          },
          version: kept.version + 1,
        };
        return HttpResponse.json(kept);
      }),
      http.put(`${BASE}/pages/${id}/sheet`, async ({ request }) => {
        const { version, sheet } = (await request.json()) as {
          version: number;
          sheet: (typeof kept)["sheet"];
        };
        sheetAsked();
        written();
        await held;
        return keep(version, { sheet });
      }),
    );
    const user = userEvent.setup();
    await user.click(
      screen.getByRole("button", { name: en["cowork.w.template.project"] }),
    );
    await waitFor(() => expect(sheetAsked).toHaveBeenCalled());
    return {
      user,
      release: () => release(),
      stale,
      read,
      written,
      addTheirs: () => (theirs = true),
      kept: () => kept,
    };
  }
  const goals = () => screen.queryByText(en["cowork.w.template.project.goals"]);

  it("takes the lines and the board first, and Ctrl+Z takes both back", async () => {
    const at = await empty("p-first");
    at.release();
    await waitFor(() => expect(tab()).toBeInTheDocument());
    await waitFor(() => expect(goals()).toBeInTheDocument());
    expect(at.kept().sheet.views[0]).toMatchObject({ layout: "board" });

    (document.activeElement as HTMLElement | null)?.blur();
    await at.user.keyboard("{Control>}z{/Control}");
    await waitFor(() => expect(tab()).toBeNull());
    expect(goals()).toBeNull();
  });

  it("sends what is typed while the table is written after it", async () => {
    const at = await empty("p-typed");
    const title = screen.getByRole("textbox", { name: en["cowork.w.title"] });
    title.textContent = "Mine";
    fireEvent.input(title);
    at.release();

    await waitFor(() => expect(at.kept().body).toContain("## Goals"));
    expect(at.kept().title).toBe("Mine");
    expect(at.stale).not.toHaveBeenCalled();
  });

  it("leaves a view another wrote as Ctrl+Z was taking the table back", async () => {
    const at = await empty("p-theirs");
    at.release();
    await waitFor(() => expect(goals()).toBeInTheDocument());
    await waitFor(() => expect(tab()).toBeInTheDocument());

    at.addTheirs();
    at.read.mockClear();
    at.written.mockClear();
    (document.activeElement as HTMLElement | null)?.blur();
    await at.user.keyboard("{Control>}z{/Control}");
    await waitFor(() => expect(at.read).toHaveBeenCalled());
    await new Promise((done) => setTimeout(done, 100));

    expect(at.written).not.toHaveBeenCalled();
    expect(at.kept().sheet.views.map((v) => v.id)).toContain("theirs");
  });

  it("writes the lines after the table on a page left meanwhile", async () => {
    const at = await empty("p-left");
    cleanup();
    at.release();

    await waitFor(() => expect(at.kept().body).toContain("## Goals"));
    expect(at.kept().title).toBe(en["cowork.w.template.project"]);
    expect(at.stale).not.toHaveBeenCalled();
  });
});

describe("saving a page as a template", () => {
  const save = () =>
    screen.queryByRole("menuitem", {
      name: new RegExp(en["cowork.w.saveTemplate"]),
    });

  /** Opens a page with words of its own under another, and its ⋯ menu. */
  async function menu(
    over: {
      trashedAt?: string;
      reserved?: "skills";
      mayWrite?: boolean;
    } = {},
  ) {
    const { mayWrite = true, ...given } = over;
    const parent = page({
      id: "p-top",
      title: "Plans",
      sheet: { ...untouched, template: "Old lines" },
    });
    const child = page({
      id: "p-child",
      title: "March",
      parent: "p-top",
      body: "Agenda",
      ...given,
    });
    await open("p-child", [parent, child], [], undefined, undefined, mayWrite);
    const made = vi.fn();
    const written = vi.fn();
    server.use(
      http.post(`${BASE}/pages`, async ({ request }) => {
        made(await request.json());
        return HttpResponse.json(page({ id: "p-saved", title: "March" }));
      }),
      http.put(`${BASE}/pages/:id/sheet`, () => {
        written();
        return HttpResponse.json(parent);
      }),
    );
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: en["cowork.w.more"] }));
    await screen.findByRole("menuitem", {
      name: new RegExp(en["cowork.w.history"]),
    });
    return { user, made, written };
  }

  it("makes a template of the page, and writes over none", async () => {
    const at = await menu();
    await at.user.click(save()!);
    expect(
      await screen.findByText(en["cowork.template.saved"]),
    ).toBeInTheDocument();
    expect(at.made).toHaveBeenCalledWith({ templateOf: "p-child" });
    expect(at.written).not.toHaveBeenCalled();
  });

  it.each([
    ["in the trash", { trashedAt: "2026-01-03T00:00:00Z" }],
    ["the server keeps for itself", { reserved: "skills" as const }],
    ["where no top page may be made", { mayWrite: false }],
  ])("is not offered on a page %s", async (_, over) => {
    await menu(over);
    expect(save()).toBeNull();
  });
});

describe("an empty page and the saved templates", () => {
  const MINE = coworkPage({
    id: "p-mine",
    title: "Standup",
    body: "## Yesterday",
    sheet: { ...untouched, asTemplate: true },
  });
  const card = () => screen.findByRole("button", { name: "Standup" });
  const SHARE = {
    id: "s-1",
    recipient: BOB,
    name: "Bob",
    bot: false,
    role: "view" as const,
    by: BOB,
    at: "2026-01-02T03:04:05Z",
  };
  const about = () =>
    within(screen.getByRole("region", { name: en["cowork.w.ownTemplates"] }))
      .getByRole("button", { name: "Standup" })
      .getAttribute("aria-describedby");

  const sharing = {
    shares: [],
    recipients: [],
    listedOnly: false,
  } satisfies CoworkSharing;

  async function blank(
    over: {
      title?: string;
      sheet?: ReturnType<typeof coworkPage>["sheet"];
      shares?: CoworkSharing["shares"];
      inside?: boolean;
      templates?: () => Response;
      trash?: () => Response;
    } = {},
  ) {
    pushed.mockClear();
    const empty = page({
      id: "p-new",
      title: over.title ?? "",
      ...(over.sheet && { sheet: over.sheet }),
    });
    const made = vi.fn();
    const trashed = vi.fn();
    server.use(
      http.get(
        `${BASE}/templates`,
        over.templates ??
          (() => HttpResponse.json({ pages: [{ ...MINE, body: undefined }] })),
      ),
    );
    await open("p-new", [empty], [MINE], undefined, sharing);
    server.use(
      http.get(`${BASE}/nodes/:id/sharing`, () =>
        HttpResponse.json({
          shares: over.shares ?? [],
          recipients: [],
          listedOnly: false,
        }),
      ),
      http.post(`${BASE}/pages`, async ({ request }) => {
        made(await request.json());
        return HttpResponse.json(page({ id: "p-made", title: "Standup" }));
      }),
      http.delete(`${BASE}/pages/p-new`, () => {
        trashed();
        return over.trash?.() ?? HttpResponse.json(empty);
      }),
    );
    return { made, trashed, user: userEvent.setup() };
  }
  it("draws a saved template's card, saying who uses it", async () => {
    await blank();
    expect(await card()).toBeInTheDocument();
    expect(document.getElementById(about()!)).toHaveTextContent(
      en["cowork.templateMine"],
    );
  });

  it("says a list it could not read", async () => {
    await blank({ templates: () => problem(500, "internal", "broken") });
    expect(
      await screen.findByText(/The saved templates could not be read/),
    ).toBeInTheDocument();
  });

  it("offers no saved template on a template", async () => {
    const asked = vi.fn();
    await blank({
      sheet: { ...untouched, asTemplate: true },
      templates: () => {
        asked();
        return HttpResponse.json({ pages: [] });
      },
    });
    await screen.findByRole("region", {
      name: en["cowork.w.builtinTemplates"],
    });
    expect(asked).not.toHaveBeenCalled();
    expect(
      screen.queryByRole("button", { name: en["cowork.w.newTemplate"] }),
    ).toBeNull();
  });

  it("makes a new template from the blank page", async () => {
    const at = await blank();
    await at.user.click(
      await screen.findByRole("button", { name: en["cowork.w.newTemplate"] }),
    );
    await waitFor(() => expect(pushed).toHaveBeenCalled());
    expect(at.made).toHaveBeenCalledWith({ templateOf: "p-new" });
    expect(at.trashed).not.toHaveBeenCalled();
  });

  it("saves what was just typed before a new template is made", async () => {
    const at = await blank();
    const create = await screen.findByRole("button", {
      name: en["cowork.w.newTemplate"],
    });
    const written = vi.fn();
    server.use(
      http.patch(`${BASE}/pages/p-new`, async ({ request }) => {
        written(await request.json());
        return HttpResponse.json(page({ id: "p-new", title: "Retro" }));
      }),
    );
    const title = screen.getByRole("textbox", { name: en["cowork.w.title"] });
    title.textContent = "Retro";
    fireEvent.input(title);
    fireEvent.click(create);

    await waitFor(() => expect(at.made).toHaveBeenCalled());
    expect(written.mock.invocationCallOrder[0]).toBeLessThan(
      at.made.mock.invocationCallOrder[0]!,
    );
  });

  async function pick(over: Parameters<typeof blank>[0] = {}) {
    const at = await blank(over);
    const found = await card();
    // A page that holds one offers no template, so it gains it after.
    if (over.inside) {
      server.use(
        http.get(`${BASE}/pages`, () =>
          HttpResponse.json({
            pages: [page({ id: "p-in", title: "Kept", parent: "p-new" })],
          }),
        ),
      );
    }
    await at.user.click(found);
    await waitFor(() => expect(pushed).toHaveBeenCalled());
    expect(at.made).toHaveBeenCalledWith({
      fromTemplate: "p-mine",
      after: "p-new",
    });
    return at;
  }

  it("makes the page and puts the blank one in the trash", async () => {
    const at = await pick();
    expect(at.trashed).toHaveBeenCalled();
  });

  it.each([
    ["a title", { title: "Mine" }],
    ["a page inside", { inside: true }],
    ["a share", { shares: [SHARE] }],
  ])("keeps a blank page that has %s", async (_, over) => {
    const at = await pick(over);
    expect(at.trashed).not.toHaveBeenCalled();
  });

  it("opens the new page though the trash refuses", async () => {
    const at = await pick({
      trash: () => problem(500, "internal", "broken"),
    });
    expect(at.trashed).toHaveBeenCalled();
    expect(pushed).toHaveBeenCalledWith(expect.stringContaining("p-made"));
  });

  it("keeps a blank page whose title is not kept yet", async () => {
    const at = await blank();
    const found = await card();
    let release = () => {};
    const held = new Promise<void>((done) => (release = done));
    server.use(
      http.patch(`${BASE}/pages/p-new`, async () => {
        await held;
        return problem(500, "internal", "broken");
      }),
    );
    const title = screen.getByRole("textbox", { name: en["cowork.w.title"] });
    title.textContent = "Mine";
    fireEvent.input(title);
    await at.user.click(found);
    await waitFor(() => expect(at.made).toHaveBeenCalled());
    await new Promise((done) => setTimeout(done, 200));
    expect(at.trashed).not.toHaveBeenCalled();
    // A write left under way would hold every later test's reads.
    release();
  });

  /** A blank page under one the person has `role` on. */
  async function under(role: "view" | "edit") {
    const parent = page({
      id: "p-top",
      title: "Plans",
      access: { role, own: false },
    });
    const child = page({ id: "p-new", title: "", parent: "p-top" });
    const asked = vi.fn();
    const made = vi.fn();
    server.use(
      http.get(`${BASE}/templates`, () => {
        asked();
        return HttpResponse.json({ pages: [{ ...MINE, body: undefined }] });
      }),
    );
    await open("p-new", [parent, child], [MINE], undefined, sharing);
    server.use(
      http.post(`${BASE}/pages`, async ({ request }) => {
        made(await request.json());
        return HttpResponse.json(page({ id: "p-made", title: "Standup" }));
      }),
      http.delete(`${BASE}/pages/p-new`, () => HttpResponse.json(child)),
    );
    return { asked, made };
  }

  it("makes the page under the parent the blank one has", async () => {
    const at = await under("edit");
    await userEvent.setup().click(await card());
    await waitFor(() => expect(at.made).toHaveBeenCalled());
    expect(at.made).toHaveBeenCalledWith({
      fromTemplate: "p-mine",
      parent: "p-top",
      after: "p-new",
    });
  });

  it("offers no saved template where no page can be made", async () => {
    const at = await under("view");
    await screen.findByRole("region", {
      name: en["cowork.w.builtinTemplates"],
    });
    expect(at.asked).not.toHaveBeenCalled();
  });

  it("makes the page a folder from the folder card", async () => {
    await blank();
    const marked = vi.fn();
    server.use(
      http.put(`${BASE}/pages/p-new/sheet`, async ({ request }) => {
        const { sheet } = (await request.json()) as {
          sheet: { folder?: boolean };
        };
        marked(sheet.folder);
        return HttpResponse.json(
          page({
            id: "p-new",
            title: "",
            sheet: { ...untouched, folder: true },
            version: 2,
          }),
        );
      }),
      http.patch(`${BASE}/pages/p-new`, () =>
        HttpResponse.json(page({ id: "p-new", title: "x", version: 3 })),
      ),
    );
    await userEvent
      .setup()
      .click(
        screen.getByRole("button", { name: en["cowork.w.template.folder"] }),
      );
    await waitFor(() => expect(marked).toHaveBeenCalledWith(true));
  });
});

describe("a folder's long list", () => {
  const folder = coworkPage({
    id: "p-folder",
    title: "Scans",
    body: "",
    sheet: {
      properties: [],
      folder: true,
      views: [{ id: "list", name: "List", layout: "list", ...unsorted }],
    },
  });
  const file = (id: string, title: string) =>
    coworkPage({ id, title, kind: "file", parent: "p-folder" });

  it("draws the next answer as it is asked for, and in the order picked", async () => {
    const asked: unknown[] = [];
    await open("p-folder", [folder, file("p-one", "One")]);
    server.use(
      http.post(`${BASE}/pages/p-folder/views/list/query`, async (sent) => {
        const body = (await sent.request.json()) as { pageToken?: string };
        asked.push(body);
        return HttpResponse.json(
          body.pageToken
            ? { pages: [file("p-two", "Two")] }
            : { pages: [file("p-one", "One")], nextPageToken: "more" },
        );
      }),
    );
    const user = userEvent.setup();
    const sortName = async () => {
      await user.click(
        screen.getByRole("button", { name: en["cowork.w.folder.sort.order"] }),
      );
      await user.click(
        screen.getByRole("menuitem", {
          name: en["cowork.w.folder.sort.title"],
        }),
      );
    };

    await sortName();
    await user.click(
      await screen.findByRole("button", {
        name: en["cowork.w.folder.showMore"],
      }),
    );

    expect(await screen.findByText("Two")).toBeInTheDocument();
    expect(screen.getByText("One")).toBeInTheDocument();
    expect(asked.at(-1)).toMatchObject({
      pageToken: "more",
      sort: [{ property: "title", direction: "ascending" }],
    });
    expect(
      screen.queryByRole("button", { name: en["cowork.w.folder.showMore"] }),
    ).toBeNull();
  });
});

describe("a folder's cards", () => {
  const folder = coworkPage({
    id: "p-folder",
    title: "Scans",
    body: "",
    sheet: {
      properties: [],
      folder: true,
      views: [{ id: "list", name: "List", layout: "list", ...unsorted }],
    },
  });
  const child = page({
    id: "p-note",
    title: "Note",
    parent: "p-folder",
    body: "Ask the **supplier**",
  });
  const list = () =>
    screen.getByRole("button", { name: en["cowork.w.folder.list"] });

  it("show the start of a page's words", async () => {
    await open("p-folder", [folder, child]);

    expect(await screen.findByText("Ask the supplier")).toBeInTheDocument();
  });

  it("stay a list on the next visit once this person picked one", async () => {
    await open("p-folder", [folder, child]);
    await userEvent.setup().click(list());
    cleanup();
    dropPorts();

    await open("p-folder", [folder, child]);

    await waitFor(() => expect(list()).toHaveAttribute("aria-pressed", "true"));
    expect(
      localStorage.getItem(`garam-cowork-layout:${BOB}:acme:p-folder`),
    ).toBe("list");
  });
});

describe("the files of a page that is no folder", () => {
  const file = coworkPage({
    id: "p-file",
    title: "Invoice",
    kind: "file",
    parent: "p-top",
    file: { mediaType: "application/pdf", bytes: 1 },
  });

  it("are listed though the tree holds none of them", async () => {
    await open("p-top", [TOP], [file]);

    expect(await screen.findByText("Invoice")).toBeInTheDocument();
  });

  it("are no choice of a page to link", async () => {
    await open("p-top", [TOP], [file]);
    await screen.findByText("Invoice");
    const user = userEvent.setup();
    const line = screen.getByRole("textbox", { name: en["cowork.w.block.p"] });
    await user.click(line);
    line.textContent = "/";
    const range = document.createRange();
    range.setStart(line.firstChild!, 1);
    getSelection()!.removeAllRanges();
    getSelection()!.addRange(range);
    line.dispatchEvent(new InputEvent("input", { bubbles: true }));
    await user.click(await screen.findByText(en["cowork.w.block.link"]));

    const picker = await screen.findByRole("dialog");
    expect(within(picker).getByText("Plans")).toBeInTheDocument();
    expect(within(picker).queryByText("Invoice")).toBeNull();
  });
});

describe("what is under a file", () => {
  const file = coworkPage({
    id: "p-file",
    title: "Invoice",
    kind: "file",
    body: "",
    file: { mediaType: "application/pdf", bytes: 1 },
  });
  const under = page({ id: "p-under", title: "Notes", parent: "p-file" });

  it("is listed on the file's page, though the tree holds none of it", async () => {
    await open("p-file", [file], [under]);

    expect(await screen.findByText("Notes")).toBeInTheDocument();
  });
});

describe("a page that is a folder no more", () => {
  it("is listed in its pages' own order, whatever was picked before", async () => {
    localStorage.setItem(
      "garam-cowork-sort:acme:p-top",
      JSON.stringify({ by: "title" }),
    );
    const child = page({ id: "p-child", title: "Child", parent: "p-top" });
    const asked: { sort?: unknown }[] = [];
    await open("p-top", [TOP, child], [], (body) => {
      asked.push(body);
      return HttpResponse.json({ pages: [child] });
    });

    await waitFor(() => expect(asked.length).toBeGreaterThan(0));
    expect(asked.at(-1)?.sort).toBeUndefined();
  });
});

describe("a board of a list read in part", () => {
  const folder = coworkPage({
    id: "p-folder",
    title: "Scans",
    body: "",
    sheet: {
      properties: [],
      folder: true,
      views: [
        {
          id: "board",
          name: "Board",
          layout: "board",
          groupBy: "status",
          ...unsorted,
        },
      ],
    },
  });
  const card = coworkPage({ id: "p-card", title: "Card", parent: "p-folder" });

  it("keeps its counts as more is on its way, and asks for it once", async () => {
    const asked: unknown[] = [];
    await open("p-folder", [folder, card], [], (body) => {
      if (body.pageToken === undefined) {
        return HttpResponse.json({ pages: [card], nextPageToken: "more" });
      }
      asked.push(body);
      return new Promise<never>(() => {});
    });
    const user = userEvent.setup();
    const more = await screen.findByRole("button", {
      name: en["cowork.w.folder.showMore"],
    });
    expect(screen.getByText("1+")).toBeInTheDocument();

    await user.click(more);
    await waitFor(() => expect(asked).toHaveLength(1));
    await user.click(more);

    expect(screen.getByText("1+")).toBeInTheDocument();
    expect(more).toBeInTheDocument();
    expect(asked).toHaveLength(1);
  });
});

describe("the order of a folder's list", () => {
  const folder = coworkPage({
    id: "p-folder",
    title: "Scans",
    body: "",
    sheet: {
      properties: [],
      folder: true,
      views: [{ id: "list", name: "List", layout: "list", ...unsorted }],
    },
  });
  const file = (id: string, title: string) =>
    coworkPage({ id, title, kind: "file", parent: "p-folder" });
  type Asked = { pageToken?: string; sort?: unknown };
  const answer = async (
    answer: (asked: Asked) => Response | Promise<Response>,
  ) => {
    const asked: Asked[] = [];
    await open("p-folder", [folder, file("p-one", "One")]);
    server.use(
      http.post(`${BASE}/pages/p-folder/views/list/query`, async (sent) => {
        const body = (await sent.request.json()) as Asked;
        asked.push(body);
        return answer(body);
      }),
    );
    return asked;
  };
  const listed = (title: string, next?: string) =>
    HttpResponse.json({
      pages: [file(`p-${title}`, title)],
      ...(next && { nextPageToken: next }),
    });
  const button = (name: string) => screen.queryByRole("button", { name });
  const more = () => button(en["cowork.w.folder.showMore"]);
  const pick = async (from: RegExp, to: string) => {
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: from }));
    await user.click(screen.getByRole("menuitem", { name: to }));
  };
  const byName = () =>
    pick(/^Order$/, en["cowork.w.folder.sort.title"] as string);

  it("asks for one answer again of another order", async () => {
    const asked = await answer((a) =>
      a.pageToken ? listed("Two") : listed("One", "more"),
    );
    await byName();
    await userEvent.click(
      await screen.findByRole("button", {
        name: en["cowork.w.folder.showMore"],
      }),
    );
    await screen.findByText("Two");
    const before = asked.length;

    await pick(/^Name/, en["cowork.w.folder.sort.size"] as string);
    await waitFor(() => expect(more()).toBeInTheDocument());

    expect(asked.slice(before)).toHaveLength(1);
    expect(asked.at(-1)).not.toHaveProperty("pageToken");
  });

  it("offers no more while the list of another order is on its way", async () => {
    let release = () => {};
    const held = new Promise<void>((done) => (release = done));
    await answer(async (a) => {
      if ((a.sort as { property: string }[])[0].property === ".size")
        await held;
      return listed("One", "more");
    });
    await byName();
    await waitFor(() => expect(more()).toBeInTheDocument());

    await pick(/^Name/, en["cowork.w.folder.sort.size"] as string);

    expect(more()).toBeNull();
    release();
    await waitFor(() => expect(more()).toBeInTheDocument());
  });

  it("draws no late answer over the order picked after it", async () => {
    let release = () => {};
    const held = new Promise<void>((done) => (release = done));
    let late = false;
    await answer(async (a) => {
      if ((a.sort as { property: string }[])[0].property === "title") {
        await held;
        late = true;
        return listed("Late");
      }
      return listed("Fresh");
    });
    await byName();
    await pick(/^Name/, en["cowork.w.folder.sort.size"] as string);
    await screen.findByText("Fresh");

    release();
    await waitFor(() => expect(late).toBe(true));
    await new Promise((done) => setTimeout(done, 50));

    expect(screen.queryByText("Late")).toBeNull();
  });

  it("goes back to the order of the rows where another cannot be read", async () => {
    await answer((a) =>
      (a.sort as { property: string }[])[0].property === ".size"
        ? problem(500, "internal", "no")
        : listed("One"),
    );
    await byName();
    await screen.findByText("One");

    await pick(/^Name/, en["cowork.w.folder.sort.size"] as string);

    expect(
      await screen.findByText(en["cowork.sortFailed"]),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^Name/ })).toBeInTheDocument();
  });

  it("is kept in this browser for the page", async () => {
    await answer(() => listed("One"));
    await byName();
    cleanup();

    await open("p-folder", [folder, file("p-one", "One")]);

    expect(
      await screen.findByRole("button", { name: /^Name/ }),
    ).toBeInTheDocument();
  });
});

describe("a card moved on a folder's board", () => {
  const folder = coworkPage({
    id: "p-folder",
    title: "Scans",
    body: "",
    sheet: {
      properties: [],
      folder: true,
      views: [
        {
          id: "board",
          name: "Board",
          layout: "board",
          groupBy: "status",
          ...unsorted,
        },
      ],
    },
  });
  const card = coworkPage({ id: "p-card", title: "Card", parent: "p-folder" });

  /** Drops the card on the done column, and tells what was written. */
  const drop = async (by: "order" | "title") => {
    localStorage.setItem(
      "garam-cowork-sort:acme:p-folder",
      JSON.stringify({ by }),
    );
    const written: string[] = [];
    await open("p-folder", [folder, card]);
    server.use(
      http.post(`${BASE}/pages/p-folder/views/board/query`, () =>
        HttpResponse.json({ pages: [card] }),
      ),
      http.all(`${BASE}/pages/p-card*`, ({ request }) => {
        if (request.method === "GET") return undefined;
        written.push(`${request.method} ${new URL(request.url).pathname}`);
        return HttpResponse.json(card);
      }),
    );
    const moved = (await screen.findByText("Card")).closest("[data-card]")!;
    const dataTransfer = { types: [] };
    fireEvent.dragStart(moved, { dataTransfer });
    const column = screen.getByText(en["cowork.w.status.done"]).parentElement!;
    fireEvent.dragOver(column.parentElement!, { dataTransfer });
    fireEvent.drop(column.parentElement!, { dataTransfer });
    await waitFor(() => expect(written.length).toBeGreaterThan(0));
    await new Promise((done) => setTimeout(done, 100));
    return written;
  };

  it("is placed where it was let go in the pages' own order", async () => {
    expect((await drop("order")).join()).toContain("/move");
  });

  it("changes its column alone in any other order", async () => {
    expect((await drop("title")).join()).not.toContain("/move");
  });
});

describe("who a page is shared with", () => {
  const held: CoworkSharing = {
    shares: [
      {
        id: "s1",
        recipient: BOB,
        name: "Bob",
        bot: false,
        role: "view",
        by: BOB,
        at: "2026-12-01T00:00:00Z",
      },
    ],
    listedOnly: false,
    recipients: [],
  };

  it("leaves the narrowing to the server unless it is what changed", async () => {
    const sent: { listedOnly?: boolean }[] = [];
    await open("p-top", [TOP], [], undefined, held);
    server.use(
      http.get(`${BASE}/nodes/p-top/sharing`, () => HttpResponse.json(held)),
      http.put(`${BASE}/nodes/p-top/sharing`, async ({ request }) => {
        sent.push((await request.json()) as { listedOnly?: boolean });
        return HttpResponse.json(held);
      }),
    );
    const user = userEvent.setup();
    await user.click(
      screen.getByRole("button", {
        name: new RegExp(`^${en["cowork.w.share"]}`),
      }),
    );
    const dialog = await screen.findByRole("dialog");

    await user.click(
      within(dialog).getByRole("button", {
        name: en["cowork.w.role.view"],
      }),
    );
    await user.click(
      screen.getByRole("menuitem", {
        name: new RegExp(`^${en["cowork.w.role.comment"]}`),
      }),
    );
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]).not.toHaveProperty("listedOnly");

    await user.click(
      within(dialog).getByRole("checkbox", {
        name: new RegExp(en["cowork.w.share.restrict"]),
      }),
    );
    await waitFor(() => expect(sent).toHaveLength(2));
    expect(sent[1]!.listedOnly).toBe(true);
  });

  it("locks the narrowing where the sharing was not read", async () => {
    await open("p-top", [TOP]);
    const user = userEvent.setup();
    await user.click(
      screen.getByRole("button", {
        name: new RegExp(`^${en["cowork.w.share"]}`),
      }),
    );

    expect(
      within(await screen.findByRole("dialog")).getByRole("checkbox", {
        name: new RegExp(en["cowork.w.share.restrict"]),
      }),
    ).toBeDisabled();
  });
});

describe("files let go on a folder's page", () => {
  it("are sent to it as they are", async () => {
    const asked: unknown[] = [];
    server.use(
      http.get("*/api/v1/orgs/acme/cowork/usage", () =>
        HttpResponse.json({
          bytes: 0,
          limit: 0,
          files: {
            available: true,
            used: 0,
            reserved: 0,
            returning: 0,
            limit: 100,
            fileLimit: 100,
          },
        }),
      ),
      http.post("*/api/v1/orgs/acme/cowork/uploads", async ({ request }) => {
        asked.push(await request.json());
        return HttpResponse.json(
          { detail: "no", reason: "storage_full", left: 0, returning: 0 },
          { status: 409 },
        );
      }),
    );
    const folder = page({
      id: "p-scans",
      title: "Scans",
      sheet: { ...untouched, folder: true },
    });
    const title = await open("p-scans", [folder]);
    const dataTransfer = {
      types: ["Files"],
      files: [new File(["abc"], "a.txt")],
    };

    fireEvent.dragOver(title, { dataTransfer });
    fireEvent.drop(title, { dataTransfer });

    await vi.waitFor(() =>
      expect(asked).toEqual([{ name: "a.txt", size: 3, parent: "p-scans" }]),
    );
  });
});

describe("finding in a folder", () => {
  it("lists the pages below it that hold the words, and no other", async () => {
    let asked = "";
    const folder = page({
      id: "p-scans",
      title: "Scans",
      sheet: { ...untouched, folder: true },
    });
    const inside = page({ id: "p-march", title: "March", parent: "p-scans" });
    await open("p-scans", [folder, inside]);
    server.use(
      http.get(`${BASE}/page-search`, ({ request }) => {
        asked = new URL(request.url).search;
        return HttpResponse.json({
          pages: [
            page({ id: "p-deep", title: "Receipt", parent: "p-march" }),
            page({
              id: "p-pdf",
              title: "Record.pdf",
              parent: "p-scans",
              kind: "file",
            }),
          ],
        });
      }),
    );
    const user = userEvent.setup();

    await user.click(
      screen.getByRole("button", { name: en["cowork.w.folder.find"] }),
    );
    await user.keyboard("rec");

    const found = await screen.findByRole("option", { name: /Receipt/ });
    expect(found).toHaveTextContent("March");
    const icon = (option: HTMLElement) =>
      option.querySelector("svg")!.getAttribute("class");
    expect(icon(found)).toContain("lucide-file-text");
    expect(icon(screen.getByRole("option", { name: /Record/ }))).toMatch(
      /lucide-file(\s|$)/,
    );
    expect(asked).toBe("?q=rec&under=p-scans");
  });
});

describe("a tree that is not there yet", () => {
  const rows = page({
    id: "p-rows",
    title: "Launch",
    sheet: {
      ...untouched,
      properties: [{ id: "stage", name: "Stage", kind: "text" }],
    },
  });
  const row = page({
    id: "p-row",
    title: "Press kit",
    parent: "p-rows",
    properties: { stage: "draft" },
  });
  const unread = () => screen.queryByText(en["cowork.tree.unread"]);

  it("draws the page with the properties the page above gives it", async () => {
    late = {
      tree: new Promise(() => {}),
      near: [rows as unknown as WirePage],
    };
    const title = await open("p-row", [rows, row]);

    expect(title).toHaveTextContent("Press kit");
    await waitFor(() => expect(names()).toContain("Stage"));
    expect(unread()).toBeNull();
  });

  it("draws the page and says so where the tree could not be read", async () => {
    late = { tree: Promise.resolve(null), near: [] };
    const title = await open("p-row", [rows, row]);

    expect(title).toHaveTextContent("Press kit");
    await waitFor(() => expect(unread()).toBeInTheDocument());
  });
});
