import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import CoworkNodePage from "@/app/console/orgs/[org]/cowork/[node]/page";
import CoworkLayout from "@/app/console/orgs/[org]/cowork/layout";
import CoworkHome from "@/app/console/orgs/[org]/cowork/page";
import { answerCowork, coworkPage } from "@/testing/mocks/cowork";
import { answerTasks, ME } from "@/testing/mocks/cowork-tasks";
import { API_URL } from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
const router = vi.hoisted(() => ({ push: () => {}, refresh: () => {} }));
vi.mock("next/navigation", () => ({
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

/** Draws one page's screen on a server that holds tasks. */
async function open() {
  answerCowork([PLAN, TASK]);
  answerTasks([]);
  server.use(
    http.get(`${BASE}/page-search`, () =>
      HttpResponse.json({ pages: [PLAN, TASK] }),
    ),
  );
  await renderServerComponent(CoworkNodePage({ params: params("p-plan") }));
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
            `${url.pathname.split("/").at(-1)} ${url.searchParams.get("withoutTasks")}`,
          );
        }
      }),
    );
    await CoworkLayout({ children: null, params: params("p-plan") });
    await renderServerComponent(
      CoworkHome({ params: Promise.resolve({ org: "acme" }) }),
    );

    expect(asked.sort()).toEqual([
      "page-tree true",
      "pages true",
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
