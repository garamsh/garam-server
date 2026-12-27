import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { dropPorts } from "@/app/console/_components/cowork/ports";
import CoworkNodePage from "@/app/console/orgs/[org]/cowork/[node]/page";
import { ShellCoworkRead } from "@/app/console/_components/cowork/shell-cowork-read";
import CoworkHome from "@/app/console/orgs/[org]/cowork/page";
import { en } from "@/lib/messages/en";
import { answerCowork, coworkPage } from "@/testing/mocks/cowork";
import { answerTasks, coworkTask, ME } from "@/testing/mocks/cowork-tasks";
import { API_URL } from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
const router = vi.hoisted(() => ({ push: () => {}, refresh: () => {} }));
vi.mock("next/navigation", async () => ({
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
  useRouter: () => router,
  usePathname: () => "/console/orgs/acme/cowork/p-plan",
}));

const BASE = `${API_URL}/v1/orgs/acme/cowork`;
const PLAN = coworkPage({
  id: "p-plan",
  title: "Plan",
  body: "Ship it on Monday",
});
const TASK = coworkPage({
  id: "p-task",
  title: "Plan task",
  position: "b",
  properties: { assignee: ME },
});

const params = (node: string) => Promise.resolve({ org: "acme", node });

beforeEach(() => {
  // jsdom lays nothing out; the menus open where the caret is.
  const rect = new DOMRect();
  Range.prototype.getBoundingClientRect = () => rect;
  Range.prototype.getClientRects = () => [rect] as unknown as DOMRectList;
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    },
  );
});

// A port outlives its route, and would carry one test's pages into the next.
afterEach(() => dropPorts());

/** Draws one page's screen on a server that holds tasks. */
async function open() {
  answerCowork([PLAN, TASK]);
  answerTasks([]);
  server.use(
    http.get(`${BASE}/page-search`, () =>
      HttpResponse.json({ pages: [PLAN, TASK] }),
    ),
  );
  await renderServerComponent(
    CoworkNodePage({
      params: params("p-plan"),
      searchParams: Promise.resolve({}),
    }),
  );
  const line = await screen.findByText("Ship it on Monday");
  const user = userEvent.setup();
  await user.click(line);
  return user;
}

/** Sets a command in the line: jsdom types into no editable one. */
function command(typed: string) {
  const line = screen.getByRole("textbox", { name: "Text" });
  line.textContent = typed;
  const range = document.createRange();
  range.setStart(line.firstChild!, typed.length);
  getSelection()!.removeAllRanges();
  getSelection()!.addRange(range);
  fireEvent.input(line);
}

describe("tasks in Cowork", () => {
  it("asks for the tree and the top pages without the tasks", async () => {
    answerCowork([PLAN]);
    const asked: string[] = [];
    server.use(
      http.all(`${BASE}/*`, ({ request }) => {
        const url = new URL(request.url);
        if (/\/(page-tree|pages)$/.test(url.pathname)) {
          asked.push(
            `${url.pathname.split("/").at(-1)} ${url.searchParams.get("withoutTasks") ?? url.searchParams.get("recent")}`,
          );
        }
      }),
    );
    await ShellCoworkRead({ org: Promise.resolve("acme") });
    await renderServerComponent(
      CoworkHome({ params: Promise.resolve({ org: "acme" }) }),
    );

    expect(asked.sort()).toEqual([
      "page-tree true",
      "pages true",
      // The home's list of what changed last holds no task by itself.
      "pages true",
    ]);
  });

  it("offers to make a task on a page", async () => {
    await open();
    command("/");

    expect(
      await screen.findByRole("option", { name: "New task" }),
    ).toBeInTheDocument();
  });

  it("makes a task from a comment, naming the comment and not its words", async () => {
    answerCowork([PLAN]);
    answerTasks([]);
    const first = {
      id: "c-1",
      author: "grn:root/iam/user/bob",
      name: "Bob",
      bot: false,
      body: "Is Monday firm?",
      at: "2026-12-20T09:00:00Z",
    };
    const sent: unknown[] = [];
    server.use(
      http.get(`${BASE}/nodes/p-plan/comments`, () =>
        HttpResponse.json({
          comments: [first],
          threads: [{ id: "c-1", first, count: 1, lastAt: first.at }],
          version: 1,
          revision: 1,
        }),
      ),
      http.post(`${BASE}/tasks`, async ({ request }) => {
        sent.push(await request.json());
        return HttpResponse.json(
          coworkTask({ page: "p-made", title: "Is Monday firm?" }),
          { status: 201 },
        );
      }),
    );
    await renderServerComponent(
      CoworkNodePage({
        params: params("p-plan"),
        searchParams: Promise.resolve({ comment: "c-1" }),
      }),
    );
    const user = userEvent.setup();

    await user.click(
      await screen.findByRole("button", {
        name: en["cowork.comment.makeTask"],
      }),
    );
    // The comment's words are offered as the title, to be changed.
    expect(await screen.findByDisplayValue("Is Monday firm?")).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Send" }));

    await waitFor(() =>
      expect(sent).toEqual([
        expect.objectContaining({
          title: "Is Monday firm?",
          origin: "comment/p-plan/c-1",
        }),
      ]),
    );
    expect(JSON.stringify(sent)).not.toContain('"body"');
  });

  it("offers no task among the pages to link", async () => {
    const user = await open();
    await user.keyboard("{End} #Pla");

    await waitFor(() =>
      expect(screen.getByRole("option", { name: "Plan" })).toBeInTheDocument(),
    );
    expect(screen.queryByRole("option", { name: "Plan task" })).toBeNull();
  });

  it("offers no task where the palette picks a page", async () => {
    await open();
    command("/");
    fireEvent.click(await screen.findByRole("option", { name: "Link a page" }));
    const palette = await screen.findByRole("dialog");

    expect(within(palette).getByText("Plan")).toBeInTheDocument();
    expect(within(palette).queryByText("Plan task")).toBeNull();
  });
});
