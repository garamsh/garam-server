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

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ refresh: () => {}, push: () => {} }),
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
        tree={wires}
        people={[{ id: BOB, name: "Bob", bot: false, you: true, owner: false }]}
        teams={[]}
        timeZone={timeZone}
        mayWrite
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

  it("takes the lines and the table, and Ctrl+Z takes both back", async () => {
    const at = await empty("p-first");
    at.release();
    await waitFor(() => expect(tab()).toBeInTheDocument());
    await waitFor(() => expect(goals()).toBeInTheDocument());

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

describe("saving a page as its parent's template", () => {
  const save = () =>
    screen.queryByRole("menuitem", {
      name: new RegExp(en["cowork.w.saveTemplate"]),
    });

  /** Opens a page under one the person has `role` on, and its ⋯ menu. */
  async function menu(
    role: "view" | "edit",
    template?: string,
    over: { parent?: undefined; trashedAt?: string } = {},
  ) {
    const parent = page({
      id: "p-top",
      title: "Plans",
      access: { role, own: false },
      sheet: { ...untouched, ...(template && { template }) },
    });
    const child = page({
      id: "p-child",
      title: "March",
      parent: "p-top",
      body: "Agenda",
      ...over,
    });
    await open("p-child", [parent, child]);
    const written = vi.fn();
    server.use(
      http.put(`${BASE}/pages/p-top/sheet`, async ({ request }) => {
        written(await request.json());
        return HttpResponse.json(parent);
      }),
    );
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: en["cowork.w.more"] }));
    await screen.findByRole("menuitem", {
      name: new RegExp(en["cowork.w.history"]),
    });
    return { user, written };
  }

  it("is not offered under a page the person may not change", async () => {
    await menu("view");
    expect(save()).toBeNull();
  });

  it("is offered under a page the person may change", async () => {
    await menu("edit");
    expect(save()).toBeInTheDocument();
  });

  it("is not offered on a top page", async () => {
    await menu("edit", undefined, { parent: undefined });
    expect(save()).toBeNull();
  });

  it("is not offered on a page in the trash", async () => {
    await menu("edit", undefined, { trashedAt: "2026-01-03T00:00:00Z" });
    expect(save()).toBeNull();
  });

  it("asks before it replaces the parent's template", async () => {
    const at = await menu("edit", "Old lines");
    await at.user.click(save()!);
    await at.user.click(
      await screen.findByRole("button", {
        name: en["cowork.w.template.keep"],
      }),
    );
    expect(at.written).not.toHaveBeenCalled();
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
