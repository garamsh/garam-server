import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderToString } from "react-dom/server";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  ReportOrgShell,
  forgetOrgShells,
} from "@/app/console/_components/org-shell";
import {
  ShellSidebar,
  ShellSidebarFallback,
  ShellTopBar,
} from "@/app/console/_components/shell-sidebar";
import { MenuWidthProvider } from "@/lib/menu-width";
import { LocaleProvider } from "@/lib/messages/locale-context";
import type { OrgRole } from "@/app/console/_components/org-role";

const path = vi.hoisted(() => ({ current: "/console/orgs/acme", search: "" }));

vi.mock("next/navigation", () => ({
  usePathname: () => path.current,
  useRouter: () => ({ push: () => {} }),
  useSearchParams: () => new URLSearchParams(path.search),
}));
vi.mock("@/features/auth/actions", () => ({ logOut: vi.fn() }));
vi.mock("@/lib/set-locale", () => ({ setLocale: vi.fn() }));

const orgs = [
  { slug: "acme", name: "Acme" },
  { slug: "beta", name: "Beta" },
];

function sidebar(
  role: OrgRole | null,
  hidden: readonly string[] = [],
  locale: "en" | "ko" = "en",
) {
  return (
    <LocaleProvider locale={locale}>
      <ReportOrgShell
        org="acme"
        name="Acme"
        user={null}
        role={role}
        hidden={hidden}
      />
      <ShellSidebar orgs={orgs} nickname="sauce" />
    </LocaleProvider>
  );
}

function renderSidebar(
  role: OrgRole | null,
  hidden: readonly string[] = [],
  locale: "en" | "ko" = "en",
) {
  return render(sidebar(role, hidden, locale));
}

/** The menu's own rows: each entry's link, in order, both groups. */
function entries(names = ["My space", "Organization"]): string[] {
  return names.flatMap((name) => {
    const menu = screen.queryByRole("list", { name });
    if (!menu) return [];
    return within(menu)
      .getAllByRole("listitem")
      .filter((item) => item.parentElement === menu)
      .flatMap((item) => {
        const link = item.querySelector(":scope > div > a");
        return link ? [link.textContent ?? ""] : [];
      });
  });
}

beforeEach(() => {
  path.current = "/console/orgs/acme";
  path.search = "";
  forgetOrgShells();
});

describe("the sidebar's top and foot", () => {
  it("names the organization on screen and lists the others behind it", async () => {
    path.current = "/console/orgs/beta/people";
    const user = userEvent.setup();
    renderSidebar("member");

    await user.click(
      screen.getByRole("button", { name: "Beta, switch organization" }),
    );
    const menu = await screen.findByRole("menu");
    expect(
      within(menu).getByRole("menuitem", { name: /Acme/ }),
    ).toHaveAttribute("href", "/console/orgs/acme");
    expect(
      within(menu).getByRole("menuitem", { name: /Beta/ }),
    ).toHaveAttribute("aria-current", "true");
    expect(
      within(menu).getByRole("menuitem", { name: "New organization" }),
    ).toHaveAttribute("href", "/console/orgs");
  });

  it("has no rail: one sidebar, with search, settings and the account", () => {
    renderSidebar("member");

    expect(
      screen.getAllByRole("complementary", { name: "Sidebar" }),
    ).toHaveLength(1);
    expect(screen.getByRole("button", { name: /Find/ })).toHaveTextContent(
      /^Find$/,
    );
    expect(screen.getByRole("button", { name: "Settings" })).toBeVisible();
    expect(
      screen.getByRole("button", { name: "Your account" }),
    ).toHaveTextContent("sauce");
  });

  it("opens the command palette from its search field", async () => {
    const opened = vi.fn();
    window.addEventListener("garam:open-palette", opened);
    renderSidebar("member");

    await userEvent.click(screen.getByRole("button", { name: /Find/ }));

    expect(opened).toHaveBeenCalledTimes(1);
    window.removeEventListener("garam:open-palette", opened);
  });

  it("keeps the account reachable when the organizations were not read", () => {
    render(
      <LocaleProvider locale="en">
        <ShellSidebar orgs={null} nickname={null} />
      </LocaleProvider>,
    );

    expect(screen.getByRole("button", { name: "Your account" })).toBeVisible();
  });
});

describe("the menu", () => {
  it("lists the person's own entries, then the organization's", async () => {
    renderSidebar("admin");

    expect(entries(["My space"])).toEqual(["My documents", "Skills"]);
    expect(entries(["Organization"])).toEqual(["Teams", "Cowork"]);
    expect(screen.getByRole("link", { name: "My documents" })).toHaveAttribute(
      "href",
      "/console/documents",
    );
    await userEvent
      .setup()
      .click(screen.getByRole("button", { name: "Acme, switch organization" }));
    expect(screen.getByRole("menuitem", { name: /Acme/ })).toHaveAttribute(
      "href",
      "/console/orgs/acme",
    );
  });

  it("marks the Store's page once, on its own menu", () => {
    path.current = "/console/store";
    renderSidebar("member");

    const current = [...document.querySelectorAll('[aria-current="page"]')];
    expect(current).toHaveLength(1);
  });

  it("offers the Store in the account menu", async () => {
    renderSidebar("member");

    await userEvent.click(screen.getByRole("button", { name: "Your account" }));

    expect(screen.getByRole("menuitem", { name: "Store" })).toHaveAttribute(
      "href",
      "/console/store",
    );
  });

  it("opens a member's Teams on pages the server lets them read", () => {
    renderSidebar("member");

    expect(screen.getByRole("link", { name: "Teams" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/teams",
    );
  });

  it("shows the chosen organization's entries on a page of none", () => {
    path.current = "/console/skills";
    render(
      <LocaleProvider locale="en">
        <ShellSidebar orgs={orgs} nickname="sauce" chosen="beta" />
      </LocaleProvider>,
    );

    expect(screen.getByRole("link", { name: "Skills" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(screen.getByRole("link", { name: "Teams" })).toHaveAttribute(
      "href",
      "/console/orgs/beta/teams",
    );
  });

  it("keeps the organization this tab was in, whatever another tab chose since", () => {
    const view = renderSidebar("member");
    path.current = "/console/skills";
    // The cookie now names another tab's organization.
    view.rerender(
      <LocaleProvider locale="en">
        <ShellSidebar orgs={orgs} nickname="sauce" chosen="beta" />
      </LocaleProvider>,
    );

    expect(
      screen.getByRole("button", { name: "Acme, switch organization" }),
    ).toBeVisible();
    expect(
      screen.queryByRole("button", { name: "Beta, switch organization" }),
    ).toBeNull();
  });

  it("offers the way to the console to who manages, and no member", () => {
    const { unmount } = renderSidebar("admin");
    expect(screen.getByRole("link", { name: "Garam Console" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/members",
    );
    unmount();

    renderSidebar("member");
    expect(screen.queryByRole("link", { name: "Garam Console" })).toBeNull();
  });

  it("keeps one's own screens and the way to the console in the settings", () => {
    path.current = "/console/settings/profile";
    renderSidebar("owner");

    expect(screen.getByRole("link", { name: "Profile" })).toBeVisible();
    expect(screen.getByRole("link", { name: "Garam Console" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/members",
    );
    for (const name of ["Products", "Members", "General"]) {
      expect(screen.queryByRole("link", { name })).toBeNull();
    }
  });

  it("walks the menu in reading order from the keyboard", async () => {
    const user = userEvent.setup();
    renderSidebar("member");

    screen.getByRole("link", { name: "My documents" }).focus();
    for (const name of ["Skills", "Teams"]) {
      await user.tab();
      expect(screen.getByRole("link", { name })).toHaveFocus();
    }
    await user.tab();
    expect(screen.getByRole("link", { name: "Cowork" })).toHaveFocus();
  });

  it("is worded in Korean", () => {
    renderSidebar("admin", [], "ko");

    expect(entries(["내 공간", "조직"])).toEqual([
      "내 문서",
      "스킬",
      "팀",
      "Cowork",
    ]);
  });

  it("offers no organization's entries in one the caller does not hold", () => {
    path.current = "/console/orgs/gone";
    renderSidebar("owner");

    expect(screen.queryByRole("list", { name: "Organization" })).toBeNull();
    expect(screen.getByRole("list", { name: "My space" })).toBeVisible();
  });
});

describe("the sidebar as a sheet", () => {
  it("opens from the top bar's button with a title, and closes on a link", async () => {
    const user = userEvent.setup();
    render(
      <LocaleProvider locale="en">
        <ReportOrgShell
          org="acme"
          name="Acme"
          user={null}
          role="owner"
          hidden={[]}
        />
        <ShellTopBar orgs={orgs} nickname="sauce" />
      </LocaleProvider>,
    );

    await user.click(screen.getByRole("button", { name: "Sidebar" }));
    const sheet = await screen.findByRole("dialog", { name: "Sidebar" });
    await user.click(within(sheet).getByRole("link", { name: "Skills" }));

    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
  });
});

describe("the sheet and the palette", () => {
  it("closes the sheet when the palette opens, so only one dialog is up", async () => {
    const user = userEvent.setup();
    render(
      <LocaleProvider locale="en">
        <ShellTopBar orgs={orgs} nickname="sauce" />
      </LocaleProvider>,
    );
    await user.click(screen.getByRole("button", { name: "Sidebar" }));
    const sheet = await screen.findByRole("dialog", { name: "Sidebar" });
    const opened = vi.fn();
    window.addEventListener("garam:open-palette", opened);

    await user.click(within(sheet).getByRole("button", { name: /Find/ }));

    expect(opened).toHaveBeenCalledTimes(1);
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    window.removeEventListener("garam:open-palette", opened);
  });
});

describe("the sidebar's frame while it is read", () => {
  it("holds the top bar's height on a narrow screen, so the page does not move when the bar arrives", () => {
    const { container } = render(<ShellSidebarFallback />);
    const [bar, frame] = Array.from(container.children);
    expect(bar).toHaveClass("h-12", "md:hidden");
    expect(frame).toHaveClass("hidden", "md:flex");
  });

  it("is drawn by the server at the width the request's cookie kept", () => {
    const markup = renderToString(
      <MenuWidthProvider width={360}>
        <ShellSidebarFallback />
      </MenuWidthProvider>,
    );
    expect(markup).toContain("width:360px");
  });
});

describe("the menu before the page's report is in", () => {
  const unreported = () => (
    <LocaleProvider locale="en">
      <ShellSidebar orgs={orgs} nickname="sauce" />
    </LocaleProvider>
  );
  const row = (name: string) => screen.queryByRole("link", { name });
  // jsdom loads no stylesheet, so what hides a row is looked for.
  const held = (element: HTMLElement | null) =>
    element?.closest(".invisible") != null;

  it("draws no row whose address the report decides", () => {
    const view = render(unreported());
    path.current = "/console/orgs/acme/teams";
    view.rerender(unreported());

    expect(held(row("Teams"))).toBe(true);
    expect(held(screen.getByText("Skills"))).toBe(false);

    view.rerender(sidebar("owner"));

    expect(held(row("Teams"))).toBe(false);
    expect(row("Teams")).toHaveAttribute("href", "/console/orgs/acme/teams");
  });
});

describe("Cowork entered", () => {
  it("takes the column, and leads back to where it was entered from", () => {
    path.current = "/console/orgs/acme/teams";
    const view = renderSidebar("member");

    path.current = "/console/orgs/acme/cowork";
    view.rerender(sidebar("member"));

    expect(screen.getByRole("link", { name: "Back" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/teams",
    );
    const menu = screen.getByRole("navigation", { name: "Cowork" });
    expect(within(menu).getByRole("link", { name: "Recent" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    // The column's own rows are not drawn under it.
    expect(screen.queryByRole("list", { name: "My space" })).toBeNull();
  });

  it("holds the way to the files, marked while they are open", () => {
    path.current = "/console/orgs/acme/cowork/files";
    renderSidebar("member");

    const menu = screen.getByRole("navigation", { name: "Cowork" });
    const files = within(menu).getByRole("link", { name: "Files" });
    expect(files).toHaveAttribute("href", "/console/orgs/acme/cowork/files");
    expect(files).toHaveAttribute("aria-current", "page");
    expect(
      within(menu).getByRole("link", { name: "Recent" }),
    ).not.toHaveAttribute("aria-current");
  });

  it("leads back to the organization's home once another is chosen", () => {
    path.current = "/console/orgs/acme/teams";
    const view = renderSidebar("member");

    path.current = "/console/orgs/beta/cowork";
    view.rerender(sidebar("member"));

    expect(screen.getByRole("link", { name: "Back" })).toHaveAttribute(
      "href",
      "/console/orgs/beta",
    );
  });

  it("leads back to the organization's home after a reload", () => {
    // Another organization's screen leaves nothing kept, as a reload does.
    path.current = "/console/orgs/beta/cowork";
    renderSidebar("member").unmount();

    path.current = "/console/orgs/acme/cowork";
    renderSidebar("member");

    expect(screen.getByRole("link", { name: "Back" })).toHaveAttribute(
      "href",
      "/console/orgs/acme",
    );
  });

  it("is not entered for the organization's other pages", () => {
    path.current = "/console/orgs/acme/teams";
    renderSidebar("member");

    expect(screen.queryByRole("link", { name: "Back" })).toBeNull();
    expect(
      screen.getByRole("button", { name: "Cowork menu" }),
    ).toBeInTheDocument();
  });
});
