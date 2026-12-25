import { screen, within } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import OverviewPage from "@/app/console/orgs/[org]/overview/page";
import { API_URL, aliceMembership } from "@/testing/mocks/handlers";
import { renderServerComponent } from "@/testing/render";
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
}));

const REQUESTED = {
  grn: "grn:acme/iam/agent/0123456789abcdef",
  name: "Painter",
  state: "requested",
  isolation: "on_this_pc",
  owner: { grn: "grn:root/iam/user/mina", name: "Mina" },
  createdAt: "2026-12-12T00:00:00Z",
};
const ACTIVE = {
  ...REQUESTED,
  grn: "grn:acme/iam/agent/aaaaaaaaaaaaaaaa",
  name: "Reviewer",
  state: "active",
};
const PRODUCT = {
  id: "p-1",
  org: "acme",
  name: "Release notes",
  manager: "grn:root/iam/user/mina",
  promotion: {
    title: "",
    summary: "",
    introduction: "",
    hasImage: false,
    kind: "other",
    durationHours: 0,
  },
  published: true,
  processes: 2,
  openItems: 2,
  createdAt: "2026-12-01T00:00:00Z",
};
const INVITATION = {
  id: "inv-1",
  role: "member",
  createdByGrn: "grn:root/iam/user/root",
  createdAt: "2026-12-11T00:00:00Z",
  expiresAt: "2026-12-30T00:00:00Z",
  emailed: false,
};

function answer({
  bots = [REQUESTED, ACTIVE],
  invitations = [INVITATION],
  products = [PRODUCT],
}: {
  bots?: unknown[];
  invitations?: unknown[];
  products?: unknown[];
} = {}) {
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/products`, () =>
      HttpResponse.json({ products }),
    ),
    http.get(`${API_URL}/v1/orgs/acme/bot-registrations`, () =>
      HttpResponse.json({ bots }),
    ),
    http.get(`${API_URL}/v1/orgs/acme/invitations`, () =>
      HttpResponse.json({ invitations: invitations, mails: false }),
    ),
  );
}

const render = () =>
  renderServerComponent(
    OverviewPage({ params: Promise.resolve({ org: "acme" }) }),
  );

describe("Admin's overview", () => {
  it("counts people, bots and bot applications from what the API answers", async () => {
    language.value = "en";
    answer();
    await render();

    const stats = screen.getByRole("region", {
      name: "The organization in numbers",
    });
    expect(within(stats).getByText("1 waiting to accept")).toBeInTheDocument();
    expect(
      within(stats).getByText("1 registered by members"),
    ).toBeInTheDocument();
    expect(
      within(stats).getByRole("link", { name: "Bot applications" }),
    ).toHaveAttribute("href", "/console/orgs/acme/registered-bots");
  });

  it("counts the products and their open items, and links to Products", async () => {
    language.value = "en";
    answer();
    await render();

    const stats = screen.getByRole("region", {
      name: "The organization in numbers",
    });
    expect(within(stats).getByText("2 items open")).toBeInTheDocument();
    expect(
      within(stats).getByRole("link", { name: "Products" }),
    ).toHaveAttribute("href", "/console/orgs/acme/products");
  });

  it("puts three first steps where the zeros would be in an organization of one with no bot", async () => {
    language.value = "en";
    answer({ bots: [], invitations: [] });
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
        HttpResponse.json({ bots: [] }),
      ),
      http.get(`${API_URL}/v1/orgs/acme/operators`, () =>
        HttpResponse.json([]),
      ),
    );
    await render();

    expect(
      screen.queryByRole("region", { name: "The organization in numbers" }),
    ).toBeNull();
    const start = screen.getByRole("region", { name: "Get started" });
    const links = within(start).getAllByRole("link");
    expect(links.map((link) => link.textContent)).toEqual([
      "Invite a member",
      "Register a bot cluster",
      "Make a bot",
    ]);
    expect(links[1]).toHaveAttribute(
      "href",
      "/console/orgs/acme/connectors#bot-clusters",
    );
    // One member: there is no one to mail, so the button is not there.
    expect(screen.queryByRole("button", { name: "Mail everyone" })).toBeNull();
  });

  it("checks a step once it is done", async () => {
    language.value = "en";
    answer({ bots: [], invitations: [] });
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/bots`, () =>
        HttpResponse.json({ bots: [] }),
      ),
    );
    await render();

    const start = screen.getByRole("region", { name: "Get started" });
    // The default organization has one registered cluster.
    expect(
      within(
        within(start).getByRole("link", { name: /Register a bot cluster/ }),
      ).getByText("Done"),
    ).toBeInTheDocument();
    expect(
      within(
        within(start).getByRole("link", { name: /Make a bot/ }),
      ).queryByText("Done"),
    ).toBeNull();
  });

  it("lists a bot application and an unaccepted invitation, each with the page that settles it", async () => {
    language.value = "en";
    answer();
    await render();

    const needs = screen.getByRole("region", { name: /Needs you/ });
    expect(
      within(needs).getByText("Mina applied to register Painter"),
    ).toBeInTheDocument();
    const [review, open] = within(needs).getAllByRole("link");
    expect(review).toHaveAttribute(
      "href",
      "/console/orgs/acme/registered-bots/0123456789abcdef",
    );
    expect(open).toHaveAttribute("href", "/console/orgs/acme/members");
  });

  it("leaves Needs you and the zero lines out when nothing waits", async () => {
    language.value = "en";
    answer({ bots: [], invitations: [] });
    await render();

    expect(screen.queryByRole("region", { name: /^Needs you/ })).toBeNull();
    expect(screen.queryByText(/waiting to accept/)).toBeNull();
    expect(screen.queryByText(/registered by members/)).toBeNull();
  });

  it("says a part garam refused instead of counting it as zero", async () => {
    language.value = "en";
    answer();
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/invitations`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );
    await render();

    expect(
      screen.getByText("You can't view its pending invitations."),
    ).toBeInTheDocument();
    expect(screen.queryByText(/waiting to accept/)).toBeNull();
  });

  it("refuses the whole page to a member the server denies every read", async () => {
    language.value = "en";
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/*`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );
    await render();

    expect(
      screen.getByText("You can't view this organization's overview"),
    ).toBeInTheDocument();
  });

  it("words the page in Korean", async () => {
    language.value = "ko";
    answer();
    await render();

    expect(
      screen.getByRole("heading", { level: 1, name: "개요" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText("Mina님이 Painter 등록을 신청했습니다"),
    ).toBeInTheDocument();
  });

  it("shows the newest audit records as Recent, linking to the whole log", async () => {
    language.value = "en";
    answer();
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/audit-records`, () =>
        HttpResponse.json({
          records: [
            {
              id: 9,
              kind: "denial",
              firstAt: "2026-12-12T00:00:00Z",
              lastAt: "2026-12-12T01:00:00Z",
              count: 3,
              service: "platform",
              subject: "grn:acme/iam/user/mina",
              action: "iam:org.delete",
              resource: "grn:root/iam/org/acme",
              outcome: "deny",
              policyIds: [],
              versionFrom: 1,
              versionTo: 1,
            },
            {
              id: 7,
              kind: "denial",
              firstAt: "2026-12-12T00:00:00Z",
              lastAt: "2026-12-12T02:00:00Z",
              count: 3,
              service: "platform",
              subject: "grn:acme/iam/installation/codehub",
              action: "iam:bot.host",
              resource: "grn:root/iam/org/acme",
              outcome: "deny",
              policyIds: [],
              versionFrom: 1,
              versionTo: 1,
            },
            {
              id: 8,
              kind: "write",
              firstAt: "2026-12-11T00:00:00Z",
              lastAt: "2026-12-11T00:00:00Z",
              count: 1,
              service: "platform",
              subject: "grn:acme/iam/user/root",
              action: "iam:policy.write",
              resource: "grn:root/iam/org/acme",
              outcome: "allow",
              policyIds: [],
              versionFrom: 1,
              versionTo: 2,
            },
          ],
        }),
      ),
    );
    await render();

    const recent = screen.getByRole("region", { name: "Recent" });
    // The subject by its identifier; an app's own refusal is left to
    // the access log.
    expect(
      within(recent).getByText(
        "Former member was refused iam:org.delete, 3 times",
      ),
    ).toBeInTheDocument();
    expect(recent).not.toHaveTextContent("grn:");
    expect(recent).not.toHaveTextContent("codehub");
    expect(within(recent).getByText("A policy changed")).toBeInTheDocument();
    expect(
      within(recent).getByRole("link", { name: "Open the access log" }),
    ).toHaveAttribute("href", "/console/orgs/acme/audit");
  });

  it("says the same news in a row once, with how many times", async () => {
    language.value = "en";
    answer();
    const write = (id: number, at: string) => ({
      id,
      kind: "write",
      firstAt: at,
      lastAt: at,
      count: 1,
      service: "platform",
      subject: "grn:acme/iam/user/root",
      action: "iam:policy.write",
      resource: "grn:root/iam/org/acme",
      outcome: "allow",
      policyIds: [],
      versionFrom: 1,
      versionTo: 2,
    });
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/audit-records`, () =>
        HttpResponse.json({
          records: [
            write(1, "2026-12-11T00:00:00Z"),
            write(2, "2026-12-11T00:00:01Z"),
          ],
        }),
      ),
    );
    await render();

    const recent = screen.getByRole("region", { name: "Recent" });
    expect(
      within(recent).getByText("A policy changed · 2 times"),
    ).toBeInTheDocument();
    expect(within(recent).getAllByRole("listitem")).toHaveLength(1);
  });

  it("shows the organization's events beside the audit and offers to mail everyone", async () => {
    language.value = "en";
    answer();
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        HttpResponse.json([
          aliceMembership,
          {
            ...aliceMembership,
            userGrn: "grn:root/iam/user/bob",
            role: "member",
          },
        ]),
      ),
      http.get(`${API_URL}/v1/orgs/acme/events`, () =>
        HttpResponse.json({
          events: [
            {
              id: "mail:1",
              kind: "mail_sent",
              who: "grn:root/iam/user/root",
              whoName: "Root",
              detail: "Freeze",
              at: "2026-12-13T00:00:00Z",
            },
            {
              id: "member:grn:root/iam/user/mina",
              kind: "member_joined",
              who: "grn:root/iam/user/mina",
              whoName: "Mina",
              detail: "member",
              at: "2026-12-12T00:00:00Z",
            },
            {
              id: "app:1",
              kind: "app_owner_deleted",
              who: "grn:root/iam/org/birch",
              whoName: "Birch",
              detail: "Notes",
              at: "2026-12-11T12:00:00Z",
              botsLeft: 2,
            },
          ],
        }),
      ),
    );
    await render();

    const recent = screen.getByRole("region", { name: "Recent" });
    expect(
      within(recent).getByText("Root mailed everyone: Freeze"),
    ).toBeInTheDocument();
    expect(
      within(recent).getByText("Mina joined as Member"),
    ).toBeInTheDocument();
    expect(
      within(recent).getByText(
        "Notes was removed: Birch, which owned it, was deleted. Bots that ran through it stay on your clusters: 2",
      ),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Mail everyone" }),
    ).toBeInTheDocument();
  });

  it("says a refused events read instead of an empty Recent", async () => {
    language.value = "en";
    answer();
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/events`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );
    await render();

    expect(
      screen.getByText("You can't view its recent events."),
    ).toBeInTheDocument();
  });

  it("says a refused audit read instead of an empty Recent", async () => {
    language.value = "en";
    answer();
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/audit-records`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );
    await render();

    expect(
      screen.getByText("You can't view its audit records."),
    ).toBeInTheDocument();
    expect(screen.queryByText(/No policy change or denial/)).toBeNull();
  });

  it("names a figure whose read failed as unknown to a screen reader", async () => {
    language.value = "en";
    answer();
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/products`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );
    await render();

    const card = screen.getByRole("link", { name: "Products" }).closest("dl");
    expect(card).not.toBeNull();
    expect(within(card as HTMLElement).getByText("unknown")).toHaveClass(
      "sr-only",
    );
    expect(within(card as HTMLElement).getByText("—")).toHaveAttribute(
      "aria-hidden",
      "true",
    );
  });

  it("links only to pages of the organization it shows", async () => {
    language.value = "en";
    answer();
    await render();

    const hrefs = screen
      .getAllByRole("link")
      .map((link) => link.getAttribute("href") ?? "");
    expect(hrefs.length).toBeGreaterThan(0);
    for (const href of hrefs) {
      expect(href.startsWith("/console/orgs/acme/")).toBe(true);
    }
  });
});
