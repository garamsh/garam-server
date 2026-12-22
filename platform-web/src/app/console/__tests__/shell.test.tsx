import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ReportShellCowork } from "@/app/console/_components/cowork/report";
import { ReportOrgShell } from "@/app/console/_components/org-shell";
import {
  ShellSidebar,
  ShellSidebarFallback,
  ShellTopBar,
} from "@/app/console/_components/shell-sidebar";
import { coworkPage } from "@/testing/mocks/cowork";
import { answerTasks, coworkTask } from "@/testing/mocks/cowork-tasks";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { LocaleProvider } from "@/lib/messages/locale-context";
import type { OrgRole } from "@/app/console/_components/org-role";
import type { ShellChats } from "@/app/console/_components/org-shell";

const path = vi.hoisted(() => ({ current: "/console/orgs/acme", search: "" }));
const more = vi.hoisted(() => ({ moreChats: vi.fn() }));
const bots = vi.hoisted(() => ({ shellBots: vi.fn() }));

vi.mock("next/navigation", () => ({
  usePathname: () => path.current,
  useRouter: () => ({ push: () => {} }),
  useSearchParams: () => new URLSearchParams(path.search),
}));
vi.mock("@/app/console/_components/load-more-chats", () => more);
vi.mock("@/app/console/_components/read-shell-bots", () => bots);
vi.mock("@/features/auth/actions", () => ({ logOut: vi.fn() }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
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
  bots.shellBots.mockReset();
  bots.shellBots.mockResolvedValue(null);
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

  it("unfolds the entry that holds the page and no other", () => {
    path.current = "/console/orgs/acme/agents";
    const view = renderSidebar("admin");
    expect(screen.queryByRole("list", { name: "Admin" })).toBeNull();

    path.current = "/console/orgs/acme/teams";
    view.rerender(sidebar("admin"));
    expect(screen.getByRole("list", { name: "Admin" })).toBeVisible();

    path.current = "/console/orgs/acme/agents";
    view.rerender(sidebar("admin"));
    expect(
      screen.queryByRole("list", { name: "Admin" }),
      "nothing stays unfolded behind",
    ).toBeNull();
  });

  it("lists Admin in one level under four headings", () => {
    path.current = "/console/orgs/acme/overview";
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

  it("opens the entry the page on screen is inside, and marks the page", () => {
    path.current = "/console/orgs/acme/clusters";
    renderSidebar("owner");

    expect(screen.getByRole("list", { name: "Admin" })).toBeVisible();
    expect(screen.getByRole("link", { name: "Bot clusters" })).toHaveAttribute(
      "aria-current",
      "page",
    );
  });

  it("leaves out a list the server denies the caller", () => {
    path.current = "/console/orgs/acme/overview";
    renderSidebar("admin", ["audit"]);

    expect(screen.getByRole("link", { name: "Apps" })).toBeVisible();
    expect(screen.queryByRole("link", { name: "Access log" })).toBeNull();
  });

  it("walks the menu in reading order from the keyboard", async () => {
    const user = userEvent.setup();
    renderSidebar("member");

    screen.getByRole("link", { name: "Chat" }).focus();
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
    {
      with: ENG,
      group: true,
      name: "eng",
      unread: 3,
      last: "ship it",
      at: null,
    },
    { with: MINA, group: false, name: "Mina", unread: 0, last: "ok", at: null },
    { with: OPS, group: false, name: "Ops", unread: 1, last: null, at: null },
  ],
  next: null,
  unread: 4,
};

function chatSidebar(shellChats: ShellChats | null | undefined) {
  return (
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
    </LocaleProvider>
  );
}

function renderChat(shellChats: ShellChats | null | undefined = chats) {
  path.current = "/console/orgs/acme/chat";
  return render(chatSidebar(shellChats));
}

describe("the sidebar under Chat", () => {
  it("lists every chat in one list, in the server's order, with its unread count", () => {
    renderChat();

    const list = screen.getByRole("navigation", { name: "Chat list" });
    expect(within(list).queryByRole("heading")).toBeNull();
    expect(
      within(list)
        .getAllByRole("link")
        .map((link) => link.getAttribute("href")?.split("with=")[1]),
    ).toEqual([ENG, MINA, OPS].map(encodeURIComponent));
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

  it("starts a new chat from the + on Chat's row", () => {
    renderChat();

    expect(screen.getByRole("link", { name: "New chat" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/chat?new=1",
    );
  });

  it("keeps the + when there is no chat yet, the page saying the rest", () => {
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
      rows: [
        {
          with: "grn:acme/iam/registered-bot/late",
          group: false,
          name: "Late",
          unread: 0,
          last: null,
          at: null,
        },
      ],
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

  it("keeps the added chats through a new read of the first page, each once", async () => {
    const LATE = "grn:acme/iam/registered-bot/late";
    more.moreChats.mockResolvedValue({
      rows: [
        {
          with: LATE,
          group: false,
          name: "Late",
          unread: 2,
          last: null,
          at: null,
        },
        {
          with: "grn:x",
          group: false,
          name: "Last",
          unread: 0,
          last: null,
          at: null,
        },
      ],
      next: "cursor-3",
      unread: 6,
    });
    const view = renderChat({ ...chats, next: "cursor-2" });
    await userEvent.click(screen.getByRole("button", { name: "More chats" }));
    await screen.findByRole("link", { name: /Late/ });

    // Late has the newest word now, and pushes Ops off the first page.
    const first = {
      with: LATE,
      group: false,
      name: "Late",
      unread: 3,
      last: null,
      at: null,
    };
    view.rerender(
      chatSidebar({
        rows: [first, ...chats.rows.slice(0, 2)],
        next: "cursor-2b",
        unread: 7,
      }),
    );

    const list = screen.getByRole("navigation", { name: "Chat list" });
    expect(
      within(list)
        .getAllByRole("link")
        .map((link) => link.textContent),
    ).toEqual(["Late3 unread", "eng3 unread", "MIMina", "Ops1 unread", "Last"]);
    await userEvent.click(screen.getByRole("button", { name: "More chats" }));
    expect(more.moreChats).toHaveBeenLastCalledWith("acme", "cursor-3");
  });

  it("counts an added chat read once it is opened", async () => {
    const LATE = "grn:acme/iam/registered-bot/late";
    more.moreChats.mockResolvedValue({
      rows: [
        {
          with: LATE,
          group: false,
          name: "Late",
          unread: 2,
          last: null,
          at: null,
        },
      ],
      next: null,
      unread: 6,
    });
    const view = renderChat({ ...chats, next: "cursor-2" });
    await userEvent.click(screen.getByRole("button", { name: "More chats" }));
    expect(await screen.findByText("2 unread")).toBeInTheDocument();

    path.search = "with=" + encodeURIComponent(LATE);
    view.rerender(chatSidebar({ ...chats }));
    path.search = "";
    view.rerender(chatSidebar({ ...chats }));

    expect(screen.queryByText("2 unread")).toBeNull();
  });

  it("keeps the menu, the names and the chats through a redraw that could not read them", () => {
    const view = renderChat();
    view.rerender(
      <LocaleProvider locale="en">
        <ReportOrgShell
          missed
          org="acme"
          name={null}
          user={null}
          role={null}
          hidden={[]}
          chats={null}
        />
        <ShellSidebar orgs={null} nickname={null} />
      </LocaleProvider>,
    );

    expect(screen.getByRole("link", { name: /eng/ })).toBeVisible();
    expect(
      screen.getByRole("button", { name: "Acme, switch organization" }),
    ).toBeVisible();
    expect(
      screen.getByRole("button", { name: "Your account" }),
    ).toHaveTextContent("sauce");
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

    expect(screen.queryByRole("navigation", { name: "Chat list" })).toBeNull();
    expect(screen.getByRole("link", { name: "All bots" })).toHaveAttribute(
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

  it("shows the unread as a dot, its number said and not drawn", () => {
    renderMenu(9);

    const menu = screen.getByRole("list", { name: "Menu" });
    const chat = within(menu).getByRole("link", { name: /^Chat/ });
    expect(chat.querySelector("[data-unread]")).toHaveAttribute(
      "aria-hidden",
      "true",
    );
    expect(within(chat).getByText("9 unread")).toHaveClass("sr-only");
    expect(within(chat).queryByText("9")).toBeNull();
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

describe("the menu's Bots and People rows", () => {
  const ALICE = { grn: "grn:root/iam/user/alice", nickname: "Alice" };

  function shell(role: OrgRole, may: { createBot: boolean; invite: boolean }) {
    return (
      <LocaleProvider locale="en">
        <ReportOrgShell
          org="acme"
          name="Acme"
          user={ALICE}
          role={role}
          hidden={[]}
          people={12}
          may={may}
        />
        <ShellSidebar orgs={orgs} nickname="Alice" />
        <ShellTopBar orgs={orgs} nickname="Alice" />
      </LocaleProvider>
    );
  }
  const all = { createBot: true, invite: true };

  it("lists the whole list, then each bot with its state, the open one marked", async () => {
    bots.shellBots.mockResolvedValue([
      { identifier: "loa", name: "Loa", tone: "ok", state: "Working" },
      { identifier: "bo", name: "Bo", tone: "neutral", state: "Stopped" },
    ]);
    path.current = "/console/orgs/acme/agents";
    path.search = "bot=loa";
    render(shell("member", all));

    const list = screen.getByRole("list", { name: "Bots" });
    const loa = await within(list).findByRole("link", { name: /Loa/ });
    expect(loa).toHaveAttribute("href", "/console/orgs/acme/agents?bot=loa");
    expect(loa).toHaveAttribute("aria-current", "page");
    expect(loa).toHaveAccessibleName(/Working/);
    const whole = within(list).getByRole("link", { name: /All bots/ });
    expect(whole).toHaveTextContent("2");
    expect(whole).not.toHaveAttribute("aria-current");
    expect(within(list).getByRole("link", { name: /Bo/ })).toHaveAccessibleName(
      /Stopped/,
    );
  });

  it("keeps the way to the whole list where the bots cannot be read", async () => {
    bots.shellBots.mockRejectedValue(new Error("unreachable"));
    path.current = "/console/orgs/acme/agents";
    render(shell("member", all));

    const list = screen.getByRole("list", { name: "Bots" });
    await waitFor(() => expect(bots.shellBots).toHaveBeenCalledWith("acme"));
    expect(within(list).getAllByRole("link")).toHaveLength(1);
  });

  it("offers New bot only to whoever may create one", () => {
    path.current = "/console/orgs/acme/agents";
    const view = render(shell("member", { createBot: false, invite: false }));
    expect(screen.queryByRole("link", { name: "New bot" })).toBeNull();

    view.rerender(shell("member", all));
    expect(screen.getByRole("link", { name: "New bot" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/agents/new",
    );
  });

  it("holds everyone and the caller's own membership under People", () => {
    path.current = "/console/orgs/acme/people";
    render(shell("member", all));

    const list = screen.getByRole("list", { name: "People" });
    const members = within(list).getByRole("link", { name: /Members/ });
    expect(members).toHaveAttribute("href", "/console/orgs/acme/people");
    expect(members).toHaveAttribute("aria-current", "page");
    expect(members).toHaveTextContent("12");
    expect(
      within(list).getByRole("link", { name: "Your membership" }),
    ).toHaveAttribute("href", "/console/orgs/acme/people/alice");
  });

  it.each([
    ["admin", true, true],
    ["admin", false, false],
    ["member", true, false],
  ] as const)(
    "offers Invite to an %s the server lets invite (%s)",
    (role, invite, offered) => {
      path.current = "/console/orgs/acme/people";
      render(shell(role, { createBot: true, invite }));

      const link = screen.queryByRole("link", { name: "Invite" });
      if (offered) {
        expect(link).toHaveAttribute(
          "href",
          "/console/orgs/acme/members?invite",
        );
      } else {
        expect(link).toBeNull();
      }
    },
  );

  it("is the rows alone in the phone's sheet", async () => {
    path.current = "/console/orgs/acme/agents";
    render(shell("member", all));

    await userEvent.click(screen.getByRole("button", { name: "Sidebar" }));
    const sheet = await screen.findByRole("dialog", { name: "Sidebar" });
    expect(within(sheet).getByRole("link", { name: "Bots" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(within(sheet).queryByRole("list", { name: "Bots" })).toBeNull();
  });
});

describe("the menu's Cowork row", () => {
  function cowork(mayWrite: boolean) {
    return (
      <LocaleProvider locale="en">
        <ReportOrgShell
          org="acme"
          name="Acme"
          user={null}
          role="member"
          hidden={[]}
        />
        <ReportShellCowork
          org="acme"
          tree={[coworkPage({ id: "p-plan", title: "Plan" })]}
          pins={[]}
          people={[]}
          teams={[]}
          timeZone="Asia/Seoul"
          mayWrite={mayWrite}
        />
        <ShellSidebar orgs={orgs} nickname="sauce" />
      </LocaleProvider>
    );
  }
  const row = () =>
    within(screen.getByRole("list", { name: "Menu" })).getByRole("link", {
      name: "Cowork",
    });

  it("is not marked while a page of its tree is", async () => {
    path.current = "/console/orgs/acme/cowork/p-plan";
    const view = render(cowork(true));
    expect(await screen.findByRole("treeitem", { name: /Plan/ })).toBeVisible();
    expect(row()).not.toHaveAttribute("aria-current");

    path.current = "/console/orgs/acme/cowork";
    view.rerender(cowork(true));
    expect(row()).toHaveAttribute("aria-current", "page");
  });

  it("makes a page from its +, after the last one", async () => {
    const sent: unknown[] = [];
    server.use(
      http.post(`${API_URL}/v1/orgs/acme/cowork/pages`, async (request) => {
        sent.push(await request.request.json());
        return HttpResponse.json(coworkPage({ id: "p-new", title: "" }));
      }),
    );
    path.current = "/console/orgs/acme/cowork";
    render(cowork(true));

    await screen.findByRole("treeitem", { name: /Plan/ });
    await userEvent.click(screen.getByTitle("New page"));

    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]).toMatchObject({ after: "p-plan" });
  });

  it("keeps the trash under ⋯, and no + for whoever may not write", async () => {
    path.current = "/console/orgs/acme/cowork";
    render(cowork(false));
    expect(screen.queryByTitle("New page")).toBeNull();

    await userEvent.click(screen.getByRole("button", { name: "More" }));

    expect(
      await screen.findByRole("menuitem", { name: "Trash" }),
    ).toHaveAttribute("href", "/console/orgs/acme/cowork/trash");
  });
});

describe("the sidebar's frame while it is read", () => {
  it("holds the top bar's height on a narrow screen, so the page does not move when the bar arrives", () => {
    const { container } = render(<ShellSidebarFallback />);
    const [bar, frame] = Array.from(container.children);
    expect(bar).toHaveClass("h-(--spacing-topbar)", "md:hidden");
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
