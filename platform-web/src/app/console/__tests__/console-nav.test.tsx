import { act, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import {
  ConsoleNav,
  SettingsNavLink,
} from "@/app/console/_components/console-nav";
import { ReportOrgShell } from "@/app/console/_components/org-shell";
import { SidebarProvider } from "@garam/design/ui/sidebar";
import { TooltipProvider } from "@garam/design/ui/tooltip";

const route = vi.hoisted(() => ({ pathname: "/console/orgs" }));

vi.mock("next/navigation", () => ({ usePathname: () => route.pathname }));

const ORGS = [{ slug: "acme", name: "Acme" }];

function renderNav(
  pathname: string,
  orgs: { slug: string; name: string }[] | null = ORGS,
  hidden?: string[],
  cowork?: string,
) {
  route.pathname = pathname;
  return render(
    <TooltipProvider>
      <SidebarProvider>
        {hidden && <ReportOrgShell org="acme" role={null} hidden={hidden} />}
        <ConsoleNav orgs={orgs} cowork={cowork} />
        <SettingsNavLink orgs={orgs} />
      </SidebarProvider>
    </TooltipProvider>,
  );
}

describe("console navigation", () => {
  it("links the organization's cowork workspace where cowork is served (ADR-0127)", () => {
    renderNav("/console/orgs/acme", ORGS, undefined, "https://cowork.example/");

    expect(screen.getByRole("link", { name: "Cowork" })).toHaveAttribute(
      "href",
      "https://cowork.example/acme",
    );
  });

  it("offers no cowork link where cowork is not served", () => {
    renderNav("/console/orgs/acme");

    expect(screen.queryByRole("link", { name: "Cowork" })).toBeNull();
  });

  function links(name: string) {
    const role = name === "Organization" ? "list" : "navigation";
    return within(screen.getByRole(role, { name }))
      .getAllByRole("link")
      .map((link) => [link.textContent, link.getAttribute("href")]);
  }

  it("lists Home, Projects, Bots and People & teams, with Organization settings below (ADR-0204)", () => {
    renderNav("/console/orgs/acme");

    expect(links("Organization sections")).toEqual([
      ["Home", "/console/orgs/acme"],
      ["Projects", "/console/orgs/acme/projects"],
      ["Bots", "/console/orgs/acme/agents"],
      ["People & teams", "/console/orgs/acme/people"],
    ]);
    expect(links("Organization")).toEqual([
      ["Organization settings", "/console/orgs/acme/settings"],
    ]);
  });

  it.each([
    ["/console/orgs/acme/people", "People & teams", "page"],
    ["/console/orgs/acme/teams", "People & teams", "location"],
    ["/console/orgs/acme/teams/eng", "People & teams", "location"],
    ["/console/orgs/acme/agents/a1", "Bots", "location"],
    ["/console/orgs/acme/settings", "Organization settings", "page"],
    ["/console/orgs/acme/places", "Organization settings", "location"],
    ["/console/orgs/acme/audit", "Organization settings", "location"],
  ])("on %s marks %s as the %s", (pathname, label, current) => {
    renderNav(pathname);

    const marked = screen
      .getAllByRole("link")
      .filter((link) => link.hasAttribute("aria-current"));
    expect(marked.map((link) => link.textContent)).toEqual([label]);
    expect(marked[0]).toHaveAttribute("aria-current", current);
  });

  it("leads an entry to what the caller may read, drops one with nothing, and says so once", async () => {
    await act(async () => {
      renderNav("/console/orgs/acme", ORGS, [
        "agents",
        "people",
        "settings",
        "audit",
      ]);
    });

    expect(links("Organization sections")).toEqual([
      ["Home", "/console/orgs/acme"],
      ["Projects", "/console/orgs/acme/projects"],
      ["People & teams", "/console/orgs/acme/teams"],
    ]);
    expect(links("Organization")).toEqual([
      ["Organization settings", "/console/orgs/acme/places"],
    ]);
    expect(
      screen.getByText(
        "Bots, People, Settings and Audit log hidden: no policy lets you read them.",
      ),
    ).toBeInTheDocument();
  });

  it("says one hidden section in the singular", async () => {
    await act(async () => {
      renderNav("/console/orgs/acme", ORGS, ["permissions"]);
    });

    expect(
      screen.getByText("Permissions hidden: no policy lets you read it."),
    ).toBeInTheDocument();
  });

  it("lists every entry and no note before the server has answered", () => {
    // Control for the two above: with no report, nothing is left out.
    renderNav("/console/orgs/acme");

    expect(screen.getByRole("link", { name: "Bots" })).toBeInTheDocument();
    expect(screen.queryByText(/hidden: no policy/)).not.toBeInTheDocument();
  });

  it("offers no sections for an organization the caller does not hold", () => {
    renderNav("/console/orgs/globex/teams");

    expect(screen.queryByRole("link")).not.toBeInTheDocument();
  });

  it("keeps the sections when the organizations list was not answered", () => {
    // Control for the case above: an unanswered list says nothing about
    // whether the caller holds the organization.
    renderNav("/console/orgs/globex/teams", null);

    expect(screen.getByRole("link", { name: "Bots" })).toHaveAttribute(
      "href",
      "/console/orgs/globex/agents",
    );
  });

  it("renders nothing until an organization is selected", () => {
    renderNav("/console/orgs");

    expect(screen.queryByRole("link")).not.toBeInTheDocument();
  });
});
