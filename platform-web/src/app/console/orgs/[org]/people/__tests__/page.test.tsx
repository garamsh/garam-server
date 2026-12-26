import { screen, within } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import PeoplePage from "@/app/console/orgs/[org]/people/page";
import { renderServerComponent } from "@/testing/render";
import {
  API_URL,
  aliceMembership,
  answerPermissionChecks,
  reportedAgent,
} from "@/testing/mocks/handlers";

const reportedAgentGrn = reportedAgent.grn;
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

const language = vi.hoisted(() => ({ value: "en" as "en" | "ko" }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => language.value,
}));
vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
}));

const render = (kind?: string) =>
  renderServerComponent(
    PeoplePage({
      params: Promise.resolve({ org: "acme" }),
      searchParams: Promise.resolve({ kind }),
    }),
  );

describe("the People directory", () => {
  it("lists the people and the bots, each linked to their page", async () => {
    language.value = "en";
    await render();

    const list = screen.getByRole("list");
    const person = within(list).getAllByRole("link")[0];
    expect(person).toHaveAttribute(
      "href",
      expect.stringMatching(/^\/console\/orgs\/acme\/people\//),
    );
    expect(
      within(list)
        .getAllByRole("link")
        .some((link) =>
          link.getAttribute("href")?.startsWith("/console/orgs/acme/agents/"),
        ),
    ).toBe(true);
    expect(within(list).getByText("Bot")).toBeInTheDocument();
  });

  it("lists a registered bot among the bots with its owner, opening the profile every member reads (ADR-0309)", async () => {
    language.value = "en";
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/registered-bots`, () =>
        HttpResponse.json({
          bots: [
            {
              grn: "grn:acme/iam/bot/rex",
              name: "Rex",
              state: "active",
              startedBy: "owner",
              owner: { grn: "grn:root/iam/user/ada", name: "Ada" },
              look: { color: "teal", head: "hardhat" },
              createdAt: "2026-12-01T00:00:00Z",
            },
          ],
        }),
      ),
    );
    await render("bots");

    const list = screen.getByRole("list");
    expect(within(list).getByRole("link", { name: "Rex" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/agents?bot=rex",
    );
    // The character its owner chose, on its own mark.
    expect(
      list.querySelectorAll('[data-layer="head-hardhat"]').length,
    ).toBeGreaterThan(0);
    expect(within(list).getByText("Owner: Ada")).toBeInTheDocument();
    // The organization's own bot is the control: it names no owner.
    expect(within(list).getAllByText(/^Owner:/)).toHaveLength(1);
  });

  it("lists a bot declared on a cluster among the bots, opening its profile", async () => {
    language.value = "en";
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/chat/bots`, () =>
        HttpResponse.json({
          bots: [
            {
              grn: "grn:acme/iam/bot/decl-0123456789abcdef",
              name: "Scout",
              namespace: "research",
              instance: "grn:acme/iam/instance/5f60710a1b2c3d4e",
              instanceName: "Lab cluster",
            },
          ],
        }),
      ),
    );
    await render("bots");

    expect(
      within(screen.getByRole("list")).getByRole("link", { name: /Scout/ }),
    ).toHaveAttribute(
      "href",
      "/console/orgs/acme/agents?bot=decl-0123456789abcdef",
    );
  });

  it("says a refused read of the cluster's bots, and an unanswered one apart", async () => {
    language.value = "en";
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/chat/bots`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );
    await render("bots");
    expect(
      screen.getByText("You can't view this organization's bots."),
    ).toBeInTheDocument();
  });

  it("says an unanswered read of the cluster's bots is not an empty list", async () => {
    language.value = "en";
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/chat/bots`, () => HttpResponse.error()),
    );
    await render("bots");
    expect(
      screen.getByText("garam didn't answer. Try again in a moment."),
    ).toBeInTheDocument();
  });

  it("shows people alone, or bots alone, by the address", async () => {
    await render("people");
    expect(screen.queryByText("Bot")).toBeNull();
  });

  it("draws no title or filter of its own inside the Teams screen", async () => {
    language.value = "en";
    await renderServerComponent(
      PeoplePage({
        params: Promise.resolve({ org: "acme" }),
        searchParams: Promise.resolve({ kind: "people", embedded: true }),
      }),
    );

    expect(screen.getByRole("list")).toBeInTheDocument();
    expect(screen.queryByRole("heading")).toBeNull();
    expect(screen.queryByRole("navigation")).toBeNull();
    expect(screen.queryByText("Bot")).toBeNull();
  });

  it("shows bots alone", async () => {
    await render("bots");
    const hrefs = within(screen.getByRole("list"))
      .getAllByRole("link")
      .map((link) => link.getAttribute("href"));
    expect(
      hrefs.every((href) => href?.startsWith("/console/orgs/acme/agents/")),
    ).toBe(true);
  });

  it("offers the kinds only where both are listed, or one was chosen", async () => {
    await render();
    expect(
      screen.getByRole("navigation", { name: "Show" }),
    ).toBeInTheDocument();

    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
        HttpResponse.json({ bots: [] }),
      ),
      http.get(`${API_URL}/v1/orgs/acme/registered-bots`, () =>
        HttpResponse.json({ bots: [] }),
      ),
    );
    document.body.innerHTML = "";
    await render();
    expect(screen.queryByRole("navigation")).toBeNull();
  });

  it("says a refused list of people, never an empty one", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );
    await render();

    expect(
      screen.getByText("You can't view this organization's people and bots"),
    ).toBeInTheDocument();
  });

  it("says where the bots could not be read, and lists the people", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );
    await render();

    expect(
      screen.getByText("You can't view this organization's bots."),
    ).toBeInTheDocument();
    expect(screen.queryByText("Bot")).toBeNull();
  });

  it("leads to member management only where the server lets the caller invite", async () => {
    server.use(answerPermissionChecks(() => "deny"));
    await render();
    expect(screen.queryByText(/Invite or manage members/)).toBeNull();

    server.use(answerPermissionChecks(() => "allow"));
    await render();
    expect(
      screen.getByRole("link", { name: /Invite or manage members/ }),
    ).toHaveAttribute("href", "/console/orgs/acme/members");
  });

  it("words the page in Korean", async () => {
    language.value = "ko";
    await render();
    expect(
      screen.getByRole("heading", { level: 1, name: /사람/ }),
    ).toBeInTheDocument();
  });

  it("reads only the organization it is opened in", async () => {
    const asked: string[] = [];
    server.use(
      http.get(`${API_URL}/v1/orgs/globex/members`, () => {
        asked.push("globex members");
        return HttpResponse.json([
          {
            userGrn: "grn:root/iam/user/stranger",
            nickname: "Stranger",
            role: "member",
            since: "2026-01-02T03:04:05Z",
          },
        ]);
      }),
      http.get(`${API_URL}/v1/orgs/globex/bots`, () => {
        asked.push("globex agents");
        return HttpResponse.json([]);
      }),
      http.get(`${API_URL}/v1/orgs/globex/presence`, () => {
        asked.push("globex presence");
        return HttpResponse.json({ entries: [] });
      }),
    );
    language.value = "en";
    await render();

    expect(asked).toEqual([]);
    expect(screen.queryByText("Stranger")).toBeNull();
    for (const link of within(screen.getByRole("list")).getAllByRole("link")) {
      expect(link.getAttribute("href")).toMatch(/^\/console\/orgs\/acme\//);
    }
  });

  it("marks each person online, away or offline by what garam reports, and an agent the same way, since it reports too", async () => {
    language.value = "en";
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/presence`, () =>
        HttpResponse.json({
          entries: [
            {
              who: aliceMembership.userGrn,
              status: "online",
              seenAt: "2026-12-13T00:00:00Z",
            },
            {
              who: reportedAgentGrn,
              status: "away",
              seenAt: "2026-12-13T00:00:00Z",
            },
          ],
        }),
      ),
    );
    await render();

    const rows = within(screen.getByRole("list")).getAllByRole("listitem");
    const rowOf = (href: string) =>
      rows.find((row) =>
        within(row).queryByRole("link")?.getAttribute("href")?.includes(href),
      )!;
    expect(within(rowOf("/people/")).getByText("Online")).toBeInTheDocument();
    expect(within(rowOf("/agents/")).getByText("Away")).toBeInTheDocument();
  });

  it("shows one who has not reported as offline", async () => {
    language.value = "en";
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/presence`, () =>
        HttpResponse.json({ entries: [] }),
      ),
    );
    await render();
    expect(
      within(screen.getByRole("list")).getAllByText("Offline").length,
    ).toBeGreaterThan(0);
  });

  it("shows no dot when presence was refused, rather than a false offline", async () => {
    language.value = "en";
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/presence`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );
    await render();
    expect(screen.queryByText("Offline")).toBeNull();
    expect(screen.queryByText("Online")).toBeNull();
    expect(screen.getByText("You can't see who is online.")).toBeVisible();
  });

  it("says an unanswered presence read, never everyone offline", async () => {
    language.value = "en";
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/presence`, () => HttpResponse.error()),
    );
    await render();
    expect(screen.queryByText("Offline")).toBeNull();
    expect(
      screen.getByText(
        "garam didn't answer, so who is online isn't shown. Try again in a moment.",
      ),
    ).toBeVisible();
  });

  it("words the dots in Korean", async () => {
    language.value = "ko";
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/presence`, () =>
        HttpResponse.json({ entries: [] }),
      ),
    );
    await render();
    expect(screen.getAllByText("오프라인").length).toBeGreaterThan(0);
  });
});
