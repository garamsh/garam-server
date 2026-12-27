import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import TeamAccessPage from "@/app/console/orgs/[org]/teams/[team]/access/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { renderServerComponent } from "@/testing/render";
import {
  API_URL,
  acme,
  alice,
  answerPermissionChecks,
  engineering,
  frontend,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", async () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/teams/eng/access",
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
}));

const GROUP = `${API_URL}/v1/orgs/acme/groups/eng`;

/** Engineering, given Admin on Acme by Alice. */
const given = {
  ...engineering,
  grants: [
    {
      resourceGrn: acme.grn,
      resourceName: acme.name,
      role: "admin" as const,
      grantedBy: alice.grn,
      grantedAt: "2026-12-20T09:00:00Z",
    },
  ],
};

/** Answers the team with its grant, and records each grant write. */
function recordGrantWrites() {
  const puts: unknown[] = [];
  const deletes: string[] = [];
  server.use(
    http.get(GROUP, () => HttpResponse.json(given)),
    http.put(`${GROUP}/grants`, async ({ request }) => {
      puts.push(await request.json());
      return HttpResponse.json(given);
    }),
    http.delete(`${GROUP}/grants/:resource`, ({ request }) => {
      deletes.push(new URL(request.url).pathname);
      return new HttpResponse(null, { status: 204 });
    }),
  );
  return { puts, deletes };
}

async function openAccess() {
  const user = userEvent.setup();
  await renderServerComponent(
    TeamAccessPage({ params: Promise.resolve({ org: "acme", team: "eng" }) }),
    { wrapper: TooltipProvider },
  );
  return user;
}

describe("team permissions page (ADR-0363)", () => {
  it("lists what the team is given, by whom, and gives a project's role in one step", async () => {
    const { puts } = recordGrantWrites();
    const user = await openAccess();

    const access = screen.getByRole("region", { name: "Access" });
    expect(within(access).getByText("Acme")).toBeVisible();
    // Presence: the line also carries the time it was given.
    expect(within(access).getByText(/Added by Alice/)).toBeVisible();

    await user.click(screen.getByRole("button", { name: "Give access" }));
    const dialog = screen.getByRole("alertdialog", {
      name: "Give this team access",
    });
    await user.click(within(dialog).getByRole("combobox", { name: "On" }));
    await user.click(
      await screen.findByRole("option", { name: "Frontend (project)" }),
    );
    await user.click(within(dialog).getByRole("combobox", { name: "Role" }));
    await user.click(await screen.findByRole("option", { name: "Admin" }));
    expect(puts).toEqual([]);
    await user.click(
      within(dialog).getByRole("button", { name: "Give access" }),
    );

    await vi.waitFor(() =>
      expect(puts).toEqual([{ resourceGrn: frontend.grn, role: "admin" }]),
    );
  });

  it("changes a role where it stands and removes one only after a confirmation", async () => {
    const { puts, deletes } = recordGrantWrites();
    const user = await openAccess();

    await user.click(screen.getByRole("combobox", { name: "Role on Acme" }));
    await user.click(await screen.findByRole("option", { name: "Member" }));
    await vi.waitFor(() =>
      expect(puts).toEqual([{ resourceGrn: acme.grn, role: "member" }]),
    );

    await user.click(
      screen.getByRole("button", { name: "Remove access on Acme" }),
    );
    const confirm = screen.getByRole("alertdialog", {
      name: "Remove Admin on Acme?",
    });
    expect(deletes).toEqual([]);
    await user.click(
      within(confirm).getByRole("button", { name: "Remove access" }),
    );

    await vi.waitFor(() =>
      expect(deletes).toEqual([
        `/v1/orgs/acme/groups/eng/grants/${encodeURIComponent(acme.grn)}`,
      ]),
    );
  });

  it("shows the grants without a control where the server denies giving access", async () => {
    recordGrantWrites();
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:policy.attach" ? "deny" : "allow",
      ),
    );
    await openAccess();

    const access = screen.getByRole("region", { name: "Access" });
    expect(within(access).getByText("Admin")).toBeVisible();
    expect(
      screen.queryByRole("button", { name: "Give access" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("combobox", { name: "Role on Acme" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Remove access on Acme" }),
    ).not.toBeInTheDocument();
  });

  it("says a team given nothing has no access, and still offers to give it", async () => {
    await openAccess();

    expect(
      screen.getByText("This team has been given no access."),
    ).toBeVisible();
    expect(screen.getByRole("button", { name: "Give access" })).toBeVisible();
  });
});
