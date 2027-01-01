import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { dropPorts } from "@/app/console/_components/cowork/ports";
import CoworkNodePage from "@/app/console/orgs/[org]/cowork/[node]/page";
import { ShellCoworkRead } from "@/app/console/_components/cowork/shell-cowork-read";
import CoworkHome from "@/app/console/orgs/[org]/cowork/page";
import { answerCowork, coworkPage } from "@/testing/mocks/cowork";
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
  properties: { assignee: "grn:root/iam/user/alice" },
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

/** Draws one page's screen beside a page that was a task. */
async function open() {
  answerCowork([PLAN, TASK]);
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

describe("a page that was a task, in Cowork", () => {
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
