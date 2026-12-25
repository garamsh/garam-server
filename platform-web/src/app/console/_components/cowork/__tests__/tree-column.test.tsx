import { openMore } from "@garam/design/teams/context-menu.ts";
import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { delay, HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { CoworkRowActions } from "@/app/console/_components/cowork/row-actions";
import { ReportShellCowork } from "@/app/console/_components/cowork/report";
import { Toasts } from "@/app/console/_components/cowork/toasts";
import { HomePages } from "@/app/console/_components/cowork/home-pages";
import { CoworkColumn } from "@/app/console/_components/cowork/tree-column";
import { coworkEn as en } from "@/lib/messages/cowork.en";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { coworkPage } from "@/testing/mocks/cowork";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

const pushed = vi.hoisted(() => vi.fn());
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ refresh: () => {}, push: pushed }),
  usePathname: () => "/console/orgs/acme/cowork",
}));

const more = () => screen.getByRole("button", { name: en["cowork.w.rowMore"] });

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
  it("says who reaches it changes under a restricted page, with the way back", async () => {
    const moves: unknown[] = [];
    server.use(
      http.get(`${BASE}/nodes/p-private/sharing`, () =>
        HttpResponse.json({
          shares: [],
          recipients: [],
          listedOnly: true,
        }),
      ),
      http.post(`${BASE}/pages/p-plan/move`, async ({ request }) => {
        moves.push(await request.json());
        return HttpResponse.json(PLAN);
      }),
    );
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
    const user = userEvent.setup();
    const row = await screen.findByRole("treeitem", { name: /Plan/ });
    fireEvent.keyDown(row, { key: "ArrowRight", altKey: true });
    expect(
      await screen.findByText(en["cowork.w.moveChangesAccess"]),
    ).toBeInTheDocument();
    await user.click(
      screen.getByRole("button", { name: en["cowork.moveBack"] }),
    );

    await vi.waitFor(() => expect(moves).toHaveLength(2));
    expect(moves[0]).toMatchObject({ parent: "p-private" });
    expect(moves[1]).not.toHaveProperty("parent");
  });
});

describe("moving a page that keeps access of its own", () => {
  it.each([
    ["takes it from above", false],
    ["narrows itself too", true],
  ])(
    "says who reaches a page that %s changes once out from under a restricted one",
    async (_, listedOnly) => {
      // Once moved, nothing above narrows it, and the reads answer late.
      let moved = false;
      server.use(
        // The page above is not the mover's to read.
        http.get(`${BASE}/nodes/p-private/sharing`, () =>
          HttpResponse.json({}, { status: 403 }),
        ),
        http.get(`${BASE}/nodes/p-plan/sharing`, async () => {
          await delay(50);
          return HttpResponse.json({
            shares: [],
            recipients: [],
            listedOnly,
            ...(!moved && { listedAbove: "p-private" }),
          });
        }),
        http.post(`${BASE}/pages/p-plan/move`, () => {
          moved = true;
          return HttpResponse.json(PLAN);
        }),
      );
      render(
        <LocaleProvider locale="en">
          <ReportShellCowork
            org="acme"
            tree={[
              PRIVATE,
              {
                ...PLAN,
                parent: "p-private",
                access: { role: "manage", own: true },
              },
            ]}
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
      fireEvent.keyDown(
        await screen.findByRole("treeitem", { name: /Private/ }),
        { key: "ArrowRight" },
      );

      fireEvent.keyDown(await screen.findByRole("treeitem", { name: /Plan/ }), {
        key: "ArrowLeft",
        altKey: true,
      });

      expect(
        await screen.findByText(en["cowork.w.moveChangesAccess"]),
      ).toBeInTheDocument();
    },
  );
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
  it("opens the trash from its menu", async () => {
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[PLAN]}
          pins={[]}
          people={[]}
          teams={[]}
          timeZone="Asia/Seoul"
          mayWrite
        />
        <CoworkRowActions />
      </LocaleProvider>,
    );
    const user = userEvent.setup();

    await user.click(
      screen.getByRole("button", { name: en["cowork.w.rowMore"] }),
    );
    await user.click(
      screen.getByRole("menuitem", { name: en["cowork.w.trash"] }),
    );

    expect(pushed).toHaveBeenCalledWith("/console/orgs/acme/cowork/trash");
  });

  it("offers Cowork in a new tab from its menu", async () => {
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[PLAN]}
          pins={[]}
          people={[]}
          teams={[]}
          timeZone="Asia/Seoul"
          mayWrite
        />
        <CoworkRowActions />
      </LocaleProvider>,
    );

    await userEvent.click(
      screen.getByRole("button", { name: en["cowork.w.rowMore"] }),
    );

    const item = screen.getByRole("menuitem", {
      name: "Open in a new tab",
    });
    expect(item).toHaveAttribute("href", "/console/orgs/acme/cowork");
    expect(item).toHaveAttribute("target", "_blank");
  });

  it("opens the row's menu on a right click", async () => {
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[PLAN]}
          pins={[]}
          people={[]}
          teams={[]}
          timeZone="Asia/Seoul"
          mayWrite
        />
        <div data-testid="row" onContextMenu={openMore}>
          <CoworkRowActions />
        </div>
      </LocaleProvider>,
    );

    fireEvent.contextMenu(screen.getByTestId("row"));

    expect(
      await screen.findByRole("menuitem", { name: "Open in a new tab" }),
    ).toBeInTheDocument();
  });

  it("offers no new page to a caller who may not write", () => {
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[PLAN]}
          pins={[]}
          people={[]}
          teams={[]}
          timeZone="Asia/Seoul"
          mayWrite={false}
        />
        <CoworkRowActions />
      </LocaleProvider>,
    );

    expect(
      screen.getByRole("button", { name: en["cowork.w.rowMore"] }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: en["cowork.w.newPage"] }),
    ).toBeNull();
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

  it("offers it on the home's rows to whoever may edit", async () => {
    serve();
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[PARENT]}
          pins={[]}
          people={[]}
          teams={[]}
          timeZone="Asia/Seoul"
          mayWrite
        />
        <HomePages
          org="acme"
          pages={[
            PARENT,
            coworkPage({
              id: "p-read",
              title: "Read",
              access: { role: "view", own: false },
            }),
          ]}
        />
      </LocaleProvider>,
    );
    const user = userEvent.setup();
    const menus = screen.getAllByRole("button", {
      name: en["cowork.w.pageMenu"],
    });
    expect(menus).toHaveLength(1);
    await user.click(menus[0]);
    await user.click(
      screen.getByRole("menuitem", { name: en["cowork.w.toTrash"] }),
    );
    await vi.waitFor(() => expect(calls).toEqual(["trash"]));
  });
});

describe("drawers in the tree", () => {
  const drawer = coworkPage({
    id: "p-drawer",
    title: "Scans",
    position: "c",
    sheet: { properties: [], views: [], drawer: true },
  });
  const column = (drawers: boolean) =>
    render(
      <LocaleProvider locale="en">
        <ReportShellCowork
          org="acme"
          tree={[
            drawer,
            coworkPage({
              id: "p-file",
              title: "Receipt",
              kind: "file",
              parent: "p-drawer",
              file: { mediaType: "application/pdf", bytes: 9 },
            }),
          ]}
          pins={[]}
          drawers={drawers}
          people={[]}
          teams={[]}
          timeZone="Asia/Seoul"
          mayWrite
        />
        <CoworkRowActions />
        <CoworkColumn />
        <Toasts />
      </LocaleProvider>,
    );

  it("offers a new one only where the server keeps them", async () => {
    column(false);

    await screen.findByRole("treeitem", { name: /Scans/ });
    await userEvent.click(more());
    expect(
      screen.queryByRole("menuitem", { name: en["cowork.w.newDrawer"] }),
    ).toBeNull();
  });

  it("makes one and opens it", async () => {
    const made: unknown[] = [];
    server.use(
      http.post(`${BASE}/pages`, async ({ request }) => {
        made.push(await request.json());
        return HttpResponse.json({ ...drawer, id: "p-new" });
      }),
    );
    column(true);
    const user = userEvent.setup();

    await user.click(more());
    await user.click(
      await screen.findByRole("menuitem", { name: en["cowork.w.newDrawer"] }),
    );

    await vi.waitFor(() =>
      expect(pushed).toHaveBeenCalledWith("/console/orgs/acme/cowork/p-new"),
    );
    expect(made).toEqual([{ after: "p-drawer", drawer: true }]);
  });

  it("draws no row for a drawer's file", async () => {
    column(true);
    const user = userEvent.setup();

    const row = await screen.findByRole("treeitem", { name: /Scans/ });
    row.focus();
    await user.keyboard("{ArrowRight}");

    expect(screen.queryByRole("treeitem", { name: /Receipt/ })).toBeNull();
  });
});

describe("drawers in the tree", () => {
  const sheet = { properties: [], views: [] };
  const DRAWER = coworkPage({
    id: "p-drawer",
    title: "Scans",
    position: "c",
    access: { role: "manage", own: false },
    sheet: { ...sheet, drawer: true },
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
          drawers
          {...over}
        />
        <CoworkRowActions />
        <CoworkColumn />
        <Toasts />
      </LocaleProvider>,
    );
  const menu = async (name: RegExp) => {
    const row = await screen.findByRole("treeitem", { name });
    fireEvent.keyDown(row, { key: "F10", shiftKey: true });
  };
  const newDrawer = () =>
    screen.queryByRole("menuitem", { name: en["cowork.w.newDrawer"] });
  const toDrawer = () =>
    screen.queryByRole("menuitem", { name: en["cowork.w.makeDrawer"] });

  it("offers no new drawer to a caller who may not write", async () => {
    column({ mayWrite: false });
    await screen.findByRole("treeitem", { name: /Plan/ });
    await userEvent.click(more());

    expect(newDrawer()).toBeNull();
  });

  it("offers nothing of drawers where the server keeps none", async () => {
    column({ drawers: false });
    await menu(/Plan/);

    expect(await screen.findByRole("menu")).toBeInTheDocument();
    expect(toDrawer()).toBeNull();
    await userEvent.keyboard("{Escape}");
    await userEvent.click(more());
    expect(newDrawer()).toBeNull();
  });

  it("marks a page a drawer from its menu", async () => {
    const sent: unknown[] = [];
    server.use(
      http.get(`${BASE}/pages/p-plan`, () => HttpResponse.json(PLAN)),
      http.put(`${BASE}/pages/p-plan/sheet`, async ({ request }) => {
        sent.push(await request.json());
        return HttpResponse.json({
          ...PLAN,
          sheet: { ...sheet, drawer: true },
        });
      }),
    );
    column();
    await menu(/Plan/);
    await userEvent.click(toDrawer()!);

    await vi.waitFor(() =>
      expect(sent).toMatchObject([{ sheet: { drawer: true } }]),
    );
  });

  it("sends the files let go on a drawer's row, and says a folder is not", async () => {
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
      await screen.findByText(en["cowork.w.drawer.noFolders"]),
    ).toBeInTheDocument();
    await vi.waitFor(() =>
      expect(asked).toEqual([{ name: "a.txt", size: 3, parent: "p-drawer" }]),
    );
  });

  it("says why a page stayed a page", async () => {
    server.use(
      http.get(`${BASE}/pages/p-plan`, () => HttpResponse.json(PLAN)),
      http.put(`${BASE}/pages/p-plan/sheet`, () => HttpResponse.json(PLAN)),
    );
    column();
    await menu(/Plan/);
    await userEvent.click(toDrawer()!);

    expect(await screen.findByText(en["cowork.noDrawers"])).toBeInTheDocument();
  });

  it("says that only a page was made where the mark was lost", async () => {
    server.use(http.post(`${BASE}/pages`, () => HttpResponse.json(PLAN)));
    column();
    await screen.findByRole("treeitem", { name: /Plan/ });
    await userEvent.click(more());
    await userEvent.click(newDrawer()!);

    expect(
      await screen.findByText(en["cowork.pageNoDrawer"]),
    ).toBeInTheDocument();
  });

  it("says a drawer put inside a page is drawn as a page there", async () => {
    server.use(
      http.post(`${BASE}/pages/p-drawer/move`, () => HttpResponse.json(DRAWER)),
    );
    column();
    const row = await screen.findByRole("treeitem", { name: /Scans/ });
    fireEvent.keyDown(row, { key: "ArrowRight", altKey: true });

    expect(
      await screen.findByText(en["cowork.w.moved.nested"], { exact: false }),
    ).toBeInTheDocument();
  });
});
