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

import { useShellCowork } from "@/app/console/_components/cowork/report";
import { usePageActions } from "@/app/console/_components/page-actions";
import { dropPorts } from "@/app/console/_components/cowork/ports";
import CoworkNodePage from "@/app/console/orgs/[org]/cowork/[node]/page";
import { ShellCoworkRead } from "@/app/console/_components/cowork/shell-cowork-read";
import CoworkLayout from "@/app/console/orgs/[org]/cowork/layout";
import CoworkHome from "@/app/console/orgs/[org]/cowork/page";
import { consoleEn as en } from "@/lib/messages/console.en";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { answerCowork as answer, coworkPage } from "@/testing/mocks/cowork";
import { API_URL, answerPermissionChecks } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { askedBeside } from "@/testing/beside";
import { server } from "@/testing/setup";

const pushed = vi.hoisted(() => vi.fn());
const language = vi.hoisted(() => ({ value: "en" as "en" | "ko" }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => language.value,
}));
vi.mock("next/link", () => import("@/testing/next-link"));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", async () => ({
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => ({ refresh: () => {}, push: pushed }),
  usePathname: () => "/console/orgs/acme/cowork/p-plan",
}));

// Excalidraw draws on a real canvas element, which jsdom has none of, so
// the board is a stand-in: it reports its elements as it opens, as
// Excalidraw does, and draws a rectangle on a press.
// jsdom draws no text, so it has no `FontFace` to keep local.
vi.mock("@/lib/local-fonts", () => ({ keepFontsLocal: () => {} }));
vi.mock("@/app/console/_components/cowork/excalidraw-board", () => ({
  Excalidraw: ({
    initialData,
    onChange,
  }: {
    initialData: { elements: { id: string; version: number }[] };
    onChange: (elements: unknown[], state: object) => void;
  }) => {
    queueMicrotask(() => onChange(initialData.elements, {}));
    return (
      <button
        type="button"
        onClick={() =>
          onChange(
            [
              ...initialData.elements,
              {
                id: "e2",
                type: "ellipse",
                x: 10,
                y: 10,
                width: 30,
                height: 30,
                strokeColor: "#1e1e1e",
                backgroundColor: "transparent",
                strokeWidth: 2,
                opacity: 100,
                version: 1,
                isDeleted: false,
              },
            ],
            {},
          )
        }
      >
        Draw an ellipse
      </button>
    );
  },
}));

const BASE = `${API_URL}/v1/orgs/acme/cowork`;

type Page = ReturnType<typeof coworkPage>;

const MEMORY = coworkPage({
  id: "p-memory",
  title: ".memory",
  reserved: "memory",
});
const PLAN = coworkPage({
  id: "p-plan",
  title: "Launch plan",
  body: "Ship it on Monday",
});

const params = (node: string) => Promise.resolve({ org: "acme", node });

/** Renders one page's route and waits for the screen to read it. */
async function open(node: string) {
  await renderServerComponent(
    CoworkNodePage({
      params: params(node),
      searchParams: Promise.resolve({}),
    }),
  );
  await waitFor(() =>
    expect(screen.queryByText(en["console.loading"])).toBeNull(),
  );
}

beforeEach(() => {
  language.value = "en";
  pushed.mockClear();
});

afterEach(() => dropPorts());

/** The actions the palette would list, each as a button. */
function Listed() {
  return usePageActions().map((action) => (
    <button key={action.id} type="button" onClick={action.run}>
      {action.label}
    </button>
  ));
}

describe("the organization's Cowork home", () => {
  const shown = () =>
    renderServerComponent(
      CoworkHome({ params: Promise.resolve({ org: "acme" }) }),
    );

  it("lists the pages that changed last, each with the page above", async () => {
    answer([MEMORY, PLAN]);
    server.use(
      http.get(`${BASE}/pages`, ({ request }) =>
        HttpResponse.json({
          pages: new URL(request.url).searchParams.has("recent")
            ? [{ ...PLAN, parent: "p-up", parentTitle: "Meetings" }]
            : [],
        }),
      ),
    );
    await shown();

    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
      /^Recent$/,
    );
    expect(
      screen.getByRole("region", { name: /Today|Yesterday|Earlier|Past 7/ }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: /^Launch plan\s*Meetings/ }),
    ).toHaveAttribute("href", "/console/orgs/acme/cowork/p-plan");
    expect(screen.queryByRole("link", { name: /memory/ })).toBeNull();
  });

  it("says a refused read was refused, not that there is no page", async () => {
    answer([]);
    server.use(
      http.get(`${BASE}/pages`, () => problem(403, "permission_denied", "no")),
    );
    await shown();

    expect(screen.queryByText("No pages yet")).toBeNull();
    expect(
      screen.getByText("You can't view this organization's Cowork"),
    ).toBeInTheDocument();
  });
});

describe("the Cowork layout", () => {
  function Reported() {
    const reported = useShellCowork();
    return (
      <p>
        {reported
          ? `${reported.tree.length} pages, ${reported.pins.length} pinned, memory ${reported.memory}`
          : "nothing"}
      </p>
    );
  }

  // A layout that awaits holds the page's own reads until its reads end.
  it("lays the page out without waiting for the column's reads", () => {
    expect(
      CoworkLayout({
        children: null,
        params: new Promise<{ org: string }>(() => {}),
      }),
    ).not.toBeInstanceOf(Promise);
  });

  it("reports the tree, the pins and the bots' memory to the column", async () => {
    answer([MEMORY, PLAN]);
    const read = await ShellCoworkRead({ org: Promise.resolve("acme") });
    await renderServerComponent(
      Promise.resolve(
        <LocaleProvider locale="en">
          <Reported />
          {read}
        </LocaleProvider>,
      ),
    );

    expect(
      await screen.findByText("2 pages, 1 pinned, memory p-memory"),
    ).toBeInTheDocument();
  });
});

describe("the palette's new kinds", () => {
  async function lay() {
    const read = await ShellCoworkRead({ org: Promise.resolve("acme") });
    await renderServerComponent(
      Promise.resolve(
        <LocaleProvider locale="en">
          <Listed />
          {read}
        </LocaleProvider>,
      ),
    );
  }

  it.each([
    ["New canvas", "canvas"],
    ["New chat room", "chat_room"],
  ])("makes the %s after the last page at the top", async (label, kind) => {
    const sent: unknown[] = [];
    answer([MEMORY, PLAN]);
    server.use(
      http.post(`${BASE}/pages`, async ({ request }) => {
        sent.push(await request.json());
        return HttpResponse.json(coworkPage({ id: "p-made", title: "" }));
      }),
    );
    await lay();

    fireEvent.click(await screen.findByRole("button", { name: label }));

    await waitFor(() =>
      expect(pushed.mock.calls).toEqual([["/console/orgs/acme/cowork/p-made"]]),
    );
    expect(sent).toEqual([{ kind, after: "p-plan" }]);
  });

  it("lists neither for a caller who may not write", async () => {
    answer([PLAN]);
    server.use(answerPermissionChecks(() => "deny"));
    await lay();

    expect(screen.queryByRole("button", { name: "New canvas" })).toBeNull();
  });
});

/** Opens the page's ⋯ and answers the item called `name`. */
async function more(name: string) {
  const menu = await screen.findByRole("button", { name: "More" });
  fireEvent.keyDown(menu, { key: "Enter" });
  await screen.findByRole("menuitem", { name: /^Version history/ });
  return screen.queryByRole("menuitem", { name: new RegExp(`^${name}`) });
}

describe("a to-do", () => {
  it("is done from its status row, over the version read, and not from its ⋯", async () => {
    const todo = (status: string) =>
      coworkPage({
        id: "p-plan",
        title: "Launch plan",
        properties: { status },
      });
    const sent: unknown[] = [];
    answer([todo("doing")]);
    server.use(
      http.patch(`${BASE}/pages/p-plan/properties`, async ({ request }) => {
        sent.push(await request.json());
        return HttpResponse.json({ ...todo("done"), version: 2 });
      }),
    );
    await open("p-plan");

    expect(await more("Mark done")).toBeNull();
    fireEvent.keyDown(screen.getByRole("menu"), { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());

    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Doing" }));
    await user.click(await screen.findByRole("menuitem", { name: "Done" }));

    await screen.findByRole("button", { name: "Done" });
    expect(sent).toEqual([{ version: 1, properties: { status: "done" } }]);
  });
});

describe("a page on the shared screens", () => {
  it("is drawn while its tree is still being read", async () => {
    answer([PLAN]);
    server.use(
      http.get(`${BASE}/page-tree`, () => new Promise<never>(() => {})),
    );
    await open("p-plan");

    expect(await screen.findByText("Ship it on Monday")).toBeInTheDocument();
  });

  it("draws its title and lines, and writes a retitle over the version read", async () => {
    const sent: unknown[] = [];
    answer([PLAN]);
    server.use(
      http.patch(`${BASE}/pages/p-plan`, async ({ request }) => {
        sent.push(await request.json());
        return HttpResponse.json({ ...PLAN, version: 2 });
      }),
    );
    await open("p-plan");

    expect(await screen.findByText("Ship it on Monday")).toBeInTheDocument();
    // jsdom keeps no caret in an editable, so the words are set whole.
    const title = screen.getByRole("textbox", { name: "Title" });
    title.textContent = "Launch plan v2";
    fireEvent.input(title);

    await waitFor(
      () => expect(sent.at(-1)).toMatchObject({ title: "Launch plan v2" }),
      { timeout: 4000 },
    );
    expect(sent[0]).toMatchObject({ version: 1 });
  });

  it("edits nothing for a caller who may only view it", async () => {
    answer([{ ...PLAN, access: { role: "view", own: false } }]);
    server.use(answerPermissionChecks(() => "deny"));
    await open("p-plan");

    expect(await screen.findByText("Ship it on Monday")).toBeInTheDocument();
    expect(await more("(Favorite|Remove from favorites)")).toBeNull();
    fireEvent.keyDown(screen.getByRole("menu"), { key: "Escape" });
    fireEvent.click(screen.getByRole("button", { name: /^Share/ }));
    expect(screen.getByRole("button", { name: "Export" })).toBeVisible();
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    expect(screen.getByRole("textbox", { name: "Title" })).toHaveAttribute(
      "aria-readonly",
      "true",
    );
  });

  it("takes the pane to its edges", async () => {
    answer([PLAN]);
    await open("p-plan");

    const title = await screen.findByRole("textbox", { name: "Title" });
    expect(title.closest("[data-fill]")).not.toBeNull();
  });

  it("lists the views to a viewer, and shows the one picked", async () => {
    answer([{ ...PLAN, access: { role: "view", own: false } }]);
    server.use(answerPermissionChecks(() => "deny"));
    await open("p-plan");
    render(<Listed />);

    expect(screen.queryByRole("table")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Show as Table" }));

    expect(await screen.findByRole("table")).toBeInTheDocument();
  });

  it("offers no duplicate of a file page", async () => {
    answer([
      {
        ...PLAN,
        kind: "file",
        file: { mediaType: "application/pdf", bytes: 2048 },
      },
    ]);
    const made = vi.fn();
    server.use(
      http.post(`${BASE}/pages`, () => {
        made();
        return HttpResponse.json(PLAN);
      }),
    );
    await open("p-plan");

    fireEvent.keyDown(screen.getByRole("textbox", { name: "Title" }), {
      code: "KeyD",
      ctrlKey: true,
      altKey: true,
    });
    await new Promise((done) => setTimeout(done, 100));
    expect(made).not.toHaveBeenCalled();
  });

  it("marks a backlink with the kind of the page that links", async () => {
    answer([PLAN]);
    server.use(
      http.get(`${BASE}/pages/p-plan/backlinks`, () =>
        HttpResponse.json({
          pages: [
            coworkPage({ id: "p-board", title: "Board", kind: "canvas" }),
          ],
        }),
      ),
    );
    await open("p-plan");

    const link = await screen.findByRole("link", { name: "Board" });
    expect(link.querySelector(".lucide-pen-tool")).not.toBeNull();
  });

  it("says a page that is not there is not there", async () => {
    answer([]);

    await expect(
      CoworkNodePage({
        params: params("p-gone"),
        searchParams: Promise.resolve({}),
      }),
    ).rejects.toThrow("NEXT_NOT_FOUND");
  });
});

describe("a canvas page", () => {
  const board = (over: Partial<Page> = {}) =>
    coworkPage({ id: "p-board", title: "Board", kind: "canvas", ...over });

  const BOARD_BODY = [
    "garam-canvas 1",
    '# {"id":"p1","name":"Plan"}',
    '{"id":"e1","type":"rectangle","x":0,"y":0,"width":40,"height":20,"angle":0,"strokeColor":"#000000","backgroundColor":"transparent","strokeWidth":1,"opacity":100,"version":1,"isDeleted":false}',
  ].join("\n");

  it("draws a canvas page by page and edits no markdown body", async () => {
    const drawing = board({
      body: BOARD_BODY,
      access: { role: "view", own: false },
    });
    answer([drawing]);
    await open("p-board");

    expect(
      screen.getByRole("img", { name: "Page 1: Plan" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("textbox", { name: "Body" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Edit canvas" })).toBeNull();
  });

  it("edits a canvas in the console and saves it over the version it opened", async () => {
    const drawing = board({ body: BOARD_BODY, version: 4 });
    const sent: { version: number; body: string }[] = [];
    answer([drawing]);
    server.use(
      http.patch(`${BASE}/nodes/:node`, async ({ request }) => {
        sent.push((await request.json()) as { version: number; body: string });
        const body = sent[0].body.replace('"name":"Plan"', '"name":"Saved"');
        server.use(
          http.get(`${BASE}/pages/p-board`, () =>
            HttpResponse.json({ ...drawing, body, version: 5 }),
          ),
        );
        return HttpResponse.json({ ...drawing, version: 5 });
      }),
    );
    await open("p-board");

    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Edit canvas" }));
    const editor = screen.getByRole("region", { name: "Canvas editor" });
    expect(within(editor).getByRole("tab", { name: "Plan" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    const save = within(editor).getByRole("button", { name: "Save" });
    await user.click(
      await within(editor).findByRole("button", { name: "Draw an ellipse" }),
    );
    expect(save).toBeEnabled();
    expect(within(editor).getByText("Not saved yet.")).toBeInTheDocument();
    await user.click(save);

    await waitFor(() =>
      expect(
        screen.queryByRole("region", { name: "Canvas editor" }),
      ).toBeNull(),
    );
    expect(sent).toHaveLength(1);
    expect(sent[0].version).toBe(4);
    // What was saved is read before the editor closes.
    expect(screen.getByRole("img", { name: "Page 1: Saved" })).toBeVisible();
    const lines = sent[0].body.split("\n");
    expect(lines.slice(0, 3)).toEqual(BOARD_BODY.split("\n"));
    expect(JSON.parse(lines[3])).toMatchObject({ id: "e2", type: "ellipse" });
  });

  // What another writer keeps while the drawing is open, or before this
  // tab has read it, is merged with what is drawn here only where the
  // save names the reading that was drawn over.
  it.each([
    ["before the read behind the opening answers", true],
    ["while the editor is open", false],
  ])("saves over the version it drew, read anew %s", async (_, early) => {
    answer([board({ body: BOARD_BODY, version: 4 })]);
    const sent: { version: number }[] = [];
    server.use(
      http.patch(`${BASE}/nodes/:node`, async ({ request }) => {
        sent.push((await request.json()) as { version: number });
        return problem(409, "conflict", "the same lines changed");
      }),
    );
    const drawn = await CoworkNodePage({
      params: params("p-board"),
      searchParams: Promise.resolve({}),
    });
    let answered = () => {};
    const held = new Promise<void>((done) => void (answered = done));
    const later = () =>
      server.use(
        http.get(`${BASE}/pages/p-board`, async () => {
          await held;
          return HttpResponse.json(
            board({ title: "Redrawn", body: BOARD_BODY, version: 9 }),
          );
        }),
      );
    if (early) later();
    render(drawn);
    const user = userEvent.setup();
    await user.click(
      await screen.findByRole("button", { name: "Edit canvas" }),
    );
    if (!early) {
      later();
      fireEvent(document, new Event("visibilitychange"));
    }
    answered();
    await waitFor(() =>
      expect(screen.getByRole("textbox", { name: "Title" })).toHaveTextContent(
        "Redrawn",
      ),
    );

    const editor = screen.getByRole("region", { name: "Canvas editor" });
    await user.click(
      await within(editor).findByRole("button", { name: "Draw an ellipse" }),
    );
    await user.click(within(editor).getByRole("button", { name: "Save" }));

    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0].version).toBe(4);
  });

  it("saves nothing the board only opened, and keeps the editor where the save is refused", async () => {
    const drawing = board({ body: BOARD_BODY });
    answer([drawing]);
    server.use(
      http.patch(`${BASE}/nodes/:node`, () =>
        problem(409, "conflict", "the same lines changed"),
      ),
    );
    await open("p-board");

    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Edit canvas" }));
    const editor = screen.getByRole("region", { name: "Canvas editor" });
    const draw = await within(editor).findByRole("button", {
      name: "Draw an ellipse",
    });
    expect(within(editor).getByRole("button", { name: "Save" })).toBeDisabled();
    await user.click(draw);
    await user.click(within(editor).getByRole("button", { name: "Save" }));

    expect(await within(editor).findByRole("alert")).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Canvas editor" })).toBeVisible();
  });

  it("starts an empty canvas on one page, and adds a page", async () => {
    const drawing = board();
    answer([drawing]);
    await open("p-board");

    expect(screen.getByText("Nothing written yet.")).toBeInTheDocument();
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Edit canvas" }));
    const editor = screen.getByRole("region", { name: "Canvas editor" });
    expect(
      within(editor)
        .getAllByRole("tab")
        .map((tab) => tab.textContent),
    ).toEqual(["Page 1"]);
    await user.click(within(editor).getByRole("button", { name: "Add page" }));
    expect(within(editor).getByRole("tab", { name: "Page 2" })).toHaveAttribute(
      "aria-selected",
      "true",
    );
    expect(within(editor).getByRole("button", { name: "Save" })).toBeEnabled();
  });

  it("offers no template of a canvas", async () => {
    const drawing = board({ body: BOARD_BODY });
    answer([drawing]);
    await open("p-board");

    await userEvent.setup().click(screen.getByRole("button", { name: "More" }));

    expect(
      await screen.findByRole("menuitem", { name: /Version history/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("menuitem", { name: /Save as template/ }),
    ).toBeNull();
  });

  it("offers no editor for a canvas it cannot read, or one in the trash", async () => {
    const garbled = board({ body: "garam-canvas 1\nnot a page" });
    answer([garbled]);
    await open("p-board");
    expect(screen.getByRole("alert")).toHaveTextContent(
      "This canvas could not be read.",
    );
    expect(screen.queryByRole("button", { name: "Edit canvas" })).toBeNull();
    cleanup();

    const trashed = board({
      body: BOARD_BODY,
      trashedAt: "2026-12-20T09:00:00Z",
    });
    answer([trashed]);
    await open("p-board");
    expect(
      screen.getByRole("img", { name: "Page 1: Plan" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Edit canvas" })).toBeNull();
  });
});

describe("the reads of a page", () => {
  it("asks what links it while the page is still being read", async () => {
    answer([PLAN]);
    const beside = askedBeside(`${BASE}/pages/p-plan`, "/backlinks");

    await open("p-plan");

    expect(beside()).toBe(true);
  });
});

describe("the links to documents", () => {
  const prefetching = async (name: RegExp | string) =>
    screen.findByRole("link", { name });

  it("prefetch from the home only once pointed at", async () => {
    answer([PLAN]);
    await renderServerComponent(
      CoworkHome({ params: Promise.resolve({ org: "acme" }) }),
    );
    const link = await prefetching(/Launch plan/);
    expect(link).toHaveAttribute("data-prefetch", "false");

    fireEvent.mouseEnter(link);

    expect(link).toHaveAttribute("data-prefetch", "true");
  });

  it("do not prefetch a backlink on sight", async () => {
    answer([PLAN]);
    server.use(
      http.get(`${BASE}/pages/p-plan/backlinks`, () =>
        HttpResponse.json({
          pages: [coworkPage({ id: "p-board", title: "Board" })],
        }),
      ),
    );
    await open("p-plan");

    expect(await prefetching("Board")).toHaveAttribute(
      "data-prefetch",
      "false",
    );
  });
});
