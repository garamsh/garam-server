import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http } from "msw";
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
import { answerTasks, coworkTask } from "@/testing/mocks/cowork-tasks";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";
import { MenuWidthProvider } from "@/lib/menu-width";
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
  more.moreChats.mockReset();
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

    expect(entries(["My space"])).toEqual([
      "Chat",
      "Inbox",
      "My bots",
      "My documents",
      "Skills",
    ]);
    expect(entries(["Organization"])).toEqual(["Teams", "Cowork"]);
    expect(screen.getByRole("link", { name: "My bots" })).toHaveAttribute(
      "href",
      "/console/bots",
    );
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

  it("opens Inbox on the mail, and marks no entry where Home is on screen", () => {
    renderSidebar("member");

    expect(screen.getByRole("link", { name: "Inbox" })).toHaveAttribute(
      "href",
      "/console/inbox?org=acme",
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
    path.current = "/console/bots";
    render(
      <LocaleProvider locale="en">
        <ShellSidebar orgs={orgs} nickname="sauce" chosen="beta" />
      </LocaleProvider>,
    );

    expect(screen.getByRole("link", { name: "My bots" })).toHaveAttribute(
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
    path.current = "/console/bots";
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

  it("draws the console's menu on an organization's screen", () => {
    path.current = "/console/orgs/acme/connectors";
    renderSidebar("owner");

    const menu = screen.getByRole("navigation", { name: "garam console" });
    expect(
      within(menu)
        .getAllByRole("link")
        .map((link) => link.textContent),
    ).toEqual([
      "Members",
      "Permissions",
      "Access log",
      "Connectors",
      "Skills",
      "Products",
      "General",
    ]);
    expect(
      within(menu).getByRole("link", { name: "Connectors" }),
    ).toHaveAttribute("aria-current", "page");
    expect(screen.getByRole("link", { name: "Back to the app" })).toBeVisible();
    expect(screen.queryByRole("link", { name: "Profile" })).toBeNull();
  });

  it("offers the way to the console to who manages, and no member", () => {
    const { unmount } = renderSidebar("admin");
    expect(screen.getByRole("link", { name: "garam console" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/members",
    );
    unmount();

    renderSidebar("member");
    expect(screen.queryByRole("link", { name: "garam console" })).toBeNull();
  });

  it("keeps one's own screens and the way to the console in the settings", () => {
    path.current = "/console/settings/profile";
    renderSidebar("owner");

    expect(screen.getByRole("link", { name: "Profile" })).toBeVisible();
    expect(screen.getByRole("link", { name: "garam console" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/members",
    );
    for (const name of ["Products", "Members", "General"]) {
      expect(screen.queryByRole("link", { name })).toBeNull();
    }
  });

  it("changes the console to another organization the person manages", async () => {
    path.current = "/console/orgs/acme/members";
    render(
      <LocaleProvider locale="en">
        <ShellSidebar
          nickname="sauce"
          chosen="acme"
          orgs={[
            { slug: "acme", name: "Acme", role: "owner" },
            { slug: "beta", name: "Beta", role: "member" },
            { slug: "gamma", name: "Gamma", role: "admin" },
          ]}
        />
      </LocaleProvider>,
    );

    await userEvent.click(
      screen.getByRole("button", { name: "Acme, switch organization" }),
    );

    expect(
      screen.getAllByRole("menuitem").map((item) => item.getAttribute("href")),
    ).toEqual(["/console/orgs/acme/members", "/console/orgs/gamma/members"]);
  });

  it("offers a member the products alone of the organization's settings", () => {
    path.current = "/console/orgs/acme/products";
    renderSidebar("member");

    expect(screen.getByRole("link", { name: "Products" })).toBeVisible();
    for (const name of ["General", "Members", "Permissions", "Connectors"]) {
      expect(screen.queryByRole("link", { name })).toBeNull();
    }
    expect(screen.getByRole("link", { name: "Profile" })).toBeVisible();
    expect(
      screen.queryByRole("navigation", { name: "garam console" }),
    ).toBeNull();
  });

  it("marks the row a page without a row of its own belongs to", () => {
    path.current = "/console/orgs/acme/registered-bots";
    renderSidebar("owner");

    expect(screen.getByRole("link", { name: "Members" })).toHaveAttribute(
      "aria-current",
      "page",
    );
  });

  it("leaves out a screen the server denies the caller", () => {
    path.current = "/console/orgs/acme/permissions";
    renderSidebar("admin", ["audit"]);

    expect(screen.getByRole("link", { name: "Connectors" })).toBeVisible();
    expect(screen.queryByRole("link", { name: "Access log" })).toBeNull();
  });

  it("walks the menu in reading order from the keyboard", async () => {
    const user = userEvent.setup();
    renderSidebar("member");

    screen.getByRole("link", { name: "Chat" }).focus();
    for (const name of [
      "New chat",
      "Inbox",
      "My bots",
      "My documents",
      "Skills",
      "Teams",
    ]) {
      await user.tab();
      expect(screen.getByRole("link", { name })).toHaveFocus();
    }
    await user.tab();
    expect(screen.getByRole("link", { name: "Cowork" })).toHaveFocus();
  });

  it("is worded in Korean", () => {
    renderSidebar("admin", [], "ko");

    expect(entries(["내 공간", "조직"])).toEqual([
      "채팅",
      "받은 편지함",
      "내 봇",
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
    await user.click(within(sheet).getByRole("link", { name: "My bots" }));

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

const ENG = "grn:acme/iam/group/eng";
const MINA = "grn:root/iam/user/mina";
const OPS = "grn:acme/iam/registered-bot/ops";

const chats: ShellChats = {
  rows: [
    {
      org: "acme",
      orgName: "Acme",
      teams: [],
      moreTeams: 0,
      with: ENG,
      group: true,
      name: "eng",
      unread: 3,
      at: null,
    },
    {
      org: "acme",
      orgName: "Acme",
      teams: [],
      moreTeams: 0,
      with: MINA,
      group: false,
      name: "Mina",
      unread: 0,
      at: null,
    },
    {
      org: "acme",
      orgName: "Acme",
      teams: [],
      moreTeams: 0,
      with: OPS,
      group: false,
      name: "Ops",
      unread: 1,
      at: null,
    },
  ],
  next: null,
  unread: 4,
  missed: [],
  orgs: [],
  denied: [],
  read: { now: "2026-01-02T03:04:05Z", timeZone: "UTC" },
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
      "/console/chat?org=acme&with=" + encodeURIComponent(ENG),
    );
    expect(within(eng).getByText("3 unread")).toBeInTheDocument();
    expect(within(list).getByRole("link", { name: /Mina/ })).toHaveAttribute(
      "href",
      "/console/chat?org=acme&with=" + encodeURIComponent(MINA),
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
      "/console/chat?org=acme&new=1",
    );
  });

  it("carries the open chat with the +, so leaving the dialog goes back to it", () => {
    path.current = "/console/orgs/acme/chat";
    path.search = `with=${encodeURIComponent(ENG)}`;
    render(chatSidebar(chats));

    expect(screen.getByRole("link", { name: "New chat" })).toHaveAttribute(
      "href",
      `/console/chat?org=acme&with=${encodeURIComponent(ENG)}&new=1`,
    );
  });

  it("keeps the + when there is no chat yet, the page saying the rest", () => {
    renderChat({
      rows: [],
      next: null,
      unread: 0,
      missed: [],
      orgs: [],
      denied: [],
      read: { now: "2026-01-02T03:04:05Z", timeZone: "UTC" },
    });

    expect(screen.getByRole("link", { name: "New chat" })).toBeVisible();
    expect(screen.queryByText("No chat yet.")).toBeNull();
  });

  it("keeps the + on another screen, beside the unread mark", () => {
    path.current = "/console/orgs/acme/groups";
    render(chatSidebar(chats));

    const link = screen.getByRole("link", { name: "New chat" });
    expect(link).toHaveAttribute("href", "/console/chat?org=acme&new=1");
    expect(screen.getByText("4 unread")).toBeInTheDocument();
  });

  it("leaves New chat out where the organization has no bot to chat with", () => {
    renderChat({
      rows: [],
      next: null,
      unread: 0,
      missed: [],
      orgs: [],
      denied: [],
      read: { now: "2026-01-02T03:04:05Z", timeZone: "UTC" },
      bots: false,
    });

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
          org: "acme",
          orgName: "Acme",
          teams: [],
          moreTeams: 0,
          with: "grn:acme/iam/registered-bot/late",
          group: false,
          name: "Late",
          unread: 0,
          at: null,
        },
      ],
      next: null,
      unread: 4,
      missed: [],
      orgs: [],
      denied: [],
      read: chats.read,
    });
    renderChat({ ...chats, next: "cursor-2" });

    await userEvent.click(screen.getByRole("button", { name: "More chats" }));

    expect(more.moreChats).toHaveBeenCalledWith("cursor-2", undefined);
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
          org: "acme",
          orgName: "Acme",
          teams: [],
          moreTeams: 0,
          with: LATE,
          group: false,
          name: "Late",
          unread: 2,
          at: null,
        },
        {
          org: "acme",
          orgName: "Acme",
          teams: [],
          moreTeams: 0,
          with: "grn:x",
          group: false,
          name: "Last",
          unread: 0,
          at: null,
        },
      ],
      next: "cursor-3",
      unread: 6,
      missed: [],
      orgs: [],
      denied: [],
      read: chats.read,
    });
    const view = renderChat({ ...chats, next: "cursor-2" });
    await userEvent.click(screen.getByRole("button", { name: "More chats" }));
    await screen.findByRole("link", { name: /Late/ });

    // Late has the newest word now, and pushes Ops off the first page.
    const first = {
      org: "acme",
      orgName: "Acme",
      teams: [],
      moreTeams: 0,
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
        missed: [],
        orgs: [],
        denied: [],
        read: chats.read,
      }),
    );

    const list = screen.getByRole("navigation", { name: "Chat list" });
    expect(
      within(list)
        .getAllByRole("link")
        .map((link) => link.textContent),
    ).toEqual([
      "Late3 unreadAAcme",
      "eng3 unreadAAcme",
      "MIMinaAAcme",
      "Ops1 unreadAAcme",
      "LastAAcme",
    ]);
    await userEvent.click(screen.getByRole("button", { name: "More chats" }));
    expect(more.moreChats).toHaveBeenLastCalledWith("cursor-3", undefined);
  });

  it("counts an added chat read once it is opened", async () => {
    const LATE = "grn:acme/iam/registered-bot/late";
    more.moreChats.mockResolvedValue({
      rows: [
        {
          org: "acme",
          orgName: "Acme",
          teams: [],
          moreTeams: 0,
          with: LATE,
          group: false,
          name: "Late",
          unread: 2,
          at: null,
        },
      ],
      next: null,
      unread: 6,
      missed: [],
      orgs: [],
      denied: [],
      read: chats.read,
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
    // A member's Teams row is the bots' page.
    expect(screen.getByRole("link", { name: "Teams" })).toHaveAttribute(
      "aria-current",
      "page",
    );
  });
});

describe("an organization whose chats were not read", () => {
  const ORGS = [
    { org: "acme", name: "Acme" },
    { org: "beta", name: "Beta" },
  ];
  const beta = { org: "beta", name: "Beta", token: "beta-1" };
  const line = () => screen.queryByText("Couldn't load Beta");
  const again = () => screen.getByRole("button", { name: "Try again: Beta" });

  it("stays named when the next page was read and a later read of the first is without it", async () => {
    more.moreChats.mockResolvedValue({
      ...chats,
      rows: [],
      orgs: ORGS,
      missed: [],
    });
    const view = renderChat({ ...chats, next: "cursor-2", orgs: ORGS });
    await userEvent.click(screen.getByRole("button", { name: "More chats" }));
    expect(line()).toBeNull();

    view.rerender(chatSidebar({ ...chats, orgs: ORGS, missed: [beta] }));

    expect(line()).toBeVisible();
  });

  it("takes the rows added of one that is no longer the caller's with it", async () => {
    const late = {
      ...chats.rows[0],
      org: "beta",
      orgName: "Beta",
      with: "grn:beta/iam/registered-bot/late",
      name: "Late",
      group: false,
    };
    more.moreChats.mockResolvedValue({ ...chats, rows: [late], orgs: ORGS });
    const view = renderChat({ ...chats, next: "cursor-2", orgs: ORGS });
    await userEvent.click(screen.getByRole("button", { name: "More chats" }));
    await screen.findByRole("link", { name: /Late/ });

    view.rerender(chatSidebar({ ...chats, orgs: ORGS.slice(0, 1) }));

    expect(screen.queryByRole("link", { name: /Late/ })).toBeNull();
  });

  it("keeps its line and the way to try again when trying again fails", async () => {
    more.moreChats.mockResolvedValue(null);
    renderChat({ ...chats, orgs: ORGS, missed: [beta] });

    await userEvent.click(again());

    expect(more.moreChats).toHaveBeenCalledWith("beta-1", "beta");
    expect(await screen.findByRole("alert")).toBeVisible();
    expect(line()).toBeVisible();
    await waitFor(() => expect(again()).toBeEnabled());
  });

  it("goes on from where the one read again left off", async () => {
    more.moreChats.mockResolvedValue({
      ...chats,
      rows: [],
      orgs: ORGS,
      next: "beta-2",
      missed: [],
    });
    renderChat({ ...chats, orgs: ORGS, missed: [beta] });
    await userEvent.click(again());

    await userEvent.click(
      await screen.findByRole("button", { name: "More chats" }),
    );

    expect(more.moreChats).toHaveBeenLastCalledWith("beta-2", "beta");
  });

  it("leaves out one whose chat may no longer be read, and says a choice is empty", async () => {
    const late = {
      ...chats.rows[0],
      org: "beta",
      orgName: "Beta",
      with: "grn:beta/iam/registered-bot/late",
      name: "Late",
      group: false,
    };
    more.moreChats.mockResolvedValue({ ...chats, rows: [late], orgs: ORGS });
    const view = renderChat({ ...chats, next: "cursor-2", orgs: ORGS });
    await userEvent.click(screen.getByRole("button", { name: "More chats" }));
    await screen.findByRole("link", { name: /Late/ });

    view.rerender(
      chatSidebar({ ...chats, orgs: ORGS.slice(0, 1), denied: ["beta"] }),
    );
    expect(screen.queryByRole("link", { name: /Late/ })).toBeNull();

    view.unmount();
    forgetOrgShells();
    renderChat({ ...chats, rows: [late], orgs: ORGS });
    await userEvent.click(
      screen.getByRole("button", { name: "All organizations" }),
    );
    await userEvent.click(screen.getByRole("menuitemradio", { name: /Acme/ }));
    expect(screen.getByRole("note")).toHaveTextContent("No chat to show");
  });

  it("lists the last read chats, and no failure, until the next organization reports", () => {
    const view = renderChat();

    path.current = "/console/orgs/beta/chat";
    view.rerender(chatSidebar(chats));

    expect(screen.getByRole("link", { name: /eng/ })).toBeVisible();
    expect(screen.queryByText("Couldn't read the chats.")).toBeNull();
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

    const menu = screen.getByRole("list", { name: "My space" });
    const chat = within(menu).getByRole("link", { name: /^Chat/ });
    expect(
      within(chat).getByText("9 unread"),
      "the whole count, not the page's rows (4)",
    ).toBeInTheDocument();
  });

  it("shows the unread as a dot, its number said and not drawn", () => {
    renderMenu(9);

    const menu = screen.getByRole("list", { name: "My space" });
    const chat = within(menu).getByRole("link", { name: /^Chat/ });
    expect(chat.querySelector('[data-slot="unread-dot"]')).toHaveAttribute(
      "aria-hidden",
      "true",
    );
    expect(within(chat).getByText("9 unread")).toHaveClass("sr-only");
    expect(within(chat).queryByText("9")).toBeNull();
  });

  it("carries no badge where nothing is unread", () => {
    renderMenu(0);

    const menu = screen.getByRole("list", { name: "My space" });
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

  it("is drawn by the server at the width the request's cookie kept", () => {
    const markup = renderToString(
      <MenuWidthProvider width={360}>
        <ShellSidebarFallback />
      </MenuWidthProvider>,
    );
    expect(markup).toContain("width:360px");
  });
});

describe("the menu's Inbox row", () => {
  it("carries the number of the person's turn", async () => {
    answerTasks([coworkTask({ page: "p-1", title: "Review" })]);
    renderSidebar("member");

    expect(
      await screen.findByRole("link", { name: /^Inbox ?1 waiting for you$/ }),
    ).toBeInTheDocument();
  });

  it("drops the number once the server says it holds no tasks", async () => {
    answerTasks([coworkTask({ page: "p-1", title: "Review" })]);
    const { rerender } = renderSidebar("member");
    await screen.findByRole("link", { name: /^Inbox ?1 waiting for you$/ });

    server.use(
      http.get(`${API_URL}/v1/me/cowork/tasks`, () =>
        problem(404, "not_found", "Not Found"),
      ),
    );
    // Another screen reads the count again.
    path.current = "/console/inbox";
    rerender(sidebar("member"));

    expect(
      await screen.findByRole("link", { name: "Inbox" }),
    ).toBeInTheDocument();
  });
});

describe("the chats of several organizations", () => {
  const beta = {
    org: "beta",
    orgName: "Beta",
    teams: ["Design", "Sales"],
    moreTeams: 1,
    with: OPS,
    group: false,
    name: "Kai",
    unread: 2,
    at: null,
  };
  const both = { ...chats, rows: [...chats.rows, beta] };

  it("says whose each chat is, and marks what the chosen one leaves out", async () => {
    const user = userEvent.setup();
    renderChat(both);
    const list = screen.getByRole("navigation", { name: "Chat list" });
    expect(within(list).getByRole("link", { name: /Kai/ })).toHaveTextContent(
      "Beta Design +2",
    );

    // The menu's list is a narrow column, so the choice is one button's
    // menu however few the organizations.
    await user.click(
      within(list).getByRole("button", { name: "All organizations" }),
    );
    await user.click(screen.getByRole("menuitemradio", { name: /Acme/ }));

    expect(within(list).queryByRole("link", { name: /Kai/ })).toBeNull();
    expect(
      within(list).getByRole("button", { name: /Acme.*2 unread/ }),
    ).toBeVisible();
  });

  it("puts many organizations in one button's menu, the unread ones named or not", async () => {
    const user = userEvent.setup();
    // Those the answer names are offered, read rows of theirs or not.
    renderChat({
      ...both,
      orgs: ["acme", "beta", "cobalt", "delta", "echo"].map((org) => ({
        org,
        name: org[0].toUpperCase() + org.slice(1),
      })),
    });
    const list = screen.getByRole("navigation", { name: "Chat list" });

    await user.click(
      within(list).getByRole("button", { name: "All organizations" }),
    );
    expect(
      screen.getByRole("menuitemradio", { name: /Echo/ }),
    ).toBeInTheDocument();
    await user.click(screen.getByRole("menuitemradio", { name: /Acme/ }));

    expect(
      within(list).getByRole("button", { name: /Acme.*2 unread/ }),
    ).toBeInTheDocument();
  });

  it("names an organization that was not read, and reads it again alone", async () => {
    more.moreChats.mockResolvedValue({
      ...chats,
      rows: [beta],
      next: null,
      missed: [],
      orgs: [],
      denied: [],
    });
    renderChat({
      ...chats,
      missed: [{ org: "beta", name: "Beta", token: "at-2" }],
    });
    expect(screen.getByText("Couldn't load Beta")).toBeInTheDocument();

    await userEvent.click(
      screen.getByRole("button", { name: "Try again: Beta" }),
    );

    expect(more.moreChats).toHaveBeenCalledWith("at-2", "beta");
    expect(
      await screen.findByRole("link", { name: /Kai/ }),
    ).toBeInTheDocument();
    expect(screen.queryByText("Couldn't load Beta")).toBeNull();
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
    expect(held(screen.getByText("My bots"))).toBe(false);

    view.rerender(sidebar("owner"));

    expect(held(row("Teams"))).toBe(false);
    expect(row("Teams")).toHaveAttribute("href", "/console/orgs/acme/teams");
  });

  it("draws nothing under Chat's list until the list is read", () => {
    path.current = "/console/orgs/acme/chat";
    const view = render(unreported());

    expect(held(screen.getByText("Inbox"))).toBe(true);

    view.rerender(chatSidebar(chats));

    expect(held(screen.getByText("Inbox"))).toBe(false);
    expect(held(row("Teams"))).toBe(false);
  });
});

describe("Cowork entered", () => {
  it("takes the column, and leads back to where it was entered from", () => {
    path.current = "/console/orgs/acme/mail";
    const view = renderSidebar("member");

    path.current = "/console/orgs/acme/cowork";
    view.rerender(sidebar("member"));

    expect(screen.getByRole("link", { name: "Back" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/mail",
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
    path.current = "/console/orgs/acme/mail";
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
    path.current = "/console/orgs/acme/mail";
    renderSidebar("member");

    expect(screen.queryByRole("link", { name: "Back" })).toBeNull();
    expect(
      screen.getByRole("button", { name: "Cowork menu" }),
    ).toBeInTheDocument();
  });
});
