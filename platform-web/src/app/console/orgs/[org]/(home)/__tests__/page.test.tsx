import { screen, within } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import HomePage from "@/app/console/orgs/[org]/(home)/page";
import { renderServerComponent } from "@/testing/render";
import {
  API_URL,
  alice,
  aliceMembership,
  answerPermissionChecks,
  fieldOne,
  reportedAgent,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

// `notFound()` and `redirect()` throw control-flow errors the router
// catches; the tests only need to observe which one was reached.
vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
}));

function params(org: string) {
  return { params: Promise.resolve({ org }) };
}

function refuse(path: string) {
  return http.get(`${API_URL}/v1/orgs/acme/${path}`, () =>
    problem(403, "permission_denied", "no"),
  );
}

describe("Home", () => {
  it("names the organization and prints no GRN", async () => {
    const { container } = await renderServerComponent(HomePage(params("acme")));

    expect(
      screen.getByRole("heading", { level: 1, name: "Acme" }),
    ).toBeInTheDocument();
    expect(container.textContent).not.toContain("grn:");
  });

  it("says under its name how many bots and people it holds, and no more", async () => {
    await renderServerComponent(HomePage(params("acme")));

    const title = screen.getByRole("heading", { level: 1 });
    expect(title.parentElement?.querySelector("p")).toHaveTextContent(
      /^1 bot · 1 person$/,
    );
    expect(
      screen.queryByText(/You are in Engineering/),
    ).not.toBeInTheDocument();
  });

  it("leads a new organization to the screens that make a bot and invite someone", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
        HttpResponse.json({ bots: [] }),
      ),
    );

    await renderServerComponent(HomePage(params("acme")));

    const start = screen.getByRole("region", { name: "Start here" });
    expect(
      within(start).getByRole("link", { name: "New bot" }),
    ).toHaveAttribute("href", "/console/orgs/acme/agents/new");
    expect(
      within(start).getByRole("link", { name: "Invite a member" }),
    ).toHaveAttribute("href", "/console/orgs/acme/members?invite");
    // The next steps come before everything else on the page.
    expect(screen.getAllByRole("region")[0]).toBe(start);
  });

  it("offers no first step the server denies the caller", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
        HttpResponse.json({ bots: [] }),
      ),
      answerPermissionChecks(() => "deny"),
    );

    await renderServerComponent(HomePage(params("acme")));

    expect(
      screen.queryByRole("region", { name: "Start here" }),
    ).not.toBeInTheDocument();
    // Nothing waits on anyone until garam has work items, so no part says so.
    expect(screen.queryByText("Nothing waiting on you.")).toBeNull();
    expect(screen.queryByRole("link", { name: "New bot" })).toBeNull();
  });

  it("offers no first step once the organization has bots and people", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        HttpResponse.json([
          aliceMembership,
          {
            userGrn: "grn:root/iam/user/bob",
            nickname: "Bob",
            role: "member",
            since: "2026-01-03T03:04:05Z",
          },
        ]),
      ),
    );

    await renderServerComponent(HomePage(params("acme")));

    expect(
      screen.queryByRole("region", { name: "Start here" }),
    ).not.toBeInTheDocument();
  });

  it("lists the caller's teams with the people and agents in each", async () => {
    await renderServerComponent(HomePage(params("acme")));

    const teams = screen.getByRole("region", { name: /^Your groups/ });
    expect(
      within(teams).getByRole("link", { name: /Engineering/ }),
    ).toHaveAttribute("href", "/console/orgs/acme/teams/eng");
    // What each row says, the decorative mark aside.
    const members = within(teams)
      .getAllByRole("listitem")
      .filter((item) => item.closest("ul")?.closest("li") !== null)
      .map((item) =>
        [...item.children]
          .filter((child) => child.getAttribute("aria-hidden") !== "true")
          .map((child) => child.textContent)
          .join(" "),
      );
    expect(members).toEqual([`${alice.nickname} you`, "1c3d5e7f90a2b4c6 bot"]);
  });

  it("leaves the groups out where the caller is in none", async () => {
    let asked = "";
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/groups`, ({ request }) => {
        asked = new URL(request.url).search;
        return HttpResponse.json({ groups: [] });
      }),
    );

    await renderServerComponent(HomePage(params("acme")));

    // One request names the caller's own teams (#1562).
    expect(asked).toBe("?member=me");
    expect(
      screen.queryByRole("region", { name: /^Your groups/ }),
    ).not.toBeInTheDocument();
  });

  it("keeps a team whose members it could not read, saying so", async () => {
    server.use(refuse("groups/eng/members"));

    await renderServerComponent(HomePage(params("acme")));

    const teams = screen.getByRole("region", { name: /^Your groups/ });
    expect(
      within(teams).getByRole("link", { name: /Engineering/ }),
    ).toBeInTheDocument();
    expect(teams).toHaveTextContent("Its members were not shown to you.");
  });

  it("shows the bots as cards, failing ones first, each linked, and no operator", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
        HttpResponse.json({
          bots: [
            {
              ...reportedAgent,
              grn: "grn:acme/iam/bot/0000000000000001",
              name: "Calm",
              provisioningState: "ready",
              runtimeState: "connected",
            },
            reportedAgent,
          ],
        }),
      ),
    );

    await renderServerComponent(HomePage(params("acme")));

    const bots = screen.getByRole("region", { name: /^Bots/ });
    const cards = within(bots).getAllByRole("listitem");
    expect(cards).toHaveLength(2);
    expect(
      within(cards[0]).getByRole("link", { name: /1c3d5e7f90a2b4c6/ }),
    ).toHaveAttribute("href", "/console/orgs/acme/agents/1c3d5e7f90a2b4c6");
    expect(cards[1]).toHaveTextContent("Calm");
    expect(within(bots).getByRole("link", { name: "All" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/agents",
    );
    // No operator state is a failure Home reports (ADR-0117).
    expect(bots).not.toHaveTextContent(fieldOne.name);
  });

  it("shows no more than four bots and leaves the rest to Bots", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
        HttpResponse.json({
          bots: Array.from({ length: 6 }, (_, index) => ({
            ...reportedAgent,
            grn: `grn:acme/iam/bot/000000000000000${index}`,
          })),
        }),
      ),
    );

    await renderServerComponent(HomePage(params("acme")));

    const bots = screen.getByRole("region", { name: /^Bots/ });
    expect(within(bots).getAllByRole("listitem")).toHaveLength(4);
  });

  it("says it could not read the bots rather than that there are none", async () => {
    server.use(refuse("bots"));

    await renderServerComponent(HomePage(params("acme")));

    const bots = screen.getByRole("region", { name: /^Bots/ });
    expect(bots).toHaveTextContent("You can't view this organization's bots");
    expect(
      screen.queryByRole("region", { name: "Start here" }),
    ).not.toBeInTheDocument();
  });

  it("claims nothing for a reader who can see little", async () => {
    server.use(refuse("groups"), refuse("bots"));

    await renderServerComponent(HomePage(params("acme")));

    expect(
      within(screen.getByRole("region", { name: /^Your groups/ })).getByText(
        "You can't view this organization's groups",
      ),
    ).toBeInTheDocument();
    expect(
      within(screen.getByRole("region", { name: /^Bots/ })).getByText(
        "You can't view this organization's bots",
      ),
    ).toBeInTheDocument();
    expect(
      screen
        .getByRole("heading", { level: 1 })
        .parentElement?.querySelector("p"),
    ).toHaveTextContent(/^1 person$/);
  });

  it("answers not found for an organization the caller cannot read", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme`, () =>
        HttpResponse.json({ message: "no" }, { status: 403 }),
      ),
    );

    await expect(
      renderServerComponent(HomePage(params("acme"))),
    ).rejects.toThrow("NEXT_NOT_FOUND");
  });

  it("says the API did not answer rather than showing an empty Home", async () => {
    server.use(http.get(`${API_URL}/v1/orgs/acme`, () => HttpResponse.error()));

    await renderServerComponent(HomePage(params("acme")));

    expect(screen.getByRole("alert")).toBeInTheDocument();
    expect(screen.queryByRole("region", { name: /^Your groups/ })).toBeNull();
  });
});
