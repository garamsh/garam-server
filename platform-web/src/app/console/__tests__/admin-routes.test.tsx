import { screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import MembersPage from "@/app/console/orgs/[org]/members/page";
import RegisteredBotsPage from "@/app/console/orgs/[org]/registered-bots/page";
import ConnectorsPage from "@/app/console/orgs/[org]/connectors/page";
import AuditPage from "@/app/console/orgs/[org]/audit/page";
import PermissionsPage from "@/app/console/orgs/[org]/permissions/page";
import OrgSettingsPage from "@/app/console/orgs/[org]/settings/page";
import { SkillsScreen } from "@/app/console/orgs/[org]/skills/skills-screen";
import { settingsHref } from "@/app/console/_components/settings/nav";
import { ORGANIZATION } from "@garam/design/settings/sections.ts";
import { UndoToasts } from "@/app/console/_components/undo-toast";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { renderServerComponent } from "@/testing/render";
import {
  API_URL,
  aliceMembership,
  answerPermissionChecks,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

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
  unstable_rethrow: () => {},
}));

// The settings' menu shows a member the products alone, but hiding a row
// grants and withholds nothing: the server answers each read. These
// routes are the organization's screens, each opened by address as a
// member would open it, with the organization readable and every read
// below it refused.
const params = { params: Promise.resolve({ org: "acme" }) };
const withSearch = { ...params, searchParams: Promise.resolve({}) };

// The console layout mounts both.
function Shell({ children }: { children: React.ReactNode }) {
  return (
    <TooltipProvider>
      <UndoToasts>{children}</UndoToasts>
    </TooltipProvider>
  );
}

function render(page: Promise<React.ReactNode>) {
  return renderServerComponent(page as Promise<React.ReactElement>, {
    wrapper: Shell,
  });
}

function asMember() {
  server.use(
    http.get(`${API_URL}/v1/orgs/acme/*`, () =>
      problem(403, "permission_denied", "no"),
    ),
  );
}

const ROUTES = [
  ["members", () => MembersPage(withSearch), "this organization's members"],
  [
    "connectors",
    () => ConnectorsPage(withSearch),
    "this organization's clusters",
  ],
  ["audit", () => AuditPage(withSearch), "this organization's audit records"],
  ["skills", () => SkillsScreen({ org: "acme" }), "the organization's skills"],
] as const;

describe("the organization's screens, opened by a member", () => {
  it.each(ROUTES)(
    "refuses /%s on the server and says so instead of listing",
    async (_segment, page, subject) => {
      asMember();

      await render(page());

      expect(
        screen.getByText(new RegExp(`You can't view ${subject}`)),
      ).toBeInTheDocument();
      expect(screen.queryByRole("table")).toBeNull();
    },
  );

  // The rules are read by the screen, after the page has answered.
  it("says why a member's /permissions lists no rules", async () => {
    asMember();

    await render(PermissionsPage(params));

    expect(
      await screen.findByText(/You do not have permission to do this/),
    ).toBeInTheDocument();
    expect(screen.queryByRole("table")).toBeNull();
  });

  it("offers a member /settings with neither the rename nor the delete", async () => {
    server.use(
      answerPermissionChecks(() => "deny"),
      http.get(`${API_URL}/v1/orgs/acme/deletion-preview`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );

    await render(OrgSettingsPage(params));

    expect(screen.queryByRole("button", { name: "Change" })).toBeNull();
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
  ] as const)(
    "refuses /%s on the server and says so instead of listing",
    async (_segment, page, said) => {
      asMember();

      await render(page());

      expect(screen.getByText(said)).toBeInTheDocument();
      expect(screen.queryByRole("table")).toBeNull();
    },
  );

  it("covers every screen of the organization's settings", () => {
    const listed = ORGANIZATION.map((key) =>
      settingsHref(key, "acme").split("/").pop(),
    );

    expect(listed.sort()).toEqual(
      [
        ...ROUTES.map(([segment]) => segment),
        // Read by its screen after the page answers; asserted below.
        "permissions",
        // Every member's.
        "products",
        "settings",
      ].sort(),
    );
  });
});

// A member holds the organization's reads and the member list, so the
// policy service alone answers 200. The page comes back
// refused for a member by role, with every other read left as it is.
describe("Members, opened by a member who holds its reads", () => {
  function as(role: "member" | "admin" | "owner") {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        HttpResponse.json([{ ...aliceMembership, role }]),
      ),
    );
  }

  const PAGES = [
    ["members", () => MembersPage(withSearch), "this organization's members"],
  ] as const;

  it.each(PAGES)(
    "refuses /%s to a plain member on the server",
    async (_segment, page, subject) => {
      as("member");

      await render(page());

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
        http.get(`${API_URL}/v1/orgs/acme/members`, () =>
          HttpResponse.json([]),
        ),
      );

      await render(page());

      expect(screen.getByText(`You can't view ${subject}`)).toBeInTheDocument();
    },
  );

  it.each(PAGES)(
    "says /%s could not be reached, not refused, when the members never answer",
    async (_segment, page) => {
      server.use(
        http.get(`${API_URL}/v1/orgs/acme/members`, () => HttpResponse.error()),
      );

      await render(page());

      expect(
        screen.getByText(/can't show this organization's members/),
      ).toBeInTheDocument();
      expect(screen.queryByText(/You can't view/)).toBeNull();
    },
  );

  it.each(PAGES)("shows /%s to an admin", async (_segment, page, subject) => {
    as("admin");

    await render(page());

    expect(screen.queryByText(`You can't view ${subject}`)).toBeNull();
  });

  it("words the refusal in Korean from the catalogue", async () => {
    as("member");
    language.value = "ko";
    try {
      await render(MembersPage(withSearch));

      expect(screen.getByText(/구성원을 볼 수 없습니다/)).toBeInTheDocument();
    } finally {
      language.value = "en";
    }
  });
});
