import { MenuProvider } from "@garam/design/menu/env.tsx";
import { openMore } from "@garam/design/teams/context-menu.ts";
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { delay, HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { CommandPalette } from "@/app/console/_components/command-palette";
import { AskedFolder } from "@/app/console/_components/cowork/asked-folder";
import { CoworkEntered } from "@/app/console/_components/cowork/entered";
import { holdOpenPage } from "@/app/console/_components/cowork/open-page";
import { CoworkRowMore } from "@/app/console/_components/cowork/row-actions";
import { ReportShellCowork } from "@/app/console/_components/cowork/report";
import { Toasts } from "@/app/console/_components/cowork/toasts";
import { CoworkColumn } from "@/app/console/_components/cowork/tree-column";
import { coworkEn as en } from "@/lib/messages/cowork.en";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { coworkPage } from "@/testing/mocks/cowork";
import { API_URL } from "@/testing/mocks/handlers";
import { stubLocalStorage } from "@garam/design/testing/storage";
import { server } from "@/testing/setup";

const pushed = vi.hoisted(() => vi.fn());
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ refresh: () => {}, push: pushed }),
  usePathname: () => "/console/orgs/acme/cowork",
  useSearchParams: () => new URLSearchParams(),
}));
// cmdk measures its list with ResizeObserver, which jsdom lacks.
vi.stubGlobal(
  "ResizeObserver",
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
);

// Opens the palette, where a folder is made.
const palette = async () => {
  stubLocalStorage();
  await userEvent.keyboard("{Control>}k{/Control}");
  await screen.findByRole("dialog", { name: "Search or jump to" });
};

const BASE = `${API_URL}/v1/orgs/acme/cowork`;
const BOB = "grn:root/iam/user/bob";

const PRIVATE = coworkPage({ id: "p-private", title: "Private" });
const PLAN = coworkPage({
  id: "p-plan",
  title: "Plan",
  position: "b",
  access: { role: "manage", own: false },
});

describe("moving a page in the tree", () => {
  const tree = () =>
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[PRIVATE, PLAN]}
          pins={[]}
          people={[
            { id: BOB, name: "Bob", bot: false, you: true, owner: false },
          ]}
          teams={[]}
          timeZone="Asia/Seoul"
          mayWrite
        />
        <CoworkColumn />
        <Toasts />
      </LocaleProvider>,
    );
  /** What the server says a move would change, and what was sent. */
  const answers = (changesAccess: boolean) => {
    const moves: unknown[] = [];
    let asked = 0;
    server.use(
      http.post(`${BASE}/pages/p-plan/move/preview`, () =>
        HttpResponse.json({ changesAccess, stamp: `s${++asked}` }),
      ),
      http.post(`${BASE}/pages/p-plan/move`, async ({ request }) => {
        moves.push(await request.json());
        return HttpResponse.json(PLAN);
      }),
    );
    return { moves, asked: () => asked };
  };
  const indent = async () =>
    fireEvent.keyDown(await screen.findByRole("treeitem", { name: /Plan/ }), {
      key: "ArrowRight",
      altKey: true,
    });
  const said = en["cowork.movedTo"]
    .replace("{name}", "Plan")
    .replace("{place}", "Private");

  it("asks first where who reaches it changes, and takes it back", async () => {
    const { moves } = answers(true);
    tree();
    const user = userEvent.setup();
    await indent();

    await screen.findByRole("alertdialog", { name: en["cowork.moveAsk"] });
    expect(moves).toEqual([]);
    await user.click(
      screen.getByRole("button", { name: en["cowork.moveYes"] }),
    );
    expect(await screen.findByText(said)).toBeInTheDocument();
    await user.click(
      screen.getByRole("button", { name: en["cowork.moveBack"] }),
    );

    await vi.waitFor(() => expect(moves).toHaveLength(2));
    expect(moves[0]).toEqual({ parent: "p-private", confirmed: "s1" });
    expect(moves[1]).toMatchObject({ confirmed: "s2" });
    expect(moves[1]).not.toHaveProperty("parent");
  });

  it("offers no way back to who may no longer manage it", async () => {
    answers(true);
    server.use(
      http.post(`${BASE}/pages/p-plan/move`, () =>
        HttpResponse.json({ ...PLAN, access: { role: "edit", own: false } }),
      ),
    );
    tree();
    await indent();

    await userEvent.click(
      await screen.findByRole("button", { name: en["cowork.moveYes"] }),
    );

    expect(
      await screen.findByText(`${said} ${en["cowork.w.moved.manager"]}`),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: en["cowork.moveBack"] }),
    ).toBeNull();
  });

  it("makes none where the person does not go on", async () => {
    const { moves } = answers(true);
    tree();
    await indent();

    await userEvent.click(
      await screen.findByRole("button", { name: en["cowork.cancel"] }),
    );

    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(moves).toEqual([]);
  });

  it("moves at once where access stays", async () => {
    const { moves } = answers(false);
    tree();
    await indent();

    expect(await screen.findByText(said)).toBeInTheDocument();
    expect(screen.queryByRole("alertdialog")).toBeNull();
    expect(moves).toEqual([{ parent: "p-private" }]);
  });

  it("asks nothing of a page put elsewhere among its siblings", async () => {
    const { moves, asked } = answers(true);
    tree();

    fireEvent.keyDown(await screen.findByRole("treeitem", { name: /Plan/ }), {
      key: "ArrowUp",
      altKey: true,
      shiftKey: true,
    });

    await vi.waitFor(() => expect(moves).toHaveLength(1));
    expect(asked()).toBe(0);
  });

  it("moves it to the page chosen from its row's menu", async () => {
    stubLocalStorage();
    const { moves } = answers(false);
    tree();
    const user = userEvent.setup();
    fireEvent.keyDown(await screen.findByRole("treeitem", { name: /Plan/ }), {
      key: "F10",
      shiftKey: true,
    });

    await user.click(
      await screen.findByRole("menuitem", {
        name: new RegExp(`^${en["cowork.w.row.move"]}`),
      }),
    );
    await user.click(await screen.findByRole("option", { name: /Private/ }));

    await vi.waitFor(() => expect(moves).toEqual([{ parent: "p-private" }]));
  });
});

describe("a row of the tree", () => {
  it("has no shared mark for access of its own that shares it with nobody", () => {
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[{ ...PLAN, access: { role: "manage", own: true } }]}
          pins={[]}
          people={[]}
          teams={[]}
          timeZone="Asia/Seoul"
          mayWrite
        />
        <CoworkColumn />
      </LocaleProvider>,
    );

    expect(screen.getByRole("treeitem", { name: /Plan/ })).toBeInTheDocument();
    expect(screen.queryByTitle(en["cowork.w.shareChanged"])).toBeNull();
  });

  it("has the icon of its page's kind", () => {
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[
            PLAN,
            coworkPage({ id: "p-room", title: "Lobby", kind: "chat_room" }),
            coworkPage({ id: "p-file", title: "Scan", kind: "file" }),
            coworkPage({ id: "p-canvas", title: "Sketch", kind: "canvas" }),
          ]}
          pins={[]}
          people={[]}
          teams={[]}
          timeZone="Asia/Seoul"
          mayWrite
        />
        <CoworkColumn />
      </LocaleProvider>,
    );

    for (const [title, icon] of [
      ["Plan", "lucide-file-text"],
      ["Lobby", "lucide-messages-square"],
      ["Scan", "lucide-paperclip"],
      ["Sketch", "lucide-pen-tool"],
    ]) {
      expect(
        screen
          .getByRole("treeitem", { name: new RegExp(title) })
          .querySelector(`svg.${icon}`),
        title,
      ).not.toBeNull();
    }
  });
});

describe("the column's tree", () => {
  it("draws no row for a reserved page it does not know, or under it", async () => {
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[
            PLAN,
            coworkPage({
              id: "p-later",
              title: "Later",
              // A word this console's API types do not name yet.
              reserved: "later" as "memory",
            }),
            coworkPage({ id: "p-skill", title: "Refunds", parent: "p-later" }),
          ]}
          pins={[]}
          people={[]}
          teams={[]}
          timeZone="Asia/Seoul"
          mayWrite
        />
        <CoworkColumn />
      </LocaleProvider>,
    );

    expect(
      await screen.findByRole("treeitem", { name: /Plan/ }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("treeitem", { name: /Later/ })).toBeNull();
    expect(screen.queryByRole("treeitem", { name: /Refunds/ })).toBeNull();
  });

  it("draws the skills page", async () => {
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[
            PLAN,
            coworkPage({
              id: "p-skills",
              title: "Skills",
              reserved: "skills",
            }),
            coworkPage({ id: "p-skill", title: "Refunds", parent: "p-skills" }),
          ]}
          pins={[]}
          people={[]}
          teams={[]}
          timeZone="Asia/Seoul"
          mayWrite
        />
        <CoworkColumn />
      </LocaleProvider>,
    );

    expect(
      await screen.findByRole("treeitem", { name: /Skills/ }),
    ).toBeInTheDocument();
  });

  it("draws no row for the bots' memory", async () => {
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[
            PLAN,
            coworkPage({
              id: "p-memory",
              title: ".memory",
              reserved: "memory",
            }),
          ]}
          pins={[]}
          people={[]}
          teams={[]}
          timeZone="Asia/Seoul"
          mayWrite
        />
        <CoworkColumn />
      </LocaleProvider>,
    );

    expect(
      await screen.findByRole("treeitem", { name: /Plan/ }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("treeitem", { name: /memory/ })).toBeNull();
  });
});

describe("the Cowork row", () => {
  const row = () =>
    render(
      <LocaleProvider locale="en">
        <div data-testid="row" onContextMenu={openMore}>
          <CoworkRowMore org="acme" />
        </div>
      </LocaleProvider>,
    );
  const more = () =>
    screen.getByRole("button", { name: en["cowork.w.rowMore"] });
  /** What the server says about folders and the caller's write. */
  const answers = (folders: boolean, write: "allow" | "deny" = "allow") => {
    const asked = vi.fn();
    server.use(
      http.get(`${BASE}/page-tree`, () => {
        asked();
        return HttpResponse.json({ pages: [PLAN], folders });
      }),
      http.post(`${API_URL}/v1/orgs/acme/permission-checks`, () =>
        HttpResponse.json({
          results: [{ action: "iam:document.write", decision: write }],
        }),
      ),
    );
    return asked;
  };
  const report = (read: boolean) => (
    <LocaleProvider locale="en">
      <ReportShellCowork
        org="acme"
        tree={[PLAN]}
        pins={[]}
        people={[{ id: BOB, name: "Bob", bot: false, you: true, owner: false }]}
        teams={[]}
        timeZone="Asia/Seoul"
        folders
        mayWrite
      />
      <AskedFolder org="acme" read={read} />
    </LocaleProvider>
  );

  it.each([
    ["the server keeps no folders", false, "allow"],
    ["the caller may not write", true, "deny"],
  ] as const)("offers no new folder where %s", async (_, folders, write) => {
    const asked = answers(folders, write);
    row();

    await userEvent.setup().click(more());
    await waitFor(() => expect(asked).toHaveBeenCalled());
    // The answer's turn to reach the menu.
    await new Promise((done) => setTimeout(done, 50));

    expect(
      screen.queryByRole("menuitem", { name: en["cowork.w.newFolder"] }),
    ).not.toBeInTheDocument();
  });

  it("drops the request where the tree could not be read", async () => {
    answers(true);
    const made = vi.fn();
    server.use(
      http.post(`${BASE}/pages`, () => {
        made();
        return HttpResponse.json(PLAN);
      }),
    );
    row();
    const user = userEvent.setup();

    await user.click(more());
    await user.click(
      await screen.findByRole("menuitem", { name: en["cowork.w.newFolder"] }),
    );
    render(report(false)).unmount();
    render(report(true));
    await new Promise((done) => setTimeout(done, 50));

    expect(made).not.toHaveBeenCalled();
  });

  it("opens the trash from its menu", async () => {
    row();
    const user = userEvent.setup();

    await user.click(more());
    await user.click(
      screen.getByRole("menuitem", { name: en["cowork.w.trash"] }),
    );

    expect(pushed).toHaveBeenCalledWith("/console/orgs/acme/cowork/trash");
  });

  it("asks Cowork's screen for a new folder, which makes one", async () => {
    const made: unknown[] = [];
    server.use(
      http.post(`${BASE}/pages`, async ({ request }) => {
        made.push(await request.json());
        return HttpResponse.json({
          ...PLAN,
          id: "p-new",
          sheet: { properties: [], views: [], folder: true },
        });
      }),
    );
    answers(true);
    row();
    const user = userEvent.setup();

    await user.click(more());
    await user.click(
      await screen.findByRole("menuitem", { name: en["cowork.w.newFolder"] }),
    );
    expect(pushed).toHaveBeenCalledWith("/console/orgs/acme/cowork");
    render(report(true));

    await vi.waitFor(() =>
      expect(pushed).toHaveBeenCalledWith("/console/orgs/acme/cowork/p-new"),
    );
    expect(made).toEqual([{ after: "p-plan", folder: true }]);
  });

  it("offers Cowork in a new tab from its menu", async () => {
    row();

    await userEvent.click(more());

    const item = screen.getByRole("menuitem", {
      name: "Open in a new tab",
    });
    expect(item).toHaveAttribute("href", "/console/orgs/acme/cowork");
    expect(item).toHaveAttribute("target", "_blank");
  });

  it("opens the row's menu on a right click", async () => {
    row();

    fireEvent.contextMenu(screen.getByTestId("row"));

    expect(
      await screen.findByRole("menuitem", { name: "Open in a new tab" }),
    ).toBeInTheDocument();
  });
});

describe("the person's menu", () => {
  const FOLDER = coworkPage({
    id: "p-folder",
    title: "Scans",
    position: "c",
    access: { role: "manage", own: false },
    sheet: { properties: [], views: [], folder: true },
  });
  const entered = () =>
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[PRIVATE, PLAN, FOLDER]}
          pins={[PRIVATE]}
          people={[
            { id: BOB, name: "Bob", bot: false, you: true, owner: false },
          ]}
          teams={[]}
          timeZone="Asia/Seoul"
          folders
          mayWrite
        />
        <MenuProvider env={{ t: (word) => word }}>
          <CoworkEntered org="acme" />
        </MenuProvider>
        <Toasts />
      </LocaleProvider>,
    );
  const prefers = (menu: object) =>
    server.use(
      http.get(`${API_URL}/v1/me/preferences`, () =>
        HttpResponse.json({ cowork: { acme: menu } }),
      ),
    );
  const favorites = () =>
    screen
      .queryAllByRole("list", { name: en["cowork.favorites"] })
      .flatMap((list) => within(list).getAllByRole("button"))
      .map((row) => row.textContent);

  it("shows their own favorites over the organization's pins", async () => {
    prefers({ favorites: ["p-plan", "p-gone"] });
    entered();

    await vi.waitFor(() => expect(favorites()).toEqual(["Plan"]));
  });

  it("shows the pins until they have favorites of their own", async () => {
    prefers({});
    entered();

    await new Promise((done) => setTimeout(done, 100));

    expect(favorites()).toEqual(["Private"]);
  });

  it("keeps a folder put away in their preferences", async () => {
    const kept: unknown[] = [];
    prefers({ order: ["p-folder"] });
    server.use(
      http.patch(`${API_URL}/v1/me/preferences`, async ({ request }) => {
        kept.push(await request.json());
        return HttpResponse.json({});
      }),
    );
    entered();
    const head = await screen.findByRole("treeitem", { name: /Scans/ });
    // A change before the menu is read is not made.
    await new Promise((done) => setTimeout(done, 100));

    fireEvent.keyDown(head, { key: "F10", shiftKey: true });
    await userEvent.click(
      await screen.findByRole("menuitem", {
        name: en["cowork.w.section.hide"],
      }),
    );

    await vi.waitFor(() =>
      expect(kept).toEqual([{ cowork: { acme: { hidden: ["p-folder"] } } }]),
    );
    expect(screen.queryByRole("treeitem", { name: /Scans/ })).toBeNull();
  });

  it("is read again where a change was not kept", async () => {
    prefers({});
    server.use(
      http.patch(`${API_URL}/v1/me/preferences`, () =>
        HttpResponse.json({ detail: "no" }, { status: 400 }),
      ),
    );
    entered();
    const head = await screen.findByRole("treeitem", { name: /Scans/ });
    await new Promise((done) => setTimeout(done, 100));

    fireEvent.keyDown(head, { key: "F10", shiftKey: true });
    await userEvent.click(
      await screen.findByRole("menuitem", {
        name: en["cowork.w.section.hide"],
      }),
    );

    expect(
      await screen.findByRole("treeitem", { name: /Scans/ }),
    ).toBeInTheDocument();
  });

  it("makes a folder at the end of the top ones from its foot", async () => {
    const made: unknown[] = [];
    server.use(
      http.post(`${BASE}/pages`, async ({ request }) => {
        made.push(await request.json());
        return HttpResponse.json({
          ...PLAN,
          id: "p-new",
          sheet: { properties: [], views: [], folder: true },
        });
      }),
    );
    entered();

    await userEvent.click(
      await screen.findByRole("button", { name: en["cowork.w.newFolder"] }),
    );

    await vi.waitFor(() =>
      expect(pushed).toHaveBeenCalledWith("/console/orgs/acme/cowork/p-new"),
    );
    expect(made).toEqual([{ after: "p-folder", folder: true }]);
  });

  it("makes a new page at the end of the top ones and opens it", async () => {
    const made: unknown[] = [];
    server.use(
      http.post(`${BASE}/pages`, async ({ request }) => {
        made.push(await request.json());
        return HttpResponse.json({ ...PLAN, id: "p-new" });
      }),
    );
    entered();

    // The + over the loose pages stands after each folder's own.
    const pluses = await screen.findAllByRole("button", {
      name: en["cowork.w.make"],
    });
    await userEvent.click(pluses.at(-1)!);
    await userEvent.click(
      await screen.findByRole("menuitem", {
        name: en["cowork.w.section.newPage"],
      }),
    );

    await vi.waitFor(() =>
      expect(pushed).toHaveBeenCalledWith("/console/orgs/acme/cowork/p-new"),
    );
    expect(made).toEqual([{ after: "p-folder" }]);
  });
});

describe("moving a page to the trash from a list", () => {
  const PARENT = coworkPage({ id: "p-top", title: "Top" });
  const CHILD = coworkPage({ id: "p-child", title: "Child", parent: "p-top" });
  const calls: string[] = [];
  const serve = () => {
    calls.length = 0;
    server.use(
      http.delete(`${BASE}/pages/p-top`, () => {
        calls.push("trash");
        return HttpResponse.json(PARENT);
      }),
      http.post(`${BASE}/pages/p-top/restore`, () => {
        calls.push("restore");
        return HttpResponse.json(PARENT);
      }),
    );
  };

  it("says what was inside a tree row's page went too, with the way back", async () => {
    serve();
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[PARENT, CHILD]}
          pins={[]}
          people={[]}
          teams={[]}
          timeZone="Asia/Seoul"
          mayWrite
        />
        <CoworkColumn />
        <Toasts />
      </LocaleProvider>,
    );
    const user = userEvent.setup();
    const row = await screen.findByRole("treeitem", { name: /Top/ });
    fireEvent.keyDown(row, { key: "F10", shiftKey: true });
    await user.click(
      await screen.findByRole("menuitem", { name: en["cowork.w.toTrash"] }),
    );

    expect(
      await screen.findByText("Moved “Top”, with anything in it, to the trash"),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: en["cowork.w.undo"] }));
    await vi.waitFor(() => expect(calls).toEqual(["trash", "restore"]));
  });
});

describe("folders in the tree", () => {
  const folder = coworkPage({
    id: "p-folder",
    title: "Scans",
    position: "c",
    sheet: { properties: [], views: [], folder: true },
  });
  const column = (folders: boolean) =>
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[
            folder,
            coworkPage({
              id: "p-file",
              title: "Receipt",
              kind: "file",
              parent: "p-folder",
              file: { mediaType: "application/pdf", bytes: 9 },
            }),
          ]}
          pins={[]}
          folders={folders}
          people={[]}
          teams={[]}
          timeZone="Asia/Seoul"
          mayWrite
        />
        <CommandPalette orgs={[{ slug: "acme", name: "Acme" }]} />
        <CoworkColumn />
        <Toasts />
      </LocaleProvider>,
    );

  it("offers a new one only where the server keeps them", async () => {
    column(false);

    await screen.findByRole("treeitem", { name: /Scans/ });
    await palette();
    expect(
      screen.queryByRole("option", { name: en["cowork.w.newFolder"] }),
    ).toBeNull();
  });

  it("makes one and opens it", async () => {
    const made: unknown[] = [];
    server.use(
      http.post(`${BASE}/pages`, async ({ request }) => {
        made.push(await request.json());
        return HttpResponse.json({ ...folder, id: "p-new" });
      }),
    );
    column(true);
    const user = userEvent.setup();

    await palette();
    await user.click(
      await screen.findByRole("option", { name: en["cowork.w.newFolder"] }),
    );

    await vi.waitFor(() =>
      expect(pushed).toHaveBeenCalledWith("/console/orgs/acme/cowork/p-new"),
    );
    expect(made).toEqual([{ after: "p-folder", folder: true }]);
  });

  it("draws no row for a folder's file", async () => {
    column(true);
    const user = userEvent.setup();

    const row = await screen.findByRole("treeitem", { name: /Scans/ });
    row.focus();
    await user.keyboard("{ArrowRight}");

    expect(screen.queryByRole("treeitem", { name: /Receipt/ })).toBeNull();
  });
});

describe("folders in the tree", () => {
  const sheet = { properties: [], views: [] };
  const DRAWER = coworkPage({
    id: "p-folder",
    title: "Scans",
    position: "c",
    access: { role: "manage", own: false },
    sheet: { ...sheet, folder: true },
  });
  const column = (
    over: Partial<Parameters<typeof ReportShellCowork>[0]> = {},
  ) =>
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[PLAN, DRAWER]}
          pins={[]}
          people={[
            { id: BOB, name: "Bob", bot: false, you: true, owner: true },
          ]}
          teams={[]}
          timeZone="Asia/Seoul"
          mayWrite
          folders
          {...over}
        />
        <CommandPalette orgs={[{ slug: "acme", name: "Acme" }]} />
        <CoworkColumn />
        <Toasts />
      </LocaleProvider>,
    );
  const menu = async (name: RegExp) => {
    const row = await screen.findByRole("treeitem", { name });
    fireEvent.keyDown(row, { key: "F10", shiftKey: true });
  };
  const newFolder = () =>
    screen.queryByRole("option", { name: en["cowork.w.newFolder"] });
  const toFolder = () =>
    screen.queryByRole("menuitem", { name: en["cowork.w.makeFolder"] });

  it("offers no new folder to a caller who may not write", async () => {
    column({ mayWrite: false });
    await screen.findByRole("treeitem", { name: /Plan/ });
    await palette();

    expect(newFolder()).toBeNull();
  });

  it("offers nothing of folders where the server keeps none", async () => {
    column({ folders: false });
    await menu(/Plan/);

    expect(await screen.findByRole("menu")).toBeInTheDocument();
    expect(toFolder()).toBeNull();
    await userEvent.keyboard("{Escape}");
    await palette();
    expect(newFolder()).toBeNull();
  });

  it("marks a page a folder from its menu", async () => {
    const sent: unknown[] = [];
    server.use(
      http.get(`${BASE}/pages/p-plan`, () => HttpResponse.json(PLAN)),
      http.put(`${BASE}/pages/p-plan/sheet`, async ({ request }) => {
        sent.push(await request.json());
        return HttpResponse.json({
          ...PLAN,
          sheet: { ...sheet, folder: true },
        });
      }),
    );
    column();
    await menu(/Plan/);
    await userEvent.click(toFolder()!);

    await vi.waitFor(() =>
      expect(sent).toMatchObject([{ sheet: { folder: true } }]),
    );
  });

  it("sends the files let go on a folder's row, and says a folder is not", async () => {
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
      http.get(`${BASE}/pages`, () => HttpResponse.json({ pages: [] })),
      http.post("*/api/v1/orgs/acme/cowork/uploads", async ({ request }) => {
        asked.push(await request.json());
        return HttpResponse.json(
          { detail: "no", reason: "storage_full", left: 0, returning: 0 },
          { status: 409 },
        );
      }),
    );
    column();
    const row = await screen.findByRole("treeitem", { name: /Scans/ });
    const file = new File(["abc"], "a.txt");
    const item = (folder: boolean) => ({
      kind: "file",
      getAsFile: () => file,
      webkitGetAsEntry: () => ({ isDirectory: folder }),
    });

    fireEvent.drop(row.querySelector("[draggable]") ?? row, {
      dataTransfer: { types: ["Files"], items: [item(true), item(false)] },
    });

    expect(
      await screen.findByText(en["cowork.w.folder.noDirectories"]),
    ).toBeInTheDocument();
    await vi.waitFor(() =>
      expect(asked).toEqual([{ name: "a.txt", size: 3, parent: "p-folder" }]),
    );
  });

  it("says why a page stayed a page", async () => {
    server.use(
      http.get(`${BASE}/pages/p-plan`, () => HttpResponse.json(PLAN)),
      http.put(`${BASE}/pages/p-plan/sheet`, () => HttpResponse.json(PLAN)),
    );
    column();
    await menu(/Plan/);
    await userEvent.click(toFolder()!);

    expect(await screen.findByText(en["cowork.noFolders"])).toBeInTheDocument();
  });

  it("says that only a page was made where the mark was lost", async () => {
    server.use(http.post(`${BASE}/pages`, () => HttpResponse.json(PLAN)));
    column();
    await screen.findByRole("treeitem", { name: /Plan/ });
    await palette();
    await userEvent.click(newFolder()!);

    expect(
      await screen.findByText(en["cowork.pageNoFolder"]),
    ).toBeInTheDocument();
  });
});

describe("a copy made from a page's row", () => {
  const FILE = coworkPage({
    id: "p-scan",
    title: "Scan",
    position: "c",
    kind: "file",
  });

  function draw() {
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[PLAN, FILE]}
          pins={[]}
          people={[
            { id: BOB, name: "Bob", bot: false, you: true, owner: false },
          ]}
          teams={[]}
          timeZone="Asia/Seoul"
          mayWrite
        />
        <CoworkColumn />
        <Toasts />
      </LocaleProvider>,
    );
  }
  const copy = () =>
    screen.queryByRole("menuitem", {
      name: new RegExp(`^${en["cowork.w.duplicate"]}`),
    });
  const menu = async (title: RegExp) => {
    const row = await screen.findByRole("treeitem", { name: title });
    await userEvent.click(
      within(row).getByRole("button", {
        name: new RegExp(en["cowork.w.pageMenu"]),
      }),
    );
  };

  it("is made after the page, with its lines, and opened", async () => {
    let made: unknown;
    server.use(
      http.get(`${BASE}/pages/p-plan`, () =>
        HttpResponse.json({ ...PLAN, body: "Ship it" }),
      ),
      http.post(`${BASE}/pages`, async ({ request }) => {
        made = await request.json();
        return HttpResponse.json(
          coworkPage({ id: "p-copy", title: "Plan copy" }),
        );
      }),
    );
    draw();

    await menu(/Plan/);
    await userEvent.click(copy()!);

    await vi.waitFor(() =>
      expect(pushed).toHaveBeenCalledWith("/console/orgs/acme/cowork/p-copy"),
    );
    expect(made).toMatchObject({
      after: "p-plan",
      title: en["cowork.copyOf"].replace("{name}", "Plan"),
    });
    expect(JSON.stringify(made)).toContain("Ship it");
  });

  it("waits for the open page's words to be kept", async () => {
    const posted = vi.fn();
    server.use(
      http.get(`${BASE}/pages/p-plan`, () => HttpResponse.json(PLAN)),
      http.post(`${BASE}/pages`, () => {
        posted();
        return HttpResponse.json(
          coworkPage({ id: "p-copy", title: "Plan copy" }),
        );
      }),
    );
    let kept: (() => void) | undefined;
    const release = holdOpenPage("p-plan", (then) => (kept = then));
    draw();

    await menu(/Plan/);
    await userEvent.click(copy()!);
    await delay(50);
    expect(posted).not.toHaveBeenCalled();

    kept!();
    await vi.waitFor(() => expect(posted).toHaveBeenCalled());
    release();
  });

  it("is not offered of a file's page", async () => {
    draw();
    await menu(/Scan/);

    expect(screen.getByRole("menu")).toBeInTheDocument();
    expect(copy()).toBeNull();
  });
});
