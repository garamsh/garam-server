import {
  cleanup,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http, type JsonBodyType } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import CoworkNodePage from "@/app/console/orgs/[org]/cowork/[node]/page";
import CoworkLayout from "@/app/console/orgs/[org]/cowork/layout";
import CoworkHome from "@/app/console/orgs/[org]/cowork/page";
import { useShellCowork } from "@/app/console/_components/cowork/report";
import {
  changeCoworkBody,
  changeCoworkSchedule,
  changeCoworkTodo,
  publishCoworkNode,
  setCoworkShares,
} from "@/features/orgs/actions";
import { CoworkTree } from "@/app/console/_components/cowork/tree";
import { EditBody } from "@/app/console/orgs/[org]/cowork/_components/edit-body";
import { EditTodo } from "@/app/console/orgs/[org]/cowork/_components/edit-item";
import type { CoworkNode } from "@/features/orgs";
import { createCoworkNode } from "@/features/orgs/actions";
import { API_URL, answerPermissionChecks } from "@/testing/mocks/handlers";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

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
  useRouter: () => ({ refresh: () => {} }),
  usePathname: () => "/console/orgs/acme/cowork/n-meetings",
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

const ALICE = "grn:root/iam/user/alice";

const node = (
  id: string,
  path: string,
  type: string,
  extra: Record<string, unknown> = {},
) => {
  const names = path.split("/");
  return {
    id,
    path,
    parent: names.slice(0, -1).join("/"),
    name: names[names.length - 1],
    type,
    properties: {},
    author: ALICE,
    editor: ALICE,
    version: 1,
    size: 0,
    createdAt: "2026-12-13T09:00:00Z",
    changedAt: "2026-12-13T09:00:00Z",
    ...extra,
  };
};

const TRASH = node("n-trash", ".trash", "drawer", { reserved: "trash" });
const MEMORY = node("n-memory", ".memory", "drawer", { reserved: "memory" });
const RELEASE = node("n-release", "garam release", "drawer");
const MEETINGS = node("n-meetings", "garam release/Meetings", "drawer", {
  drawer: {
    defaultType: "chat_room",
    fields: [{ name: "Status", kind: "select", options: ["Done"] }],
  },
});
const SYNC = node("n-sync", "garam release/Meetings/Weekly sync", "page", {
  properties: { Status: "Done" },
});
const TEAM = node("n-team", "Team schedule", "schedule");

const denied = () => problem(403, "permission_denied", "no");

/** The Cowork reads of one organization, `children` by drawer path. */
function answer(
  children: Record<string, JsonBodyType | "denied">,
  nodes: Record<string, JsonBodyType> = {},
  sharing: JsonBodyType = { shares: [], recipients: [], listedOnly: false },
  comments: JsonBodyType[] = [],
  backlinks: Record<string, JsonBodyType[]> = {},
) {
  server.use(
    http.get(
      `${API_URL}/v1/orgs/acme/cowork/nodes/:node/backlinks`,
      ({ params }) =>
        HttpResponse.json({ nodes: backlinks[String(params.node)] ?? [] }),
    ),
    http.get(`${API_URL}/v1/orgs/acme`, () =>
      HttpResponse.json({
        grn: "grn:root/iam/org/acme",
        name: "Acme",
        createdAt: "2026-12-01T00:00:00Z",
      }),
    ),
    http.get(`${API_URL}/v1/orgs/acme/cowork/nodes`, ({ request }) => {
      const parent = new URL(request.url).searchParams.get("parent") ?? "";
      const list = children[parent] ?? { nodes: [] };
      return list === "denied" ? denied() : HttpResponse.json(list);
    }),
    http.get(`${API_URL}/v1/orgs/acme/cowork/nodes/:node`, ({ params }) => {
      const found = nodes[String(params.node)];
      return found ? HttpResponse.json(found) : problem(404, "not_found", "no");
    }),
    http.get(`${API_URL}/v1/orgs/acme/cowork/tree`, () =>
      HttpResponse.json({
        nodes: [TRASH, MEMORY, RELEASE, MEETINGS, SYNC, TEAM],
      }),
    ),
    http.get(`${API_URL}/v1/orgs/acme/cowork/pins`, () =>
      HttpResponse.json({ nodes: [SYNC] }),
    ),
    http.get(`${API_URL}/v1/orgs/acme/cowork/nodes/:node/sharing`, () =>
      HttpResponse.json(sharing),
    ),
    http.get(`${API_URL}/v1/orgs/acme/cowork/nodes/:node/comments`, () =>
      HttpResponse.json({ comments }),
    ),
    answerPermissionChecks(() => "allow"),
  );
}

beforeEach(() => {
  language.value = "en";
});

describe("the organization's Cowork", () => {
  it("opens on the root drawer's children as cards, without the trash or the memory", async () => {
    answer({ "": { nodes: [TRASH, MEMORY, RELEASE, TEAM] } });
    await renderServerComponent(
      CoworkHome({
        params: Promise.resolve({ org: "acme" }),
        searchParams: Promise.resolve({}),
      }),
    );

    // The count sits beside the title rather than in a sentence.
    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
      /^Acme\s*2$/,
    );
    expect(screen.getByRole("link", { name: /garam release/ })).toHaveAttribute(
      "href",
      "/console/orgs/acme/cowork/n-release",
    );
    expect(screen.getByRole("link", { name: /Team schedule/ })).toBeVisible();
    expect(screen.queryByText(".trash")).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Cards" })).toHaveAttribute(
      "aria-current",
      "true",
    );
    expect(screen.getByRole("button", { name: "New" })).toBeInTheDocument();
  });

  it("shows a drawer as a table with its fields, its default type and its depth", async () => {
    answer(
      { "garam release/Meetings": { nodes: [SYNC] } },
      { "n-meetings": MEETINGS },
    );
    await renderServerComponent(
      CoworkNodePage({
        params: Promise.resolve({ org: "acme", node: "n-meetings" }),
        searchParams: Promise.resolve({ view: "table" }),
      }),
    );

    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
      /^Meetings\s*1$/,
    );
    expect(screen.getByText("New items are Chat room")).toBeInTheDocument();
    const table = screen.getByRole("table");
    expect(
      within(table).getByRole("columnheader", { name: "Status" }),
    ).toBeInTheDocument();
    expect(within(table).getByRole("cell", { name: "Done" })).toBeVisible();
    const trail = screen.getByRole("navigation", { name: "Where this is" });
    expect(
      within(trail).getByRole("link", { name: "garam release" }),
    ).toHaveAttribute("href", "/console/orgs/acme/cowork/n-release");
  });

  const BOARD_BODY = [
    "garam-canvas 1",
    '# {"id":"p1","name":"Plan"}',
    '{"id":"e1","type":"rectangle","x":0,"y":0,"width":40,"height":20,"angle":0,"strokeColor":"#000000","backgroundColor":"transparent","strokeWidth":1,"opacity":100,"version":1,"isDeleted":false}',
  ].join("\n");

  it("draws a canvas page by page and edits no markdown body", async () => {
    const board = node("n-board", "Board", "canvas", { body: BOARD_BODY });
    answer({}, { "n-board": board });
    server.use(answerPermissionChecks(() => "deny"));
    await renderServerComponent(
      CoworkNodePage({
        params: Promise.resolve({ org: "acme", node: "n-board" }),
        searchParams: Promise.resolve({}),
      }),
    );

    expect(
      screen.getByRole("img", { name: "Page 1: Plan" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("textbox", { name: "Body" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Edit canvas" })).toBeNull();
  });

  it("edits a canvas in the console and saves it over the version it opened", async () => {
    const board = node("n-board", "Board", "canvas", {
      body: BOARD_BODY,
      version: 4,
    });
    const sent: { version: number; body: string }[] = [];
    answer({}, { "n-board": board });
    server.use(
      http.patch(
        `${API_URL}/v1/orgs/acme/cowork/nodes/:node`,
        async ({ request }) => {
          sent.push(
            (await request.json()) as { version: number; body: string },
          );
          return HttpResponse.json({ ...board, version: 5 });
        },
      ),
    );
    await renderServerComponent(
      CoworkNodePage({
        params: Promise.resolve({ org: "acme", node: "n-board" }),
        searchParams: Promise.resolve({}),
      }),
    );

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
    const board = node("n-board", "Board", "canvas", { body: BOARD_BODY });
    answer({}, { "n-board": board });
    server.use(
      http.patch(`${API_URL}/v1/orgs/acme/cowork/nodes/:node`, () =>
        problem(409, "conflict", "the same lines changed"),
      ),
    );
    await renderServerComponent(
      CoworkNodePage({
        params: Promise.resolve({ org: "acme", node: "n-board" }),
        searchParams: Promise.resolve({}),
      }),
    );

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
    const board = node("n-board", "Board", "canvas");
    answer({}, { "n-board": board });
    await renderServerComponent(
      CoworkNodePage({
        params: Promise.resolve({ org: "acme", node: "n-board" }),
        searchParams: Promise.resolve({}),
      }),
    );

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
    const garbled = node("n-garbled", "Garbled", "canvas", {
      body: "garam-canvas 1\nnot a page",
    });
    const trashed = node("n-old", ".trash/Old", "canvas", { body: BOARD_BODY });
    answer({}, { "n-garbled": garbled, "n-old": trashed });
    await renderServerComponent(
      CoworkNodePage({
        params: Promise.resolve({ org: "acme", node: "n-garbled" }),
        searchParams: Promise.resolve({}),
      }),
    );
    expect(screen.getByRole("alert")).toHaveTextContent(
      "This canvas could not be read.",
    );
    expect(screen.queryByRole("button", { name: "Edit canvas" })).toBeNull();
    cleanup();

    await renderServerComponent(
      CoworkNodePage({
        params: Promise.resolve({ org: "acme", node: "n-old" }),
        searchParams: Promise.resolve({}),
      }),
    );
    expect(
      screen.getByRole("img", { name: "Page 1: Plan" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Edit canvas" })).toBeNull();
  });

  it("offers every node type in the picker, the drawer's default chosen", async () => {
    answer(
      { "garam release/Meetings": { nodes: [SYNC] } },
      { "n-meetings": MEETINGS },
    );
    await renderServerComponent(
      CoworkNodePage({
        params: Promise.resolve({ org: "acme", node: "n-meetings" }),
        searchParams: Promise.resolve({}),
      }),
    );

    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "New" }));
    const picker = within(await screen.findByRole("alertdialog")).getByRole(
      "radiogroup",
    );
    const types = within(picker).getAllByRole("radio");
    expect(types.map((type) => type.textContent)).toEqual([
      expect.stringMatching(/^Drawer/),
      expect.stringMatching(/^Page/),
      expect.stringMatching(/^Chat room/),
      expect.stringMatching(/^Schedule/),
      expect.stringMatching(/^To-do/),
      expect.stringMatching(/^File/),
      expect.stringMatching(/^Canvas/),
    ]);
    expect(types[2]).toHaveAttribute("aria-checked", "true");
  });

  it("offers the first item in an empty drawer, in Korean", async () => {
    language.value = "ko";
    answer({ "garam release": { nodes: [] } }, { "n-release": RELEASE });
    await renderServerComponent(
      CoworkNodePage({
        params: Promise.resolve({ org: "acme", node: "n-release" }),
        searchParams: Promise.resolve({}),
      }),
      {
        wrapper: ({ children }) => (
          <LocaleProvider locale="ko">{children}</LocaleProvider>
        ),
      },
    );

    expect(screen.getByText("아직 비어 있습니다")).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "첫 항목 만들기" }),
    ).toBeInTheDocument();
    // Nothing to view, so no way to view it.
    expect(screen.queryByRole("navigation", { name: "보기" })).toBeNull();
  });

  it("lists the trash with where each came from, and Restore and Delete for good", async () => {
    const gone = node("n-old", ".trash/Old notes", "page", {
      trashedFrom: "garam release",
    });
    answer({ ".trash": { nodes: [gone] } }, { "n-trash": TRASH });
    await renderServerComponent(
      CoworkNodePage({
        params: Promise.resolve({ org: "acme", node: "n-trash" }),
        searchParams: Promise.resolve({}),
      }),
    );

    expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(
      /^Trash/,
    );
    expect(screen.getByRole("cell", { name: "garam release" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Restore" })).toBeVisible();
    expect(
      screen.getByRole("button", { name: "Delete for good" }),
    ).toBeVisible();
  });

  it("says a refused read was refused, not that the drawer is empty", async () => {
    answer({ "": "denied" });
    await renderServerComponent(
      CoworkHome({
        params: Promise.resolve({ org: "acme" }),
        searchParams: Promise.resolve({}),
      }),
    );

    expect(
      screen.getByText("You can't view this organization's Cowork"),
    ).toBeInTheDocument();
    expect(screen.queryByText("Nothing here yet")).not.toBeInTheDocument();
  });
});

describe("the Cowork layout", () => {
  function Probe() {
    const shell = useShellCowork();
    return (
      <p data-testid="probe">
        {shell
          ? `${shell.nodes.length}|${shell.pins.map((p) => p.name).join(",")}|${shell.mayWrite}`
          : "none"}
      </p>
    );
  }

  it("reports the tree and the pins to the list column, which draws them", async () => {
    answer({});
    await renderServerComponent(
      CoworkLayout({
        children: (
          <>
            <Probe />
            <CoworkTree orgName="Acme" />
          </>
        ),
        params: Promise.resolve({ org: "acme" }),
      }),
    );

    await waitFor(() =>
      expect(screen.getByTestId("probe")).toHaveTextContent(
        "6|Weekly sync|true",
      ),
    );
    const pinned = screen.getByRole("region", { name: "Pinned" });
    expect(
      within(pinned).getByRole("link", { name: "Weekly sync" }),
    ).toHaveAttribute("href", "/console/orgs/acme/cowork/n-sync");
    // The drawers down to the node on screen are open, and it is
    // marked.
    expect(screen.getByRole("link", { name: "Meetings" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(
      screen.getByRole("button", { name: "Add to Meetings" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Trash" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/cowork/n-trash",
    );
    // The bots' memory opens as the trash does, and is not a dead row.
    expect(screen.getByRole("link", { name: "Bot memory" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/cowork/n-memory",
    );
    expect(screen.getByRole("button", { name: "New" })).toBeInTheDocument();
    // Documents is no section: its documents are pages here (ADR-0300).
    expect(screen.queryByRole("link", { name: "Documents" })).toBeNull();
  });

  it("reports nothing where the tree was refused", async () => {
    answer({});
    server.use(http.get(`${API_URL}/v1/orgs/acme/cowork/tree`, () => denied()));
    await renderServerComponent(
      CoworkLayout({
        children: <Probe />,
        params: Promise.resolve({ org: "acme" }),
      }),
    );

    await waitFor(() =>
      expect(screen.getByTestId("probe")).toHaveTextContent("none"),
    );
  });
});

describe("schedules and to-dos (ADR-0294)", () => {
  const LOA = "grn:acme/iam/bot/loa";
  const SYNC_AT = node("n-weekly", "garam release/Weekly sync", "schedule", {
    schedule: { start: "2026-12-14T10:00:00Z", attendees: [ALICE, LOA] },
  });
  const SHIP = node("n-ship", "garam release/Ship", "todo", {
    todo: {
      assignee: ALICE,
      accountable: ALICE,
      status: "planned",
      due: "2026-12-17",
      runs: [],
    },
  });
  const REVIEW = node("n-review", "garam release/Review", "todo", {
    todo: {
      assignee: LOA,
      accountable: ALICE,
      status: "waiting",
      due: "2026-12-15",
      runs: [
        {
          bot: LOA,
          at: "2026-12-13T09:00:00Z",
          outcome: "failed",
          note: "The build broke",
        },
      ],
    },
  });

  function people() {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/cowork/my-schedule`, () =>
        HttpResponse.json({ nodes: [SYNC_AT] }),
      ),
      http.get(`${API_URL}/v1/orgs/acme/cowork/my-todos`, () =>
        HttpResponse.json({ nodes: [REVIEW, SHIP] }),
      ),
      http.get(`${API_URL}/v1/orgs/acme/registered-bots`, () =>
        HttpResponse.json({
          bots: [
            {
              grn: LOA,
              name: "Loa",
              state: "active",
              startedBy: "owner",
              owner: { grn: ALICE, name: "Alice" },
              createdAt: "2026-12-01T00:00:00Z",
            },
          ],
        }),
      ),
    );
  }

  it("lists the caller's schedule and to-dos on the home", async () => {
    answer({ "": { nodes: [RELEASE] } });
    people();
    await renderServerComponent(
      CoworkHome({
        params: Promise.resolve({ org: "acme" }),
        searchParams: Promise.resolve({}),
      }),
    );

    const schedule = screen.getByRole("region", { name: "My schedule" });
    expect(
      within(schedule).getByRole("link", { name: /Weekly sync/ }),
    ).toHaveAttribute("href", "/console/orgs/acme/cowork/n-weekly");
    const todos = within(screen.getByRole("region", { name: "My to-dos" }));
    const rows = todos.getAllByRole("link");
    expect(rows[0]).toHaveTextContent("Review");
    expect(rows[0]).toHaveTextContent("Waiting");
    expect(rows[1]).toHaveTextContent("Ship");
    expect(rows[1]).toHaveTextContent("You");
  });

  it("says a list it could not read rather than an empty one", async () => {
    answer({ "": { nodes: [RELEASE] } });
    people();
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/cowork/my-todos`, () => denied()),
    );
    await renderServerComponent(
      CoworkHome({
        params: Promise.resolve({ org: "acme" }),
        searchParams: Promise.resolve({}),
      }),
    );

    const todos = within(screen.getByRole("region", { name: "My to-dos" }));
    expect(todos.getByText("This could not be read just now.")).toBeVisible();
  });

  it("adds the fixed fields as columns, and lays to-dos out by status", async () => {
    answer(
      { "garam release": { nodes: [SYNC_AT, SHIP, REVIEW] } },
      { "n-release": RELEASE },
    );
    people();
    await renderServerComponent(
      CoworkNodePage({
        params: Promise.resolve({ org: "acme", node: "n-release" }),
        searchParams: Promise.resolve({ view: "table" }),
      }),
    );

    const table = within(screen.getByRole("table"));
    for (const column of ["Time", "Attendees", "Assignee", "Status", "Due"])
      expect(
        table.getByRole("columnheader", { name: column }),
      ).toBeInTheDocument();
    expect(table.getByRole("cell", { name: "You, Loa" })).toBeVisible();

    cleanup();
    await renderServerComponent(
      CoworkNodePage({
        params: Promise.resolve({ org: "acme", node: "n-release" }),
        searchParams: Promise.resolve({ view: "board" }),
      }),
    );
    expect(
      within(screen.getByRole("region", { name: "Waiting" })).getByRole(
        "link",
        { name: /Review/ },
      ),
    ).toBeVisible();
    expect(screen.getByRole("link", { name: "Board" })).toHaveAttribute(
      "aria-current",
      "true",
    );
  });

  it("shows a to-do's fields and its bot's runs, with Mark done", async () => {
    answer({}, { "n-review": REVIEW });
    people();
    await renderServerComponent(
      CoworkNodePage({
        params: Promise.resolve({ org: "acme", node: "n-review" }),
        searchParams: Promise.resolve({}),
      }),
    );

    const fields = within(screen.getByRole("region", { name: "To-do" }));
    expect(fields.getByText("Loa", { selector: "dd" })).toBeVisible();
    expect(fields.getByText("You", { selector: "dd" })).toBeVisible();
    const runs = within(fields.getByRole("list", { name: "Bot runs" }));
    expect(runs.getByText("The build broke")).toBeVisible();
    expect(runs.getByText("Failed")).toBeVisible();
    expect(screen.getByRole("button", { name: "Mark done" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Change to-do" })).toBeVisible();
  });

  it("the to-do editor holds the assignee accountable, bot or person alike", async () => {
    const user = userEvent.setup();
    render(
      <LocaleProvider locale="en">
        <EditTodo
          org="acme"
          node={{ id: "n-review", name: "Review", version: 1 }}
          todo={{
            assignee: LOA,
            accountable: ALICE,
            status: "waiting",
            due: "2026-12-15",
            runs: [],
          }}
          people={[
            { id: LOA, name: "Loa", bot: true, you: false },
            { id: ALICE, name: "You", bot: false, you: true },
          ]}
        />
      </LocaleProvider>,
    );
    await user.click(
      await screen.findByRole("button", { name: "Change to-do" }),
    );
    expect(screen.getByText("Accountable: Loa")).toBeVisible();
  });
});

describe("references (ADR-0298)", () => {
  const PLAN = node("n-plan", "garam release/Launch plan", "page", {
    body: `# Plan\nSee [Weekly sync](node:n-sync) with [@Alice](${"person:" + ALICE}).`,
  });

  it("draws a body's links and mentions as chips, and lists what links a page", async () => {
    answer({}, { "n-plan": PLAN }, undefined, undefined, { "n-plan": [SYNC] });
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/registered-bots`, () =>
        HttpResponse.json({ bots: [] }),
      ),
    );
    await renderServerComponent(
      CoworkNodePage({
        params: Promise.resolve({ org: "acme", node: "n-plan" }),
        searchParams: Promise.resolve({}),
      }),
    );

    const body = within(screen.getByRole("region", { name: "Body" }));
    expect(body.getByRole("link", { name: "# Weekly sync" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/cowork/n-sync",
    );
    expect(body.getByText(/^@/)).toBeVisible();
    const referenced = within(
      screen.getByRole("region", { name: "Referenced in" }),
    );
    expect(
      referenced.getByRole("link", { name: "# Weekly sync" }),
    ).toBeVisible();
  });

  it("links a page with # and mentions with @, and leaves # at a line's start a heading", async () => {
    const user = userEvent.setup();
    render(
      <LocaleProvider locale="en">
        <EditBody
          org="acme"
          id="n-plan"
          name="Launch plan"
          version={1}
          body=""
          nodes={[RELEASE, SYNC, PLAN] as CoworkNode[]}
          people={[{ id: ALICE, name: "Alice", bot: false, you: true }]}
        />
      </LocaleProvider>,
    );
    await user.click(await screen.findByRole("button", { name: "Edit" }));
    const box = await screen.findByRole("combobox", { name: "Body" });
    await user.type(box, "# ");
    expect(screen.queryByRole("listbox")).toBeNull();
    await user.type(box, "Hi{Enter}See #Wee");
    const pages = within(
      screen.getByRole("listbox", { name: "Link a page · #" }),
    );
    expect(pages.queryByRole("option", { name: /Launch plan/ })).toBeNull();
    await user.click(pages.getByRole("option", { name: /Weekly sync/ }));
    await user.type(box, "@Al");
    const named = within(screen.getByRole("listbox", { name: "Mention · @" }));
    await user.click(named.getByRole("option", { name: /Alice/ }));
    expect(box).toHaveValue(
      `# Hi\nSee [Weekly sync](node:n-sync) [@Alice](person:${ALICE}) `,
    );
  });
});

describe("a new page", () => {
  const MADE = node("n-new", "Launch plan", "page");

  function draft(type: string): FormData {
    const form = new FormData();
    form.set("org", "acme");
    form.set("parent", "");
    form.set("name", "Launch plan");
    form.set("type", type);
    return form;
  }

  it("opens on its own page with its body being written", async () => {
    server.use(
      http.post(`${API_URL}/v1/orgs/acme/cowork/nodes`, () =>
        HttpResponse.json(MADE, { status: 201 }),
      ),
    );

    await expect(
      createCoworkNode({ status: "idle" }, draft("page")),
    ).rejects.toThrow("NEXT_REDIRECT:/console/orgs/acme/cowork/n-new?edit");
  });

  it("opens every other type on its own page, as the desktop does", async () => {
    server.use(
      http.post(`${API_URL}/v1/orgs/acme/cowork/nodes`, () =>
        HttpResponse.json(MADE, { status: 201 }),
      ),
    );

    await expect(
      createCoworkNode({ status: "idle" }, draft("drawer")),
    ).rejects.toThrow("NEXT_REDIRECT:/console/orgs/acme/cowork/n-new");
  });

  it("opens the writing dialog on arrival and drops ?edit from the address", async () => {
    window.history.replaceState(
      null,
      "",
      "/console/orgs/acme/cowork/n-plan?edit",
    );
    render(
      <LocaleProvider locale="en">
        <EditBody
          org="acme"
          id="n-plan"
          name="Launch plan"
          version={1}
          body=""
          nodes={[RELEASE, SYNC, MADE] as CoworkNode[]}
          people={[]}
          writing
        />
      </LocaleProvider>,
    );

    expect(await screen.findByRole("combobox", { name: "Body" })).toBeVisible();
    expect(window.location.search).toBe("");
  });
});

describe("the body write", () => {
  it("keeps the body's line breaks as LF, as a form posts them CRLF", async () => {
    const sent: unknown[] = [];
    server.use(
      http.patch(
        `${API_URL}/v1/orgs/acme/cowork/nodes/:node`,
        async ({ request }) => {
          sent.push(await request.json());
          return HttpResponse.json(node("n-x", "x", "page"));
        },
      ),
    );
    const form = new FormData();
    for (const [key, value] of Object.entries({
      org: "acme",
      id: "n-x",
      version: "4",
      body: "# Goals\r\n\r\n- one\r\n- two",
    }))
      form.set(key, value);

    expect(await changeCoworkBody({ status: "idle" }, form)).toMatchObject({
      status: "done",
    });
    expect(sent).toEqual([{ version: 4, body: "# Goals\n\n- one\n- two" }]);
  });
});

describe("the schedule and to-do writes", () => {
  it("send the fields whole over the version read", async () => {
    const sent: unknown[] = [];
    server.use(
      http.patch(
        `${API_URL}/v1/orgs/acme/cowork/nodes/:node`,
        async ({ request }) => {
          sent.push(await request.json());
          return HttpResponse.json(node("n-x", "x", "todo"));
        },
      ),
    );
    const schedule = new FormData();
    for (const [key, value] of Object.entries({
      org: "acme",
      id: "n-weekly",
      version: "3",
      start: "2026-12-14T10:00:00.000Z",
      end: "",
      room: "",
    }))
      schedule.set(key, value);
    schedule.append("attendee", ALICE);
    schedule.append("attendee", ALICE);
    const todo = new FormData();
    for (const [key, value] of Object.entries({
      org: "acme",
      id: "n-ship",
      version: "2",
      assignee: "grn:acme/iam/bot/loa",
      accountable: ALICE,
      status: "done",
      due: "",
    }))
      todo.set(key, value);

    expect(
      await changeCoworkSchedule({ status: "idle" }, schedule),
    ).toMatchObject({ status: "done" });
    expect(await changeCoworkTodo({ status: "idle" }, todo)).toMatchObject({
      status: "done",
    });
    expect(sent).toEqual([
      {
        version: 3,
        schedule: { start: "2026-12-14T10:00:00.000Z", attendees: [ALICE] },
      },
      {
        version: 2,
        todo: {
          status: "done",
          assignee: "grn:acme/iam/bot/loa",
          accountable: ALICE,
        },
      },
    ]);
  });
});

describe("a page's Share, Publish and Export (screen 09)", () => {
  const BOB = "grn:root/iam/user/bob";
  const LOA = "grn:acme/iam/bot/loa";

  it("shows who it is shared with, its public link, Export and the comments", async () => {
    answer(
      {},
      { "n-sync": { ...SYNC, body: "## Steps" } },
      {
        listedOnly: false,
        shares: [
          {
            id: "s-1",
            recipient: BOB,
            name: "Bob",
            bot: false,
            role: "comment",
            by: ALICE,
            at: "2026-12-13T09:00:00Z",
          },
        ],
        publication: {
          token: "tok-123",
          by: ALICE,
          at: "2026-12-13T09:00:00Z",
        },
        recipients: [
          { id: BOB, name: "Bob", bot: false, org: "acme" },
          { id: LOA, name: "Loa", bot: true, org: "acme" },
        ],
      },
      [
        {
          id: "c-1",
          author: BOB,
          name: "Bob",
          bot: false,
          body: "Step 2 is missing",
          at: "2026-12-13T09:00:00Z",
        },
      ],
    );
    await renderServerComponent(
      CoworkNodePage({
        params: Promise.resolve({ org: "acme", node: "n-sync" }),
        searchParams: Promise.resolve({}),
      }),
    );

    expect(screen.getByRole("button", { name: "Share · 1" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Published" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Export" })).toBeVisible();
    const said = within(screen.getByRole("region", { name: "Comments" }));
    expect(said.getByText("Step 2 is missing")).toBeVisible();

    await userEvent.click(screen.getByRole("button", { name: "Share · 1" }));
    const dialog = within(await screen.findByRole("alertdialog"));
    expect(dialog.getByText("Bob")).toBeVisible();
    expect(
      dialog.getByRole("combobox", { name: "What Bob may do" }),
    ).toHaveValue("comment");
    expect(
      dialog.getByRole("option", { name: "Loa (bot)" }),
    ).toBeInTheDocument();
  });

  it("offers nothing to share on a drawer", async () => {
    answer(
      { "garam release/Meetings": { nodes: [SYNC] } },
      { "n-meetings": MEETINGS },
    );
    await renderServerComponent(
      CoworkNodePage({
        params: Promise.resolve({ org: "acme", node: "n-meetings" }),
        searchParams: Promise.resolve({}),
      }),
    );
    expect(screen.queryByRole("button", { name: /^Share/ })).toBeNull();
    expect(screen.queryByRole("button", { name: "Export" })).toBeNull();
  });

  it("sends who it is shared with as one list, and publishes", async () => {
    const sent: { method: string; body: unknown }[] = [];
    server.use(
      http.put(
        `${API_URL}/v1/orgs/acme/cowork/nodes/n-sync/sharing`,
        async ({ request }) => {
          sent.push({ method: "share", body: await request.json() });
          return HttpResponse.json({
            shares: [],
            recipients: [],
            listedOnly: false,
          });
        },
      ),
      http.put(
        `${API_URL}/v1/orgs/acme/cowork/nodes/n-sync/publication`,
        () => {
          sent.push({ method: "publish", body: null });
          return HttpResponse.json({
            token: "t",
            by: ALICE,
            at: "2026-12-13T09:00:00Z",
          });
        },
      ),
    );
    const share = new FormData();
    share.set("org", "acme");
    share.set("id", "n-sync");
    share.set("shares", JSON.stringify([{ recipient: LOA, role: "edit" }]));
    expect(await setCoworkShares({ status: "idle" }, share)).toMatchObject({
      status: "done",
    });
    const bad = new FormData();
    bad.set("org", "acme");
    bad.set("id", "n-sync");
    bad.set("shares", '[{"recipient":""}]');
    expect(await setCoworkShares({ status: "idle" }, bad)).toMatchObject({
      status: "error",
    });
    const publish = new FormData();
    publish.set("org", "acme");
    publish.set("id", "n-sync");
    expect(await publishCoworkNode({ status: "idle" }, publish)).toMatchObject({
      status: "done",
    });
    expect(sent).toEqual([
      {
        method: "share",
        body: { shares: [{ recipient: LOA, role: "edit", pageOnly: false }] },
      },
      { method: "publish", body: null },
    ]);
  });
});
