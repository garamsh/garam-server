import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http, type JsonBodyType } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import CoworkNodePage from "@/app/console/orgs/[org]/cowork/[node]/page";
import CoworkLayout from "@/app/console/orgs/[org]/cowork/layout";
import CoworkHome from "@/app/console/orgs/[org]/cowork/page";
import { useShellCowork } from "@/app/console/_components/cowork/report";
import { CoworkTree } from "@/app/console/_components/cowork/tree";
import { API_URL, answerPermissionChecks } from "@/testing/mocks/handlers";
import { LocaleProvider } from "@/lib/messages/locale-context";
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
  useRouter: () => ({ refresh: () => {} }),
  usePathname: () => "/console/orgs/acme/cowork/n-meetings",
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

const denied = () =>
  HttpResponse.json(
    { kind: "permission_denied", message: "no" },
    { status: 403 },
  );

/** The Cowork reads of one organization, `children` by drawer path. */
function answer(
  children: Record<string, JsonBodyType | "denied">,
  nodes: Record<string, JsonBodyType> = {},
) {
  server.use(
    http.get(`${API_URL}/orgs/acme`, () =>
      HttpResponse.json({
        grn: "grn:root/iam/org/acme",
        name: "Acme",
        createdAt: "2026-12-01T00:00:00Z",
      }),
    ),
    http.get(`${API_URL}/orgs/acme/cowork/nodes`, ({ request }) => {
      const parent = new URL(request.url).searchParams.get("parent") ?? "";
      const list = children[parent] ?? { nodes: [] };
      return list === "denied" ? denied() : HttpResponse.json(list);
    }),
    http.get(`${API_URL}/orgs/acme/cowork/nodes/:node`, ({ params }) => {
      const found = nodes[String(params.node)];
      return found
        ? HttpResponse.json(found)
        : HttpResponse.json(
            { kind: "not_found", message: "no" },
            { status: 404 },
          );
    }),
    http.get(`${API_URL}/orgs/acme/cowork/tree`, () =>
      HttpResponse.json({
        nodes: [TRASH, MEMORY, RELEASE, MEETINGS, SYNC, TEAM],
      }),
    ),
    http.get(`${API_URL}/orgs/acme/cowork/pins`, () =>
      HttpResponse.json({ nodes: [SYNC] }),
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

    expect(screen.getByRole("heading", { name: "Acme" })).toBeInTheDocument();
    expect(screen.getByText("Items: 2")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /garam release/ })).toHaveAttribute(
      "href",
      "/console/orgs/acme/cowork/n-release",
    );
    expect(screen.getByRole("link", { name: /Team schedule/ })).toBeVisible();
    expect(screen.queryByText(".trash")).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Cards" })).toHaveAttribute(
      "aria-current",
      "page",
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

    expect(
      screen.getByRole("heading", { name: "Meetings" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText("Items: 1 · new items are Chat room · depth 2 / 3"),
    ).toBeInTheDocument();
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

    expect(
      screen.getByText("이 서랍은 아직 비어 있습니다."),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "첫 항목 만들기" }),
    ).toBeInTheDocument();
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

    expect(screen.getByRole("heading", { name: "Trash" })).toBeInTheDocument();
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
    expect(
      screen.queryByText("Nothing in this drawer yet."),
    ).not.toBeInTheDocument();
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
            <CoworkTree
              orgName="Acme"
              documentsHref="/console/orgs/acme/documents"
            />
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
    expect(screen.getByText("Stored on garamsh server")).toBeVisible();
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
    expect(screen.getByText("Bot memory")).toBeVisible();
    expect(screen.queryByRole("link", { name: /Bot memory/ })).toBeNull();
    expect(screen.getByRole("button", { name: "New" })).toBeInTheDocument();
    // Documents, which the menu no longer lists, opens from the foot.
    expect(screen.getByRole("link", { name: "Documents" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/documents",
    );
  });

  it("reports nothing where the tree was refused", async () => {
    answer({});
    server.use(http.get(`${API_URL}/orgs/acme/cowork/tree`, () => denied()));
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
