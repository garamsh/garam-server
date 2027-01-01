import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import WorkPage from "@/app/console/orgs/[org]/work/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";

const locale = vi.hoisted(() => ({ now: "en" }));
vi.mock("@/lib/locale-server", () => ({ readLocale: async () => locale.now }));
vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/work",
}));

const sweeper = {
  id: "grn:acme/iam/bot/decl-sweeper",
  name: "sweeper",
  bot: true,
};
const runner = { id: "grn:acme/iam/bot/runner", name: "", bot: true };
const at = "2026-12-30T00:00:00Z";

const answer = (what: string, body: object) =>
  http.get(`${API_URL}/v1/orgs/acme/work/${what}`, () =>
    HttpResponse.json(body),
  );
const open = () =>
  renderServerComponent(
    WorkPage({ params: Promise.resolve({ org: "acme" }) }),
    { wrapper: TooltipProvider },
  );
const rowsOf = (table: string) =>
  within(screen.getByRole("table", { name: table }))
    .getAllByRole("row")
    .slice(1)
    .map((row) =>
      within(row)
        .getAllByRole("cell")
        .map((cell) => cell.textContent),
    );

describe("the Work screen", () => {
  beforeEach(() => {
    locale.now = "en";
    server.use(answer("waiting", { tasks: [] }), answer("bots", { bots: [] }));
  });

  it("names a task only where the server does, and never says why", async () => {
    server.use(
      answer("waiting", {
        tasks: [
          {
            bot: sweeper,
            at,
            said: "Which warehouse?",
            task: { id: "t1", title: "Count the parcels" },
          },
          { bot: runner, at },
          { bot: sweeper, at, task: { id: "t3", title: "", unreadable: true } },
        ],
      }),
    );
    await open();
    const rows = rowsOf("Waiting for a person");
    expect(rows.map((row) => row.slice(0, 3))).toEqual([
      ["sweeper", "Count the parcels", "Which warehouse?"],
      ["runner", "Not shared with you", ""],
      ["sweeper", "Could not be opened", ""],
    ]);
    expect(screen.getByRole("link", { name: "runner" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/agents/runner",
    );
  });

  it("shows every bot with its state and how much it finished", async () => {
    server.use(
      answer("bots", {
        bots: [
          {
            bot: sweeper,
            availability: { status: "True", reason: "Available" },
            finished: 12,
          },
          {
            bot: runner,
            provisioningState: "failed",
            runtimeState: "unknown",
            finished: 0,
          },
          { bot: { ...sweeper, name: "unjudged" }, finished: 1 },
        ],
      }),
    );
    await open();
    expect(rowsOf("Bots")).toEqual([
      ["sweeper", "On", "12"],
      ["runner", "Setup failed", "0"],
      ["unjudged", "Not checked", "1"],
    ]);
  });

  it("says that no one is being waited for, in both languages", async () => {
    await open();
    expect(screen.getByText("No one is being waited for.")).toBeInTheDocument();
    locale.now = "ko";
    await open();
    expect(screen.getByText("기다리는 일이 없습니다.")).toBeInTheDocument();
  });

  it("says a read that failed, and keeps the other list", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/work/waiting`, () =>
        problem(503, "unavailable", "no"),
      ),
      answer("bots", { bots: [{ bot: sweeper, finished: 3 }] }),
    );
    await open();
    expect(screen.getByRole("alert")).toHaveTextContent(
      "what waits for a person",
    );
    expect(screen.queryByText("No one is being waited for.")).toBeNull();
    expect(rowsOf("Bots")).toHaveLength(1);
  });

  it("says that an organization's tasks have not moved", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/work/waiting`, () =>
        problem(404, "not_found", "no"),
      ),
    );
    await open();
    expect(
      screen.getByText("This organization’s tasks have not moved here yet."),
    ).toBeInTheDocument();
  });

  it("reads on from where the page ended, and says where it could not", async () => {
    const asked: (string | null)[] = [];
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/work/waiting`, ({ request }) => {
        const token = new URL(request.url).searchParams.get("pageToken");
        asked.push(token);
        if (asked.length === 2) return problem(503, "unavailable", "no");
        return HttpResponse.json(
          token === null
            ? { tasks: [{ bot: sweeper, at }], nextPageToken: "a/b" }
            : token === "a/b"
              ? { tasks: [{ bot: runner, at }], nextPageToken: "c" }
              : { tasks: [{ bot: { ...runner, name: "last" }, at }] },
        );
      }),
    );
    await open();
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Show more" }));
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Couldn’t read more.",
    );
    await user.click(screen.getByRole("button", { name: "Show more" }));
    await waitFor(() => expect(rowsOf("Waiting for a person")).toHaveLength(2));
    expect(screen.queryByRole("alert")).toBeNull();
    await user.click(screen.getByRole("button", { name: "Show more" }));
    await waitFor(() =>
      expect(rowsOf("Waiting for a person").map(([first]) => first)).toEqual([
        "sweeper",
        "runner",
        "last",
      ]),
    );
    expect(asked).toEqual([null, "a/b", "a/b", "c"]);
    expect(screen.queryByRole("button", { name: "Show more" })).toBeNull();
  });
});
