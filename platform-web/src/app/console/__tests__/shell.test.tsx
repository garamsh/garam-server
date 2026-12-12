import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ShellListSheet } from "@/app/console/_components/shell-list";
import { ReportOrgShell } from "@/app/console/_components/org-shell";
import { ShellList } from "@/app/console/_components/shell-list";
import { ShellRail } from "@/app/console/_components/shell-rail";
import { LocaleProvider } from "@/lib/messages/locale-context";
import type { OrgRole } from "@/app/console/_components/org-role";

const path = vi.hoisted(() => ({ current: "/console/orgs/acme" }));

vi.mock("next/navigation", () => ({
  usePathname: () => path.current,
  useRouter: () => ({ push: () => {} }),
}));
vi.mock("@/features/auth/actions", () => ({ logOut: vi.fn() }));
vi.mock("@/lib/set-locale", () => ({ setLocale: vi.fn() }));

const orgs = [
  { slug: "acme", name: "Acme" },
  { slug: "beta", name: "Beta" },
];

function renderList(
  role: OrgRole | null,
  hidden: readonly string[] = [],
  locale: "en" | "ko" = "en",
) {
  return render(
    <LocaleProvider locale={locale}>
      <ReportOrgShell
        org="acme"
        name="Acme"
        user={null}
        role={role}
        hidden={hidden}
      />
      <ShellList orgs={orgs} />
    </LocaleProvider>,
  );
}

beforeEach(() => {
  path.current = "/console/orgs/acme";
});

describe("the rail", () => {
  it("links each organization and marks the one on screen", () => {
    path.current = "/console/orgs/beta/people";
    render(
      <LocaleProvider locale="en">
        <ShellRail orgs={orgs} nickname="sauce" />
      </LocaleProvider>,
    );

    expect(screen.getByRole("link", { name: "Beta" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(screen.getByRole("link", { name: "Acme" })).not.toHaveAttribute(
      "aria-current",
    );
    expect(
      screen.getByRole("link", { name: "Join or create an organization" }),
    ).toHaveAttribute("href", "/console/orgs");
  });

  it("puts the app's settings and the account at its foot", () => {
    render(
      <LocaleProvider locale="en">
        <ShellRail orgs={orgs} nickname="sauce" />
      </LocaleProvider>,
    );

    expect(
      screen.getByRole("button", { name: "App settings" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Your account" }),
    ).toBeInTheDocument();
  });

  it("keeps the account reachable when the organizations were not read", () => {
    render(
      <LocaleProvider locale="ko">
        <ShellRail orgs={null} nickname={null} />
      </LocaleProvider>,
    );

    expect(screen.getByRole("button", { name: "내 계정" })).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "조직 참여 또는 만들기" }),
    ).toBeInTheDocument();
  });
});

describe("the list column", () => {
  it("opens on the organization's menu with Admin for an administrator", () => {
    renderList("admin");

    const menu = screen.getByRole("list", { name: "Menu" });
    expect(
      within(menu)
        .getAllByRole("link")
        .map((link) => link.textContent),
    ).toEqual(["Chat", "Bots", "People", "Products", "Admin"]);
    expect(within(menu).getByRole("link", { name: "Bots" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/agents",
    );
  });

  it("leaves Admin out for a member", () => {
    renderList("member");

    expect(
      screen.queryByRole("link", { name: "Admin" }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: "People" })).toBeInTheDocument();
  });

  it("drills into an entry and goes back to the menu", async () => {
    path.current = "/console/orgs/acme/agents";
    renderList("owner");

    const back = screen.getByRole("link", { name: "Bots, back to the menu" });
    expect(back).toHaveTextContent("Bots");
    expect(back).toHaveAttribute("href", "/console/orgs/acme");
    expect(screen.getByRole("link", { name: "Bots" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(screen.getByRole("link", { name: "New bot" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/agents/new",
    );
  });

  it("leaves out a list the server denies the caller", () => {
    path.current = "/console/orgs/acme/settings";
    renderList("owner", ["audit", "places"]);

    const list = screen.getByRole("list", { name: "Admin" });
    const labels = within(list)
      .getAllByRole("link")
      .map((l) => l.textContent);
    expect(labels).not.toContain("Access log");
    expect(labels).not.toContain("Places");
    expect(labels).toContain("Groups");
  });

  it("keeps Admin out until the role reads administrator", () => {
    // Before the organization's layout has reported, and for a caller
    // whose member read failed, the role is not known.
    const first = render(
      <LocaleProvider locale="en">
        <ShellList orgs={orgs} />
      </LocaleProvider>,
    );
    expect(screen.queryByRole("link", { name: "Admin" })).toBeNull();
    expect(screen.getByRole("link", { name: "People" })).toBeInTheDocument();
    first.unmount();

    renderList(null);
    expect(screen.queryByRole("link", { name: "Admin" })).toBeNull();
  });

  it("pins Admin to the bottom of the menu, apart from the rest", () => {
    renderList("owner");

    const menu = screen.getByRole("list", { name: "Menu" });
    const admin = within(menu).getByRole("link", { name: "Admin" });
    expect(admin.closest("li")).toHaveClass("mt-auto");
    expect(
      within(menu).getByRole("link", { name: "People" }).closest("li"),
    ).not.toHaveClass("mt-auto");
  });

  it("shows the rest of Admin one level down, under Settings", () => {
    path.current = "/console/orgs/acme/audit";
    renderList("admin");

    const list = screen.getByRole("list", { name: "Admin" });
    expect(
      within(list)
        .getAllByRole("link")
        .map((link) => link.textContent),
    ).toEqual([
      "Overview",
      "Members",
      "Bots",
      "Requests",
      "Settings",
      "Groups",
      "Projects",
      "Places",
      "Apps",
      "Permissions",
      "App access",
      "Access log",
    ]);
    expect(
      within(list).getByRole("link", { name: "Access log" }),
    ).toHaveAttribute("aria-current", "page");
    expect(within(list).getByRole("link", { name: "Groups" })).toHaveClass(
      "pl-8",
    );
    expect(
      within(list).getByRole("link", { name: "Settings" }),
    ).not.toHaveClass("pl-8");
  });

  it("falls back to the menu for a member who opens an Admin address", () => {
    path.current = "/console/orgs/acme/audit";
    renderList("member");

    const menu = screen.getByRole("list", { name: "Menu" });
    expect(within(menu).queryByRole("link", { name: "Admin" })).toBeNull();
    expect(screen.queryByRole("link", { name: "Access log" })).toBeNull();
    expect(screen.queryByRole("link", { name: /back to the menu/ })).toBeNull();
  });

  it("is a landmark of its own, named for the menu", () => {
    renderList("admin");

    expect(
      screen.getByRole("complementary", { name: "Menu" }),
    ).toBeInTheDocument();
  });

  it("walks the menu in reading order from the keyboard", async () => {
    const user = userEvent.setup();
    renderList("admin");

    await user.tab();
    expect(screen.getByRole("link", { name: "Chat" })).toHaveFocus();
    await user.tab();
    expect(screen.getByRole("link", { name: "Bots" })).toHaveFocus();
    await user.tab();
    expect(screen.getByRole("link", { name: "People" })).toHaveFocus();
    await user.tab();
    expect(screen.getByRole("link", { name: "Products" })).toHaveFocus();
    await user.tab();
    expect(screen.getByRole("link", { name: "Admin" })).toHaveFocus();
  });

  it("names the way back with the name it shows", () => {
    path.current = "/console/orgs/acme/people";
    renderList("member");

    const back = screen.getByRole("link", { name: /back to the menu/ });
    expect(back).toHaveTextContent("People");
    expect(back.getAttribute("aria-label")).toContain("People");
  });

  it("is worded in Korean", () => {
    renderList("admin", [], "ko");

    expect(screen.getByRole("link", { name: "봇" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "관리" })).toBeInTheDocument();
  });

  it("is absent outside an organization", () => {
    path.current = "/console/orgs";
    renderList("owner");

    expect(screen.queryByRole("complementary")).not.toBeInTheDocument();
  });
});

describe("the list column as a sheet", () => {
  function renderSheet() {
    return render(
      <LocaleProvider locale="en">
        <ReportOrgShell
          org="acme"
          name="Acme"
          user={null}
          role="owner"
          hidden={[]}
        />
        <ShellListSheet orgs={orgs} />
      </LocaleProvider>,
    );
  }

  it("opens from the rail's button with a title, and closes on a link", async () => {
    const user = userEvent.setup();
    renderSheet();

    await user.click(screen.getByRole("button", { name: "Menu" }));
    const dialog = await screen.findByRole("dialog", { name: "Menu" });
    expect(
      within(dialog).getByRole("link", { name: "Bots" }),
    ).toBeInTheDocument();

    await user.click(within(dialog).getByRole("link", { name: "Bots" }));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("is absent outside an organization", () => {
    path.current = "/console/orgs";
    renderSheet();

    expect(screen.queryByRole("button", { name: "Menu" })).toBeNull();
  });
});

describe("the list column of an organization the caller does not hold", () => {
  it("offers no menu", () => {
    path.current = "/console/orgs/gone";
    renderList("owner");

    expect(
      screen.queryByRole("link", { name: "Bots" }),
    ).not.toBeInTheDocument();
  });
});
