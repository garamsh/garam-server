import {
  cleanup,
  fireEvent,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { useShellCowork } from "@/app/console/_components/cowork/report";
import CoworkNodePage from "@/app/console/orgs/[org]/cowork/[node]/page";
import CoworkLayout from "@/app/console/orgs/[org]/cowork/layout";
import CoworkHome from "@/app/console/orgs/[org]/cowork/page";
import { consoleEn as en } from "@/lib/messages/console.en";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { coworkPage } from "@/testing/mocks/cowork";
import { API_URL, answerPermissionChecks } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

const language = vi.hoisted(() => ({ value: "en" as "en" | "ko" }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => language.value,
}));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => ({ refresh: () => {}, push: () => {} }),
  usePathname: () => "/console/orgs/acme/cowork/p-plan",
}));

// Excalidraw draws on a real canvas element, which jsdom has none of, so
// the board is a stand-in: it reports its elements as it opens, as
// Excalidraw does, and draws a rectangle on a press.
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

/** The Cowork reads of one organization over these pages. */
function answer(pages: Page[]) {
  const listed = pages.map((page) => ({ ...page, body: undefined }));
  server.use(
    http.get(`${API_URL}/v1/orgs/acme`, () =>
      HttpResponse.json({
        grn: "grn:root/iam/org/acme",
        name: "Acme",
        createdAt: "2026-12-01T00:00:00Z",
      }),
    ),
    http.get(`${BASE}/page-tree`, () => HttpResponse.json({ pages: listed })),
    http.get(`${BASE}/pinned-pages`, () =>
      HttpResponse.json({ pages: listed.filter((p) => p.id === "p-plan") }),
    ),
    http.get(`${BASE}/pages`, ({ request }) => {
      const parent = new URL(request.url).searchParams.get("parent");
      return HttpResponse.json({
        pages: listed.filter((p) => (p.parent ?? null) === parent),
      });
    }),
    http.get(`${BASE}/pages/:id`, ({ params }) => {
      const found = pages.find((p) => p.id === params.id);
      return found ? HttpResponse.json(found) : problem(404, "not_found", "no");
    }),
    http.get(`${BASE}/pages/:id/backlinks`, () =>
      HttpResponse.json({ pages: [] }),
    ),
    http.get(`${BASE}/nodes/:id/sharing`, () =>
      HttpResponse.json({ shares: [], recipients: [], listedOnly: false }),
    ),
    http.get(`${BASE}/nodes/:id/comments`, () =>
      HttpResponse.json({ comments: [] }),
    ),
    answerPermissionChecks(() => "allow"),
  );
}

const params = (node: string) => Promise.resolve({ org: "acme", node });

/** Renders one page's route and waits for the screen to read it. */
async function open(node: string) {
  await renderServerComponent(CoworkNodePage({ params: params(node) }));
  await waitFor(() =>
    expect(screen.queryByText(en["console.loading"])).toBeNull(),
  );
}

beforeEach(() => {
  language.value = "en";
});

describe("the organization's Cowork home", () => {
  it("lists the pages at the top, without the bots' memory", async () => {
    answer([MEMORY, PLAN]);
    await renderServerComponent(
      CoworkHome({ params: Promise.resolve({ org: "acme" }) }),
    );

    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
      /^Acme\s*1$/,
    );
    expect(screen.getByRole("link", { name: "Launch plan" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/cowork/p-plan",
    );
    expect(screen.queryByRole("link", { name: ".memory" })).toBeNull();
  });

  it("says a refused read was refused, not that there is no page", async () => {
    answer([]);
    server.use(
      http.get(`${BASE}/pages`, () => problem(403, "permission_denied", "no")),
    );
    await renderServerComponent(
      CoworkHome({ params: Promise.resolve({ org: "acme" }) }),
    );

    expect(screen.queryByText("No pages yet.")).toBeNull();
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

  it("reports the tree, the pins and the bots' memory to the column", async () => {
    answer([MEMORY, PLAN]);
    const layout = await CoworkLayout({
      children: <Reported />,
      params: Promise.resolve({ org: "acme" }),
    });
    await renderServerComponent(
      Promise.resolve(<LocaleProvider locale="en">{layout}</LocaleProvider>),
    );

    expect(
      await screen.findByText("2 pages, 1 pinned, memory p-memory"),
    ).toBeInTheDocument();
  });
});

describe("a page on the shared screens", () => {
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
    answer([PLAN]);
    server.use(answerPermissionChecks(() => "deny"));
    await open("p-plan");

    expect(await screen.findByText("Ship it on Monday")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Pin" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Unpin" })).toBeNull();
    expect(screen.getByRole("textbox", { name: "Title" })).toHaveAttribute(
      "aria-readonly",
      "true",
    );
  });

  it("says a page that is not there is not there", async () => {
    answer([]);

    await expect(CoworkNodePage({ params: params("p-gone") })).rejects.toThrow(
      "NEXT_NOT_FOUND",
    );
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
    const drawing = board({ body: BOARD_BODY });
    answer([drawing]);
    server.use(answerPermissionChecks(() => "deny"));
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
    const lines = sent[0].body.split("\n");
    expect(lines.slice(0, 3)).toEqual(BOARD_BODY.split("\n"));
    expect(JSON.parse(lines[3])).toMatchObject({ id: "e2", type: "ellipse" });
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
