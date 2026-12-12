import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  ConsoleNav,
  SettingsNavLink,
} from "@/app/console/_components/console-nav";
import { ReportOrgShell } from "@/app/console/_components/org-shell";
import { SidebarProvider } from "@garam/design/ui/sidebar";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { stubLocalStorage } from "@garam/design/testing/storage";

const route = vi.hoisted(() => ({ pathname: "/console/orgs" }));

vi.mock("next/navigation", () => ({ usePathname: () => route.pathname }));

const ORGS = [{ slug: "acme", name: "Acme" }];

function renderNav(
  pathname: string,
  orgs: { slug: string; name: string }[] | null = ORGS,
  hidden?: string[],
) {
  route.pathname = pathname;
  return render(
    <TooltipProvider>
      <SidebarProvider>
        {hidden && (
          <ReportOrgShell
            org="acme"
            name={null}
            user={null}
            role={null}
            hidden={hidden}
          />
        )}
        <ConsoleNav orgs={orgs} />
        <SettingsNavLink orgs={orgs} />
      </SidebarProvider>
    </TooltipProvider>,
  );
}

describe("console navigation", () => {
  beforeEach(() => {
    stubLocalStorage();
    window.localStorage.clear();
  });

  function links(name: string) {
    const role = name === "Organization" ? "list" : "navigation";
    return within(screen.getByRole(role, { name }))
      .getAllByRole("link")
      .map((link) => [link.textContent, link.getAttribute("href")]);
  }

  it("lists Bots, with Settings below (ADR-0224)", () => {
    renderNav("/console/orgs/acme");

    expect(links("Organization sections")).toEqual([
      ["Bots", "/console/orgs/acme/agents"],
    ]);
    expect(links("Organization")).toEqual([
      ["Settings", "/console/orgs/acme/settings"],
    ]);
  });

  it.each([
    ["/console/orgs/acme/agents", "Bots", "page"],
    ["/console/orgs/acme/agents/a1", "Bots", "location"],
    ["/console/orgs/acme/settings", "Settings", "page"],
    ["/console/orgs/acme/people", "Settings", "location"],
    ["/console/orgs/acme/teams/eng", "Settings", "location"],
    ["/console/orgs/acme/projects", "Settings", "location"],
    ["/console/orgs/acme/audit", "Settings", "location"],
  ])("on %s marks %s as the %s", (pathname, label, current) => {
    renderNav(pathname);

    const marked = screen
      .getAllByRole("link")
      .filter((link) => link.hasAttribute("aria-current"));
    expect(marked.map((link) => link.textContent)).toEqual([label]);
    expect(marked[0]).toHaveAttribute("aria-current", current);
  });

  it("leads Settings to what the caller may read, drops an entry with nothing, and says so once", async () => {
    await act(async () => {
      renderNav("/console/orgs/acme", ORGS, ["agents", "settings", "audit"]);
    });

    expect(
      screen.queryByRole("navigation", { name: "Organization sections" }),
    ).not.toBeNull();
    expect(
      screen.queryByRole("link", { name: "Bots" }),
    ).not.toBeInTheDocument();
    expect(links("Organization")).toEqual([
      ["Settings", "/console/orgs/acme/people"],
    ]);
    expect(
      screen.getByText(
        "Bots, Settings and Audit log hidden: no policy lets you read them.",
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

  it("hides an entry through Edit menu, counts it, and brings it back on Reset", async () => {
    const user = userEvent.setup();
    renderNav("/console/orgs/acme");

    await user.click(screen.getByRole("button", { name: "Edit menu" }));
    await user.click(screen.getByRole("button", { name: "Hide Bots" }));
    await user.click(screen.getByRole("button", { name: "Done" }));

    expect(screen.queryByRole("link", { name: "Bots" })).toBeNull();
    const edit = screen.getByRole("button", { name: "Edit menu · 1 hidden" });

    await user.click(edit);
    await user.click(screen.getByRole("button", { name: "Reset" }));
    await user.click(screen.getByRole("button", { name: "Done" }));

    expect(screen.getByRole("link", { name: "Bots" })).toBeInTheDocument();
  });

  it("keeps the keyboard's place through opening and closing the editor", async () => {
    const user = userEvent.setup();
    renderNav("/console/orgs/acme");

    screen.getByRole("button", { name: "Edit menu" }).focus();
    await user.keyboard("{Enter}");
    expect(screen.getByRole("button", { name: "Done" })).toHaveFocus();

    screen.getByRole("button", { name: "Done" }).focus();
    await user.keyboard("{Enter}");
    expect(screen.getByRole("button", { name: "Edit menu" })).toHaveFocus();
  });

  it("leads Settings to the visitor's own where every section is denied", () => {
    renderNav("/console/orgs/acme", ORGS, [
      "settings",
      "people",
      "teams",
      "projects",
      "permissions",
      "places",
      "registered-bots",
      "apps",
      "consents",
      "audit",
    ]);

    expect(screen.getByRole("link", { name: "Settings" })).toHaveAttribute(
      "href",
      "/console/sessions",
    );
  });

  it("offers no sections for an organization the caller does not hold", () => {
    renderNav("/console/orgs/globex/teams");

    expect(
      screen.queryByRole("navigation", { name: "Organization sections" }),
    ).not.toBeInTheDocument();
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

  it("offers no menu until an organization is selected, only the visitor's settings", () => {
    renderNav("/console/orgs");

    expect(screen.getAllByRole("link")).toHaveLength(1);
    expect(screen.getByRole("link", { name: "Settings" })).toHaveAttribute(
      "href",
      "/console/sessions",
    );
  });
});
