import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import AuditPage from "@/app/console/orgs/[org]/audit/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { renderServerComponent } from "@/testing/render";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

const router = vi.hoisted(() => ({ replace: vi.fn(), refresh: vi.fn() }));

vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => router,
  usePathname: () => "/console/orgs/acme/audit",
  useSearchParams: () => new URLSearchParams(),
}));

const LOG = `${API_URL}/v1/orgs/acme/access-log`;
const alice = "grn:root/iam/user/alice";

const line = (over: Record<string, unknown>) => ({
  id: "c1",
  at: "2026-05-02T12:00:00Z",
  who: { kind: "person", grn: alice, name: "Alice" },
  kind: "teams",
  event: "createGroup",
  item: { grn: "grn:acme/iam/group/g1", name: "Interns" },
  result: "allowed",
  undoable: false,
  ...over,
});

const page = (over: Record<string, unknown> = {}) => ({
  lines: [line({})],
  automaticCount: 0,
  deniedSince: "2020-01-01T00:00:00Z",
  openedWithheld: false,
  ...over,
});

/** The queries the log was asked with, in order. */
function answer(...bodies: Record<string, unknown>[]) {
  const asked: URLSearchParams[] = [];
  server.use(
    http.get(LOG, ({ request }) => {
      asked.push(new URL(request.url).searchParams);
      return HttpResponse.json(
        bodies[Math.min(asked.length, bodies.length) - 1],
      );
    }),
  );
  return asked;
}

function renderAudit(search: Record<string, string> = {}) {
  return renderServerComponent(
    AuditPage({
      params: Promise.resolve({ org: "acme" }),
      searchParams: Promise.resolve(search),
    }),
    { wrapper: TooltipProvider },
  );
}

const table = () => screen.getByRole("table", { name: "Access log" });

/** The table's row that holds `text`. */
function row(text: string) {
  const found = within(table()).getByText(text).closest("tr");
  if (!found) throw new Error(`no row with ${text}`);
  return found;
}

beforeEach(() => {
  router.replace.mockClear();
  router.refresh.mockClear();
});

describe("the access log", () => {
  it("ends a phone's line with the refusal, and today's by the clock", async () => {
    const at = new Date().toISOString();
    answer(page({ lines: [line({ at, result: "denied", count: 4 })] }));
    await renderAudit();

    const block = screen.getByRole("listitem");
    expect(block).toHaveTextContent("Interns, denied 4 times");
    expect(within(block).getByText(/^\d\d:\d\d$/)).toBeInTheDocument();
    expect(row("Interns")).toHaveTextContent(/Today at \d\d:\d\d/);
  });

  it("says each line in words, with who, what and the result", async () => {
    answer(
      page({
        lines: [
          line({
            who: {
              kind: "bot",
              grn: "grn:root/iam/bot/b1",
              name: "Ian",
            },
            owner: { grn: alice, name: "Alice" },
            event: "addGroupMember",
            member: { grn: "grn:root/iam/user/junho", name: "Junho" },
          }),
          line({
            id: "p2",
            kind: "documents",
            event: "iam:document.write",
            item: { grn: "grn:acme/iam/document/d1", name: "Refunds" },
            result: "denied",
            count: 4,
          }),
          line({
            id: "c3",
            kind: "members",
            event: "updateOrgMember",
            item: { grn: alice, name: "Harin" },
            after: { role: "admin" },
          }),
          line({
            id: "p4",
            kind: "organization",
            event: "iam:audit.read",
            item: { grn: "grn:acme/iam/org/acme" },
            result: "denied",
            count: 1,
          }),
        ],
      }),
    );
    await renderAudit();

    const added = row("Added Junho to a team");
    expect(added).toHaveTextContent("IanAlice’s bot");
    expect(added).toHaveTextContent("Interns");
    expect(added).toHaveTextContent("Allowed");
    expect(row("Edit document")).toHaveTextContent("Denied 4 times");
    expect(row("Changed role to Admin")).toHaveTextContent("Harin");
    expect(row("Read access log")).toHaveTextContent(/All of .*Denied$/);
    expect(table()).not.toHaveTextContent(/grn:|iam:|addGroupMember/);
    expect(
      screen.queryByRole("button", { name: /undo/i }),
    ).not.toBeInTheDocument();
  });

  it("says a kind or an event it does not know by a general name", async () => {
    answer(
      page({
        lines: [
          line({ id: "c1", event: "sealVault", item: undefined }),
          line({
            id: "c2",
            kind: "vaults",
            event: "openVault",
            who: { kind: "kiosk" },
            item: undefined,
          }),
        ],
      }),
    );
    await renderAudit();

    expect(row("Teams")).toHaveTextContent("Team");
    expect(row("Other activity")).toHaveTextContent("Not known");
    expect(table()).not.toHaveTextContent(/Vault|vaults|kiosk/);
  });

  it("says what garam's staff read, by what it is where it has no name", async () => {
    answer(
      page({
        lines: [
          line({
            who: { kind: "staff", name: "Kim Garam" },
            kind: "staff",
            event: "staff.read",
            item: {
              grn: "grn:acme/iam/task/0190f3a1-0000-7000-8000-000000c0ffee",
            },
          }),
        ],
      }),
    );
    await renderAudit();

    const read = row("Task (…c0ffee)");
    expect(read).toHaveTextContent("Kim Garam");
    expect(read).toHaveTextContent("Read as garam staff");
  });

  it("draws a connector call and an undone line", async () => {
    answer(
      page({
        lines: [
          line({
            id: "k1",
            kind: "connectors",
            event: "connection.call",
            item: { grn: "grn:acme/iam/instance/i1", name: "GitHub" },
            call: { tool: "list_issues", reads: true },
          }),
          line({
            id: "c2",
            undoneBy: {
              id: "c9",
              at: "2026-05-02T13:00:00Z",
              who: { kind: "person", name: "Sam" },
            },
          }),
        ],
      }),
    );
    await renderAudit();

    expect(row("Read through a connector")).toHaveTextContent("GitHub");
    expect(row("Read through a connector")).toHaveTextContent("list_issues");
    expect(row("Created team")).toHaveTextContent("Undone");
  });

  it("says of a call the tool, who allowed it and how it ended", async () => {
    const call = (id: string, said: object) =>
      line({
        id,
        kind: "connectors",
        event: "connection.call",
        item: { grn: `grn:acme/iam/instance/${id}`, name: id },
        call: { tool: "create_issue", ...said },
      });
    answer(
      page({
        lines: [
          call("allowed", {
            allowedBy: { grn: "grn:root/iam/user/sam", name: "Sam" },
            state: "done",
          }),
          call("nameless", {
            allowedBy: { grn: "grn:root/iam/user/gone" },
            state: "unclear",
          }),
          call("newer", { state: "some_later_state" }),
        ],
      }),
    );
    await renderAudit();

    // The cell's title is the whole of it, for a width that cuts it.
    expect(
      within(table()).getByTitle("allowed, create_issue, Allowed by Sam, Done"),
    ).toBeInTheDocument();
    expect(
      within(table()).getByTitle(
        "nameless, create_issue, Allowed by Someone, Not known",
      ),
    ).toBeInTheDocument();
    expect(
      within(table()).getByTitle("newer, create_issue"),
    ).toBeInTheDocument();
  });

  it("asks garam what the address says, and nothing it cannot take", async () => {
    const asked = answer(page());
    await renderAudit({
      who: alice,
      whoKind: "bot",
      kind: "teams,rules,nonsense",
      result: "denied",
      q: "re",
      automatic: "1",
      from: "2026-05-01",
      to: "2026-05-02",
    });

    const [query] = asked;
    expect(query?.getAll("who")).toEqual([alice]);
    expect(query?.get("whoKind")).toBe("bot");
    expect(query?.getAll("kind")).toEqual(["teams", "rules"]);
    expect(query?.get("result")).toBe("denied");
    expect(query?.get("q")).toBe("re");
    expect(query?.get("automatic")).toBe("true");
    expect(query?.get("from")).toBe("2026-05-01T00:00:00.000Z");
    expect(query?.get("to")).toBe("2026-05-03T00:00:00.000Z");
  });

  it("asks for a week by saying nothing, without a one-letter search", async () => {
    const asked = answer(page());
    await renderAudit({ q: "a" });

    expect([...(asked[0]?.keys() ?? [])]).toEqual([]);
  });

  it("reads further back with the same question and the token", async () => {
    const asked = answer(
      page({ nextPageToken: "t1" }),
      page({
        lines: [line({ id: "c2", event: "deleteGroup" })],
        deniedIncomplete: true,
      }),
    );
    await renderAudit({ days: "30" });
    await userEvent.click(screen.getByRole("button", { name: "Show older" }));

    expect(await within(table()).findByText("Deleted a team")).toBeVisible();
    expect(within(table()).getByText("Created team")).toBeVisible();
    expect(asked[1]?.get("pageToken")).toBe("t1");
    expect(asked[1]?.get("from")).toBe(asked[0]?.get("from"));
    expect(
      screen.getByText("Some denied events may be missing."),
    ).toBeVisible();
    expect(
      screen.queryByRole("button", { name: "Show older" }),
    ).not.toBeInTheDocument();
  });

  it("starts over where the token no longer reads", async () => {
    answer(page({ nextPageToken: "t1" }));
    await renderAudit();
    server.use(http.get(LOG, () => problem(400, "invalid", "token")));
    await userEvent.click(screen.getByRole("button", { name: "Show older" }));

    await vi.waitFor(() => expect(router.refresh).toHaveBeenCalled());
  });

  it("moves the address for a filter, and clears them", async () => {
    answer(page());
    await renderAudit({ result: "denied" });
    const user = userEvent.setup();

    await user.click(screen.getByRole("button", { name: "Event" }));
    await user.click(screen.getByRole("checkbox", { name: "Rules" }));
    await user.click(screen.getByRole("button", { name: "Apply" }));
    expect(router.replace).toHaveBeenLastCalledWith(
      "/console/orgs/acme/audit?kind=rules&result=denied",
      { scroll: false },
    );

    await user.click(screen.getByRole("button", { name: "Clear filters" }));
    expect(router.replace).toHaveBeenLastCalledWith(
      "/console/orgs/acme/audit",
      { scroll: false },
    );
  });

  it("offers each person and their bots to narrow to", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/registered-bots`, () =>
        HttpResponse.json({
          bots: [
            {
              grn: "grn:root/iam/bot/b1",
              name: "Ian",
              state: "active",
              owner: { grn: alice, name: "Alice" },
              createdAt: "2026-01-01T00:00:00Z",
            },
          ],
        }),
      ),
    );
    answer(page());
    await renderAudit();
    const user = userEvent.setup();

    await user.click(screen.getByRole("button", { name: "User" }));
    expect(screen.getByText("Person, 1 bot")).toBeVisible();
    await user.click(screen.getByRole("checkbox", { name: /^Ian/ }));
    await user.click(screen.getByRole("button", { name: "Apply" }));

    expect(router.replace).toHaveBeenLastCalledWith(
      `/console/orgs/acme/audit?who=${encodeURIComponent("grn:root/iam/bot/b1")}`,
      { scroll: false },
    );
  });

  it("counts the automatic lines and shows them when asked", async () => {
    answer(page({ automaticCount: 14 }));
    await renderAudit();

    expect(screen.getByText("14 automatic events hidden")).toBeVisible();
    await userEvent.click(screen.getByRole("button", { name: "Show" }));
    expect(router.replace).toHaveBeenLastCalledWith(
      "/console/orgs/acme/audit?automatic=1",
      { scroll: false },
    );
  });

  it("says that old refusals are gone only where the period reaches them", async () => {
    const since = new Date(Date.now() - 90 * 86_400_000).toISOString();
    answer(page({ deniedSince: since }));
    await renderAudit({ from: "2020-01-01" });

    expect(screen.getByText(/are no longer kept/)).toBeVisible();
  });

  it("does not say so of a young organization", async () => {
    const since = new Date(Date.now() - 86_400_000).toISOString();
    answer(page({ deniedSince: since }));
    await renderAudit();

    expect(screen.queryByText(/are no longer kept/)).not.toBeInTheDocument();
  });

  it("says what is left out", async () => {
    answer(page({ openedWithheld: true, qHasMore: true, lines: [] }));
    await renderAudit({ q: "re" });

    expect(
      screen.getByText("Openings of members’ bots aren’t shown to you."),
    ).toBeVisible();
    expect(screen.getByText(/More names match/)).toBeVisible();
    expect(screen.getByText("Nothing matches these filters.")).toBeVisible();
  });

  it.each([
    [403, "You can't view this organization's access log."],
    [503, /access log/],
  ])("says a refused or unanswered log as that (%i)", async (status, said) => {
    server.use(http.get(LOG, () => problem(status, "denied", "no")));
    await renderAudit();

    expect(screen.getByRole("alert")).toHaveTextContent(said);
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Show older" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByText("Nothing recorded in this period."),
    ).not.toBeInTheDocument();
  });
});
