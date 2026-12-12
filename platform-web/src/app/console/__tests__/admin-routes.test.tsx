import { screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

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
import { API_URL, answerPermissionChecks } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("next/navigation", () => ({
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

  it("covers every section Admin lists", () => {
    const admin = SHELL_MENU.find((entry) => entry.id === "admin");
    const listed = flatItems(admin?.items ?? []).map((item) => item.segment);

    expect([...listed].sort()).toEqual(
      [...ROUTES.map(([segment]) => segment), "settings"].sort(),
    );
  });
});
