import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ReportOrgShell } from "@/app/console/_components/org-shell";
import {
  ShellSidebar,
  ShellSidebarFallback,
  ShellTopBar,
} from "@/app/console/_components/shell-sidebar";
import { answerTasks, coworkTask } from "@/testing/mocks/cowork-tasks";
import { LocaleProvider } from "@/lib/messages/locale-context";
import type { OrgRole } from "@/app/console/_components/org-role";
import type { ShellChats } from "@/app/console/_components/org-shell";

const path = vi.hoisted(() => ({ current: "/console/orgs/acme", search: "" }));
const more = vi.hoisted(() => ({ moreChats: vi.fn() }));

vi.mock("next/navigation", () => ({
  usePathname: () => path.current,
  useRouter: () => ({ push: () => {} }),
  useSearchParams: () => new URLSearchParams(path.search),
}));
vi.mock("@/app/console/_components/load-more-chats", () => more);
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

/** The menu's own rows: each entry's link, in order. */
function entries(name = "Menu"): string[] {
  const menu = screen.getByRole("list", { name });
  return within(menu)
    .getAllByRole("listitem")
    .filter((item) => item.parentElement === menu)
    .flatMap((item) => {
      const link = item.querySelector(":scope > div > a");
      return link ? [link.textContent ?? ""] : [];
    });
}

beforeEach(() => {
  path.current = "/console/orgs/acme";
  path.search = "";
  more.moreChats.mockReset();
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
      within(menu).getByRole("menuitem", {
        name: "Join or create an organization",
      }),
    ).toHaveAttribute("href", "/console/orgs");
  });

  it("has no rail: one sidebar, with search, the store, settings and the account", () => {
    renderSidebar("member");

    expect(
      screen.getAllByRole("complementary", { name: "Sidebar" }),
    ).toHaveLength(1);
    expect(screen.getByRole("button", { name: /Search/ })).toHaveTextContent(
      /K$/,
    );
    expect(screen.getByRole("link", { name: "Store" })).toHaveAttribute(
      "href",
      "/console/store",
    );
    expect(screen.getByRole("button", { name: "App settings" })).toBeVisible();
    expect(
      screen.getByRole("button", { name: "Your account" }),
    ).toHaveTextContent("sauce");
  });

  it("opens the command palette from its search field", async () => {
    const opened = vi.fn();
    window.addEventListener("garam:open-palette", opened);
    renderSidebar("member");

    await userEvent.click(screen.getByRole("button", { name: /Search/ }));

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
  it("lists Chat, Inbox, Cowork and Bots, then Products, People and Admin", () => {
    renderSidebar("admin");

    expect(entries()).toEqual([
      "Chat",
      "Inbox",
      "Cowork",
      "Bots",
      "Products",
      "People",
      "Admin",
    ]);
    expect(screen.getByRole("link", { name: "Bots" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/agents",
    );
  });

  it("opens Inbox on the mail, and marks no entry where Home is on screen", () => {
    renderSidebar("member");

    expect(screen.getByRole("link", { name: "Inbox" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/mail",
    );
    expect(screen.getByRole("link", { name: "Inbox" })).not.toHaveAttribute(
      "aria-current",
    );
  });

  it("marks one row as the page on screen, the switcher's organization aside", async () => {
    const user = userEvent.setup();
    path.current = "/console/orgs/acme/mail";
    renderSidebar("owner");

    await user.click(
      screen.getByRole("button", { name: "Acme, switch organization" }),
    );
    await screen.findByRole("menu");

    const current = [...document.querySelectorAll('[aria-current="page"]')].map(
      (element) => element.textContent,
    );
    expect(current).toEqual(["Inbox"]);
  });

  it("marks the Store's page once, on its own menu and not its icon", () => {
    path.current = "/console/store";
    renderSidebar("member");

    const current = [...document.querySelectorAll('[aria-current="page"]')];
    expect(current).toHaveLength(1);
    expect(screen.getByRole("link", { name: "Store" })).not.toHaveAttribute(
      "aria-current",
    );
  });

  it("leaves Admin out for a member and until the role reads administrator", () => {
    renderSidebar("member");
    expect(entries()).not.toContain("Admin");
  });

  it("offers no fold where an entry holds one page, nor on Admin, which is always open", () => {
    renderSidebar("admin");

    expect(screen.queryByRole("button", { name: "Open Inbox" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Open Bots" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Open People" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Open Admin" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Close Admin" })).toBeNull();
    expect(screen.getByRole("list", { name: "Admin" })).toBeVisible();
  });

  it("lists Admin in one level under four headings", () => {
    renderSidebar("admin");

    const admin = screen.getByRole("list", { name: "Admin" });
    expect(
      within(admin)
        .getAllByRole("link")
        .map((link) => link.textContent),
    ).toEqual([
      "Members",
      "Teams",
      "Permissions",
      "Access log",
      "Bot clusters",
      "Apps",
      "Settings",
    ]);
    for (const heading of ["People", "Access", "Running", "Organization"]) {
      expect(within(admin).getByText(heading)).toBeVisible();
    }
    expect(
      within(admin).getByRole("link", { name: "Access log" }),
    ).toHaveAttribute("href", "/console/orgs/acme/audit");
  });

  it("marks the row a page without a row of its own belongs to", () => {
    path.current = "/console/orgs/acme/registered-bots";
    renderSidebar("owner");

    expect(screen.getByRole("link", { name: "Members" })).toHaveAttribute(
      "aria-current",
      "page",
    );
  });

  it("unfolds an entry in place and folds it again", async () => {
    const user = userEvent.setup();
    renderSidebar("admin");
    const fold = screen.getByRole("button", { name: "Open Chat" });
    expect(fold).toHaveAttribute("aria-expanded", "false");

    await user.click(fold);

    const opened = screen.getByRole("button", { name: "Close Chat" });
    expect(opened).toHaveAttribute("aria-expanded", "true");

    await user.click(opened);
    expect(screen.getByRole("button", { name: "Open Chat" })).toHaveAttribute(
      "aria-expanded",
      "false",
    );
  });

  it("opens the entry the page on screen is inside, and marks the page", () => {
    path.current = "/console/orgs/acme/clusters";
    renderSidebar("owner");

    expect(screen.getByRole("list", { name: "Admin" })).toBeVisible();
    expect(screen.getByRole("link", { name: "Bot clusters" })).toHaveAttribute(
      "aria-current",
      "page",
    );
  });

  it("never folds the entry that holds the page on screen", () => {
    path.current = "/console/orgs/acme/members";
    renderSidebar("owner");

    expect(screen.getByRole("list", { name: "Admin" })).toBeVisible();
    expect(screen.getByRole("link", { name: "Members" })).toHaveAttribute(
      "aria-current",
      "page",
    );
  });

  it("keeps what the caller unfolded for each organization apart", async () => {
    const user = userEvent.setup();
    const view = renderSidebar("owner");
    await user.click(screen.getByRole("button", { name: "Open Chat" }));
    expect(screen.getByRole("button", { name: "Close Chat" })).toBeVisible();

    path.current = "/console/orgs/beta";
    view.rerender(sidebar("owner"));
    expect(screen.queryByRole("button", { name: "Close Chat" })).toBeNull();

    path.current = "/console/orgs/acme";
    view.rerender(sidebar("owner"));
    expect(screen.getByRole("button", { name: "Close Chat" })).toBeVisible();
  });

  it("leaves out a list the server denies the caller", () => {
    renderSidebar("admin", ["audit"]);

    expect(screen.queryByRole("link", { name: "Access log" })).toBeNull();
  });

  it("walks the menu in reading order from the keyboard", async () => {
    const user = userEvent.setup();
    renderSidebar("member");

    screen.getByRole("link", { name: "Chat" }).focus();
    await user.tab();
    expect(screen.getByRole("button", { name: "Open Chat" })).toHaveFocus();
    await user.tab();
    expect(screen.getByRole("link", { name: "Inbox" })).toHaveFocus();
    await user.tab();
    expect(screen.getByRole("link", { name: "Cowork" })).toHaveFocus();
    await user.tab();
    expect(screen.getByRole("link", { name: "Bots" })).toHaveFocus();
  });

  it("is worded in Korean", () => {
    renderSidebar("admin", [], "ko");

    expect(entries("메뉴")).toEqual([
      "채팅",
      "받은 편지함",
      "Cowork",
      "봇",
      "제품",
      "사람",
      "관리",
    ]);
  });

  it("offers no menu outside an organization or in one the caller does not hold", () => {
    path.current = "/console/orgs/gone";
    renderSidebar("owner");

    expect(screen.queryByRole("list", { name: "Menu" })).toBeNull();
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
    await user.click(within(sheet).getByRole("link", { name: "Bots" }));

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

    await user.click(within(sheet).getByRole("button", { name: /Search/ }));

    expect(opened).toHaveBeenCalledTimes(1);
    await waitFor(() =>
      expect(screen.queryByRole("dialog")).not.toBeInTheDocument(),
    );
    window.removeEventListener("garam:open-palette", opened);
  });
});

const ENG = "grn:acme/iam/group/eng";
const MINA = "grn:root/iam/user/mina";
const OPS = "grn:acme/iam/registered-bot/ops";

const chats: ShellChats = {
  rows: [
    { with: ENG, group: true, name: "eng", unread: 3, last: "ship it" },
    { with: MINA, group: false, name: "Mina", unread: 0, last: "ok" },
    { with: OPS, group: false, name: "Ops", unread: 1, last: null },
  ],
  next: null,
  unread: 4,
};

function renderChat(shellChats: ShellChats | null | undefined = chats) {
  path.current = "/console/orgs/acme/chat";
  return render(
    <LocaleProvider locale="en">
      <ReportOrgShell
        org="acme"
        name="Acme"
        user={null}
        role="member"
        hidden={[]}
        chats={shellChats}
      />
      <ShellSidebar orgs={orgs} nickname="sauce" />
    </LocaleProvider>,
  );
}

describe("the sidebar under Chat", () => {
  it("lists the teams and the direct chats with their unread counts", () => {
    renderChat();

    const list = screen.getByRole("navigation", { name: "Chat list" });
    const groups = within(list).getByRole("heading", { name: "Groups" });
    const direct = within(list).getByRole("heading", { name: "Direct" });
    expect(groups).toBeInTheDocument();
    expect(direct).toBeInTheDocument();
    const eng = within(list).getByRole("link", { name: /eng/ });
    expect(eng).toHaveAttribute(
      "href",
      "/console/orgs/acme/chat?with=" + encodeURIComponent(ENG),
    );
    expect(within(eng).getByText("3 unread")).toBeInTheDocument();
    expect(within(list).getByRole("link", { name: /Mina/ })).toHaveAttribute(
      "href",
      "/console/orgs/acme/chat?with=" + encodeURIComponent(MINA),
    );
    expect(
      within(list).queryByText("0 unread"),
      "a chat with nothing unread shows no count",
    ).not.toBeInTheDocument();
    expect(within(list).getByText("1 unread")).toBeInTheDocument();
  });

  it("marks the chat that is open", () => {
    path.search = "with=" + encodeURIComponent(MINA);
    renderChat();

    expect(screen.getByRole("link", { name: /Mina/ })).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(screen.getByRole("link", { name: /eng/ })).not.toHaveAttribute(
      "aria-current",
    );
  });

  it("opens a new chat from the first row under it", () => {
    renderChat();

    expect(screen.getByRole("link", { name: "New chat" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/chat?new=1",
    );
  });

  it("holds only New chat when there is no chat yet, the page saying the rest", () => {
    renderChat({ rows: [], next: null, unread: 0 });

    expect(screen.getByRole("link", { name: "New chat" })).toBeVisible();
    expect(screen.queryByText("No chat yet.")).toBeNull();
  });

  it("leaves New chat out where the organization has no bot to chat with", () => {
    renderChat({ rows: [], next: null, unread: 0, bots: false });

    expect(screen.queryByRole("link", { name: "New chat" })).toBeNull();
  });

  it("says the chats could not be read rather than showing none", () => {
    renderChat(null);

    expect(screen.getByText("Couldn't read the chats.")).toBeInTheDocument();
    expect(screen.queryByText("No chat yet.")).not.toBeInTheDocument();
  });

  it("reads the next page by its cursor and adds it below", async () => {
    more.moreChats.mockResolvedValue({
      rows: [{ with: OPS, group: false, name: "Late", unread: 0, last: null }],
      next: null,
      unread: 4,
    });
    renderChat({ ...chats, next: "cursor-2" });

    await userEvent.click(screen.getByRole("button", { name: "More chats" }));

    expect(more.moreChats).toHaveBeenCalledWith("acme", "cursor-2");
    expect(
      await screen.findByRole("link", { name: /Late/ }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /eng/ })).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "More chats" }),
      "the last page has no more",
    ).not.toBeInTheDocument();
  });

  it("keeps what it has and says so when the next page cannot be read", async () => {
    more.moreChats.mockResolvedValue(null);
    renderChat({ ...chats, next: "cursor-2" });

    await userEvent.click(screen.getByRole("button", { name: "More chats" }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Couldn't read more chats.",
    );
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "More chats" })).toBeEnabled(),
    );
    expect(screen.getByRole("link", { name: /eng/ })).toBeInTheDocument();
  });

  it("keeps the chats folded on every other page", () => {
    path.current = "/console/orgs/acme/agents";
    render(
      <LocaleProvider locale="en">
        <ReportOrgShell
          org="acme"
          name="Acme"
          user={null}
          role="member"
          hidden={[]}
          chats={chats}
        />
        <ShellSidebar orgs={orgs} nickname="sauce" />
      </LocaleProvider>,
    );

    expect(screen.getByRole("button", { name: "Open Chat" })).toHaveAttribute(
      "aria-expanded",
      "false",
    );
    expect(screen.getByRole("link", { name: "Bots" })).toHaveAttribute(
      "aria-current",
      "page",
    );
  });
});

describe("the menu's Chat row", () => {
  function renderMenu(unread: number) {
    path.current = "/console/orgs/acme";
    return render(
      <LocaleProvider locale="en">
        <ReportOrgShell
          org="acme"
          name="Acme"
          user={null}
          role="member"
          hidden={[]}
          chats={{ ...chats, unread }}
        />
        <ShellSidebar orgs={orgs} nickname="sauce" />
      </LocaleProvider>,
    );
  }

  it("carries the unread count over every conversation", () => {
    renderMenu(9);

    const menu = screen.getByRole("list", { name: "Menu" });
    const chat = within(menu).getByRole("link", { name: /^Chat/ });
    expect(
      within(chat).getByText("9 unread"),
      "the whole count, not the page's rows (4)",
    ).toBeInTheDocument();
  });

  it("carries no badge where nothing is unread", () => {
    renderMenu(0);

    const menu = screen.getByRole("list", { name: "Menu" });
    expect(
      within(within(menu).getByRole("link", { name: /^Chat/ })).queryByText(
        /unread/,
      ),
    ).toBeNull();
  });
});

describe("the sidebar's frame while it is read", () => {
  it("holds the top bar's height on a narrow screen, so the page does not move when the bar arrives", () => {
    const { container } = render(<ShellSidebarFallback />);
    const [bar, frame] = Array.from(container.children);
    expect(bar).toHaveClass("h-12", "md:hidden");
    expect(frame).toHaveClass("hidden", "md:flex");
  });
});

describe("the menu's Inbox row", () => {
  it("carries the number of the person's turn", async () => {
    answerTasks([coworkTask({ page: "p-1", title: "Review" })]);
    renderSidebar("member");

    const row = await screen.findByText("1 waiting for you");
    expect(row.closest("li")).toHaveTextContent("Inbox");
  });
});
