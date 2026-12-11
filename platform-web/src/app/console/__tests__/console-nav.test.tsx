import { act, fireEvent, render, screen, within } from "@testing-library/react";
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
  cowork?: string,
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
        <ConsoleNav orgs={orgs} cowork={cowork} />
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

  it("lists Chat, Documents and Bots, with Settings below (ADR-0224)", () => {
    renderNav("/console/orgs/acme", ORGS, undefined, "https://cowork.example/");

    expect(links("Organization sections")).toEqual([
      ["Chat", "https://cowork.example/acme/channels"],
      ["Documents", "https://cowork.example/acme"],
      ["Bots", "/console/orgs/acme/agents"],
    ]);
    expect(links("Organization")).toEqual([
      ["Settings", "/console/orgs/acme/settings"],
    ]);
  });

  it("offers no Chat or Documents where cowork is not served", () => {
    renderNav("/console/orgs/acme");

    expect(links("Organization sections")).toEqual([
      ["Bots", "/console/orgs/acme/agents"],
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
      renderNav(
        "/console/orgs/acme",
        ORGS,
        ["agents", "settings", "audit"],
        "https://cowork.example",
      );
    });

    expect(links("Organization sections").map(([label]) => label)).toEqual([
      "Chat",
      "Documents",
    ]);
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
    renderNav("/console/orgs/acme", ORGS, undefined, "https://cowork.example");

    await user.click(screen.getByRole("button", { name: "Edit menu" }));
    await user.click(screen.getByRole("button", { name: "Hide Documents" }));
    await user.click(screen.getByRole("button", { name: "Done" }));

    expect(screen.queryByRole("link", { name: "Documents" })).toBeNull();
    const edit = screen.getByRole("button", { name: "Edit menu · 1 hidden" });

    await user.click(edit);
    await user.click(screen.getByRole("button", { name: "Reset" }));
    await user.click(screen.getByRole("button", { name: "Done" }));

    expect(screen.getByRole("link", { name: "Documents" })).toBeInTheDocument();
  });

  it("moves an entry with the arrow buttons and keeps the order", async () => {
    const user = userEvent.setup();
    const first = renderNav(
      "/console/orgs/acme",
      ORGS,
      undefined,
      "https://cowork.example",
    );

    await user.click(screen.getByRole("button", { name: "Edit menu" }));
    await user.click(screen.getByRole("button", { name: "Move Bots up" }));
    await user.click(screen.getByRole("button", { name: "Done" }));
    first.unmount();
    renderNav("/console/orgs/acme", ORGS, undefined, "https://cowork.example");

    expect(links("Organization sections").map(([label]) => label)).toEqual([
      "Chat",
      "Bots",
      "Documents",
    ]);
  });

  it("reorders an entry dropped onto another", async () => {
    const user = userEvent.setup();
    renderNav("/console/orgs/acme", ORGS, undefined, "https://cowork.example");

    await user.click(screen.getByRole("button", { name: "Edit menu" }));
    const rows = within(
      screen.getByRole("list", { name: "Edit menu" }),
    ).getAllByRole("listitem");
    fireEvent.dragStart(rows[2]);
    fireEvent.drop(rows[0]);
    await user.click(screen.getByRole("button", { name: "Done" }));

    expect(links("Organization sections").map(([label]) => label)).toEqual([
      "Bots",
      "Chat",
      "Documents",
    ]);
  });

  it("keeps the keyboard's place through opening, moving and closing", async () => {
    const user = userEvent.setup();
    renderNav("/console/orgs/acme", ORGS, undefined, "https://cowork.example");

    screen.getByRole("button", { name: "Edit menu" }).focus();
    await user.keyboard("{Enter}");
    expect(screen.getByRole("button", { name: "Done" })).toHaveFocus();

    // Bots reaches the top, where its button has nowhere left to go.
    const up = screen.getByRole("button", { name: "Move Bots up" });
    up.focus();
    await user.keyboard("{Enter}{Enter}");
    const moved = screen.getByRole("button", { name: "Move Bots up" });
    expect(moved).toHaveAttribute("aria-disabled", "true");
    expect(moved).toHaveFocus();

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
