import { screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import MembersPage from "@/app/console/orgs/[org]/members/page";
import OverviewPage from "@/app/console/orgs/[org]/overview/page";
import RegisteredBotsPage from "@/app/console/orgs/[org]/registered-bots/page";
import RequestsPage from "@/app/console/orgs/[org]/requests/page";
import AppsPage from "@/app/console/orgs/[org]/apps/page";
import AuditPage from "@/app/console/orgs/[org]/audit/page";
import ConsentsPage from "@/app/console/orgs/[org]/consents/page";
import PermissionsPage from "@/app/console/orgs/[org]/permissions/page";
import PlacesPage from "@/app/console/orgs/[org]/places/page";
import ProjectsPage from "@/app/console/orgs/[org]/projects/page";
import OrgSettingsPage from "@/app/console/orgs/[org]/settings/page";
import TeamsPage from "@/app/console/orgs/[org]/teams/page";
import { SHELL_MENU, flatItems } from "@/app/console/_components/shell-menu";
import { renderServerComponent } from "@/testing/render";
import {
  API_URL,
  aliceMembership,
  answerPermissionChecks,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

const language = vi.hoisted(() => ({ value: "en" as "en" | "ko" }));
vi.mock("@/lib/locale-server", () => ({
  readLocale: async () => language.value,
}));
vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: vi.fn(), replace: vi.fn(), refresh: vi.fn() }),
  usePathname: () => "/console/orgs/acme/members",
  useSearchParams: () => new URLSearchParams(),
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
}));

// The list column hides Admin from a member, but hiding a link grants
// and withholds nothing: the server answers each read. These routes are
// what Admin holds, each opened by address as a member would open it,
// with the organization readable and every read below it refused.
const params = { params: Promise.resolve({ org: "acme" }) };
const withSearch = { ...params, searchParams: Promise.resolve({}) };

function asMember() {
  server.use(
    http.get(`${API_URL}/orgs/acme/*`, () =>
      HttpResponse.json(
        { kind: "permission_denied", message: "no" },
        { status: 403 },
      ),
    ),
  );
}

const ROUTES = [
  ["overview", () => OverviewPage(params), "this organization's overview"],
  ["members", () => MembersPage(withSearch), "this organization's members"],
  ["teams", () => TeamsPage(params), "this organization's groups"],
  ["projects", () => ProjectsPage(params), "this organization's projects"],
  ["places", () => PlacesPage(withSearch), "this organization's clusters"],
  ["apps", () => AppsPage(params), "this organization's apps"],
  [
    "permissions",
    () => PermissionsPage(params),
    "this organization's policies",
  ],
  [
    "consents",
    () => ConsentsPage(params),
    "this organization's consent relations",
  ],
  ["audit", () => AuditPage(withSearch), "this organization's audit records"],
] as const;

describe("the routes Admin holds, opened by a member", () => {
  it.each(ROUTES)(
    "refuses /%s on the server and says so instead of listing",
    async (_segment, page, subject) => {
      asMember();

      await renderServerComponent(page());

      expect(screen.getByText(`You can't view ${subject}`)).toBeInTheDocument();
      expect(screen.queryByRole("table")).toBeNull();
    },
  );

  it("offers a member /settings with neither the rename nor the delete", async () => {
    server.use(
      answerPermissionChecks(() => "deny"),
      http.get(`${API_URL}/orgs/acme/deletion-preview`, () =>
        HttpResponse.json(
          { kind: "permission_denied", message: "no" },
          { status: 403 },
        ),
      ),
    );

    await renderServerComponent(OrgSettingsPage(params));

    expect(screen.queryByRole("button", { name: "Save" })).toBeNull();
    expect(
      screen.queryByRole("button", { name: "Delete organization" }),
    ).toBeNull();
  });

  it.each([
    [
      "registered-bots",
      () => RegisteredBotsPage(params),
      /cannot read this organization.s registered bots/i,
    ],
    [
      "requests",
      () => RequestsPage(params),
      /cannot read the bots this organization asked/i,
    ],
  ] as const)(
    "refuses /%s on the server and says so instead of listing",
    async (_segment, page, said) => {
      asMember();

      await renderServerComponent(page());

      expect(screen.getByText(said)).toBeInTheDocument();
      expect(screen.queryByRole("table")).toBeNull();
    },
  );

  it("covers every section Admin lists", () => {
    const admin = SHELL_MENU.find((entry) => entry.id === "admin");
    const listed = flatItems(admin?.items ?? []).map((item) => item.segment);

    expect([...listed].sort()).toEqual(
      [
        ...ROUTES.map(([segment]) => segment),
        "registered-bots",
        "requests",
        "settings",
      ].sort(),
    );
  });
});

// A member holds the organization's reads and the member list, so the
// policy service alone answers 200 to both. These pages come back
// refused for a member by role, with every other read left as it is.
describe("Overview and Members, opened by a member who holds their reads", () => {
  function as(role: "member" | "admin" | "owner") {
    server.use(
      http.get(`${API_URL}/orgs/acme/members`, () =>
        HttpResponse.json([{ ...aliceMembership, role }]),
      ),
    );
  }

  const PAGES = [
    ["overview", () => OverviewPage(params), "this organization's overview"],
    ["members", () => MembersPage(withSearch), "this organization's members"],
  ] as const;

  it.each(PAGES)(
    "refuses /%s to a plain member on the server",
    async (_segment, page, subject) => {
      as("member");

      await renderServerComponent(page());

      expect(screen.getByText(`You can't view ${subject}`)).toBeInTheDocument();
      expect(screen.queryByRole("table")).toBeNull();
      expect(
        screen.queryByRole("button", { name: /invite/i }),
      ).not.toBeInTheDocument();
    },
  );

  it.each(PAGES)(
    "refuses /%s to a caller whose membership is not found",
    async (_segment, page, subject) => {
      server.use(
        http.get(`${API_URL}/orgs/acme/members`, () => HttpResponse.json([])),
      );

      await renderServerComponent(page());

      expect(screen.getByText(`You can't view ${subject}`)).toBeInTheDocument();
    },
  );

  it.each(PAGES)(
    "says /%s could not be reached, not refused, when the members never answer",
    async (_segment, page) => {
      server.use(
        http.get(`${API_URL}/orgs/acme/members`, () => HttpResponse.error()),
      );

      await renderServerComponent(page());

      expect(screen.getByText("Cannot reach the API")).toBeInTheDocument();
      expect(screen.queryByText(/You can't view/)).toBeNull();
    },
  );

  it.each(PAGES)("shows /%s to an admin", async (_segment, page, subject) => {
    as("admin");

    await renderServerComponent(page());

    expect(screen.queryByText(`You can't view ${subject}`)).toBeNull();
  });

  it("words the refusal in Korean from the catalogue", async () => {
    as("member");
    language.value = "ko";
    try {
      await renderServerComponent(OverviewPage(params));

      expect(
        screen.getByText("You can't view 이 조직의 개요"),
      ).toBeInTheDocument();
    } finally {
      language.value = "en";
    }
  });
});
