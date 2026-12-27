import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import PermissionsPage from "@/app/console/orgs/[org]/permissions/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { renderServerComponent } from "@/testing/render";
import {
  API_URL,
  DENY_DELETES_ID,
  ENGINEERING_ADMINS_ID,
  answerPermissionChecks,
  signedOut,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => ({ push: () => {}, refresh: () => {} }),
  usePathname: () => "/console/orgs/acme/permissions",
  useSearchParams: () => new URLSearchParams(),
}));

const POLICIES = `${API_URL}/v1/orgs/acme/iam-policies`;
const PROJECTS = `${API_URL}/v1/orgs/acme/projects`;

// The console layout mounts the provider a `<Time>` needs.
function renderPolicies() {
  return renderServerComponent(
    PermissionsPage({ params: Promise.resolve({ org: "acme" }) }),
    { wrapper: TooltipProvider },
  );
}

function rowOf(box: HTMLElement, name: string): HTMLElement {
  const row = within(box)
    .getByRole("link", { name })
    .closest<HTMLElement>('[data-slot="settings-row"]');
  if (!row) throw new Error(`no row for ${name}`);
  return row;
}

function refuse() {
  return problem(403, "denied", "no");
}

describe("permissions page", () => {
  it("lists each rule a person wrote by name and kind, marking only a draft", async () => {
    const { container } = await renderPolicies();

    const rules = screen.getByRole("group", { name: "Rules made here" });
    const guardrail = rowOf(rules, "Deny project deletion");
    expect(guardrail).toHaveTextContent("Guardrail");
    expect(guardrail).not.toHaveTextContent("v1");
    expect(within(guardrail).queryByText("Active")).toBeNull();
    const roleLink = rowOf(rules, "Engineering admins");
    expect(within(roleLink).getByText("Draft")).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Deny project deletion" }),
    ).toHaveAttribute(
      "href",
      `/console/orgs/acme/permissions/${DENY_DELETES_ID}`,
    );
    expect(
      screen.getByRole("link", { name: "Engineering admins" }),
    ).toHaveAttribute(
      "href",
      `/console/orgs/acme/permissions/${ENGINEERING_ADMINS_ID}`,
    );
    expect(container.textContent).not.toContain("grn:");
  });

  it("folds the platform's rules by what wrote them, under no internal name", async () => {
    const rule = { kind: "permit", status: "active", defaultVersion: 1 };
    server.use(
      http.get(POLICIES, () =>
        HttpResponse.json([
          { ...rule, id: "doc-1", name: "Shared", managedBy: "documents" },
          { ...rule, id: "w1", name: "bot worker link", managedBy: "bots" },
          {
            ...rule,
            id: "i1",
            name: "connector iam:bot.host",
            managedBy: "clusters",
          },
          // A value this build does not know is the platform's too.
          { ...rule, id: "x1", name: "Later", managedBy: "something" },
        ]),
      ),
    );

    const { container } = await renderPolicies();

    expect(screen.getByText(/No rules made yet/)).toBeInTheDocument();
    for (const name of ["Shared", "bot worker link", "Later"]) {
      expect(container.textContent).not.toContain(name);
    }
    // A group whose rules have nothing to say or open is not unfolded.
    for (const title of ["Bot roles", "Connectors and clusters"]) {
      expect(screen.getByText(title)).toBeInTheDocument();
      expect(
        screen.queryByRole("button", { name: new RegExp(title) }),
      ).toBeNull();
    }
    await userEvent.click(
      screen.getByRole("button", { name: /Document and folder sharing/ }),
    );
    expect(screen.getByRole("link", { name: "Shared" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/permissions/doc-1",
    );
    await userEvent.click(screen.getByRole("button", { name: /Others/ }));
    expect(screen.getByRole("link", { name: "Later" })).toBeInTheDocument();
  });

  it("offers Create policy unless the server denies every kind", async () => {
    // The control: one kind allowed and the rest denied still offers
    // it.
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:policy.create" ? "allow" : "deny",
      ),
    );
    const some = await renderPolicies();
    expect(screen.getByRole("link", { name: "Create policy" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/permissions/new",
    );
    some.unmount();

    server.use(answerPermissionChecks(() => "deny"));
    await renderPolicies();
    expect(
      screen.queryByRole("link", { name: "Create policy" }),
    ).not.toBeInTheDocument();
    // The list itself is still read.
    expect(
      screen.getByRole("link", { name: "Deny project deletion" }),
    ).toBeInTheDocument();
  });

  it("says the organization has no policies rather than showing an empty box", async () => {
    server.use(http.get(POLICIES, () => HttpResponse.json([])));

    await renderPolicies();

    expect(screen.getByText("No policies")).toBeInTheDocument();
    expect(
      screen.queryByRole("group", { name: "Rules made here" }),
    ).not.toBeInTheDocument();
  });

  it("says the policies are refused rather than empty when garam answers 403", async () => {
    // The control: answered, the same page lists the policies.
    const allowed = await renderPolicies();
    expect(
      screen.getByRole("link", { name: "Deny project deletion" }),
    ).toBeInTheDocument();
    allowed.unmount();

    server.use(http.get(POLICIES, refuse));

    await renderPolicies();

    expect(
      screen.getByText("You can't view this organization's policies"),
    ).toBeInTheDocument();
    expect(screen.queryByText("No policies")).not.toBeInTheDocument();
  });

  it.each([403, 404])(
    "renders not-found when the organization read answers %i",
    async (status) => {
      // The control: the same page, the organization read, renders.
      const allowed = await renderPolicies();
      expect(
        screen.getByRole("heading", { level: 1, name: "Permissions" }),
      ).toBeInTheDocument();
      allowed.unmount();

      server.use(
        http.get(`${API_URL}/v1/orgs/acme`, () =>
          problem(status, "denied", "no"),
        ),
      );

      await expect(renderPolicies()).rejects.toThrow("NEXT_NOT_FOUND");
    },
  );

  it("sends a rejected session to the login page, not to a notice", async () => {
    server.use(...signedOut());

    await expect(renderPolicies()).rejects.toThrow(
      "NEXT_REDIRECT:/auth/sign-in",
    );
  });

  it("says the API is unreachable rather than showing no policies", async () => {
    // The control: answered, the same page lists the policies.
    const allowed = await renderPolicies();
    expect(
      screen.getByRole("link", { name: "Deny project deletion" }),
    ).toBeInTheDocument();
    allowed.unmount();

    server.use(http.get(POLICIES, () => HttpResponse.error()));

    await renderPolicies();

    expect(
      screen.getByRole("heading", { name: "Cannot reach the API" }),
    ).toBeInTheDocument();
    expect(screen.queryByText("No policies")).not.toBeInTheDocument();
  });

  it("says the same when the policy service times out, not an error page", async () => {
    // The control: answered, the same page lists the policies.
    const allowed = await renderPolicies();
    expect(
      screen.getByRole("link", { name: "Deny project deletion" }),
    ).toBeInTheDocument();
    allowed.unmount();

    server.use(
      http.get(POLICIES, () =>
        problem(504, "deadline_exceeded", "no answer in time"),
      ),
    );

    await renderPolicies();

    expect(
      screen.getByRole("heading", { name: "Cannot reach the API" }),
    ).toBeInTheDocument();
  });

  it("lists the organization's projects by name, each opening its own page", async () => {
    const { container } = await renderPolicies();

    const projects = screen.getByRole("group", { name: "Projects" });
    expect(
      within(projects).getByRole("link", { name: "Frontend" }),
    ).toHaveAttribute("href", "/console/orgs/acme/projects/frontend");
    expect(container.textContent).not.toContain("grn:");
  });

  it("says the organization has no project rather than showing an empty box", async () => {
    server.use(http.get(PROJECTS, () => HttpResponse.json({ projects: [] })));

    await renderPolicies();

    expect(screen.getByText("No project yet.")).toBeInTheDocument();
    expect(
      screen.queryByRole("group", { name: "Projects" }),
    ).not.toBeInTheDocument();
  });

  it.each(["allow", "unknown"] as const)(
    "offers to create a project when the check answers %s",
    async (decision) => {
      server.use(answerPermissionChecks(() => decision));

      await renderPolicies();

      expect(
        screen.getByRole("button", { name: "Create project" }),
      ).toBeInTheDocument();
    },
  );

  it("leaves creating a project out when the server denies it, and keeps the list", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:project.create" ? "deny" : "allow",
      ),
    );

    await renderPolicies();

    expect(
      screen.queryByRole("button", { name: "Create project" }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("group", { name: "Projects" })).toBeInTheDocument();
  });

  it("says a refused list of projects is not shown, and keeps the rules", async () => {
    server.use(http.get(PROJECTS, refuse));

    await renderPolicies();

    expect(
      screen.getByText("You can't view this organization's projects"),
    ).toBeInTheDocument();
    expect(screen.queryByText("No project yet.")).not.toBeInTheDocument();
    expect(
      screen.getByRole("group", { name: "Rules made here" }),
    ).toBeInTheDocument();
  });
});
