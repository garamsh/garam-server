import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ShellListSheet } from "@/app/console/_components/shell-list";
import { ReportOrgShell } from "@/app/console/_components/org-shell";
import { ReportShellFolders } from "@/app/console/_components/shell-folders";
import { ShellList } from "@/app/console/_components/shell-list";
import { ShellRail } from "@/app/console/_components/shell-rail";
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
  path.search = "";
  more.moreChats.mockReset();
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
    ).toEqual([
      "Chat",
      "Cowork",
      "Documents",
      "Bots",
      "People",
      "Products",
      "Admin",
    ]);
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
    expect(screen.getByRole("link", { name: "Cowork" })).toHaveFocus();
    await user.tab();
    expect(screen.getByRole("link", { name: "Documents" })).toHaveFocus();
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

describe("the Documents folders in the list column", () => {
  function renderDocuments(org = "acme") {
    return render(
      <LocaleProvider locale="en">
        <ReportOrgShell
          org="acme"
          name="Acme"
          user={null}
          role="owner"
          hidden={[]}
        />
        <ReportShellFolders
          org={org}
          folders={[
            { id: "f1", name: "garam", documents: 3 },
            { id: "f2", name: "mvmd", documents: 1 },
          ]}
          top={2}
        />
        <ShellList orgs={orgs} />
      </LocaleProvider>,
    );
  }

  it("lists each folder with its count under Documents, and the documents in none", () => {
    path.current = "/console/orgs/acme/documents";
    renderDocuments();

    const folders = screen.getByRole("list", { name: "Folders" });
    expect(
      within(folders)
        .getAllByRole("link")
        .map((link) => link.textContent),
    ).toEqual(["garam3", "mvmd1", "No folder2"]);
    expect(
      within(folders).getByRole("link", { name: /garam/ }),
    ).toHaveAttribute("href", "/console/orgs/acme/documents?folder=f1");
    expect(screen.getByRole("link", { name: "Documents" })).toHaveAttribute(
      "aria-current",
      "page",
    );
  });

  it("marks the open folder, and no longer Documents", () => {
    path.current = "/console/orgs/acme/documents";
    path.search = "folder=f2";
    renderDocuments();

    expect(screen.getByRole("link", { name: /mvmd/ })).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(screen.getByRole("link", { name: "Documents" })).not.toHaveAttribute(
      "aria-current",
    );
  });

  it("draws none that another organization reported", () => {
    path.current = "/console/orgs/acme/documents";
    renderDocuments("beta");

    expect(
      screen.queryByRole("list", { name: "Folders" }),
    ).not.toBeInTheDocument();
  });

  it("draws none under another entry", () => {
    path.current = "/console/orgs/acme/chat";
    renderDocuments();

    expect(
      screen.queryByRole("list", { name: "Folders" }),
    ).not.toBeInTheDocument();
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
      <ShellList orgs={orgs} />
    </LocaleProvider>,
  );
}

describe("the list column under Chat", () => {
  it("lists the groups and the direct chats with their unread counts", () => {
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
    expect(within(eng).getByLabelText("3 unread")).toBeInTheDocument();
    expect(within(list).getByRole("link", { name: /Mina/ })).toHaveAttribute(
      "href",
      "/console/orgs/acme/chat?with=" + encodeURIComponent(MINA),
    );
    expect(
      within(list).queryByLabelText("0 unread"),
      "a chat with nothing unread shows no count",
    ).not.toBeInTheDocument();
    expect(within(list).getByLabelText("1 unread")).toBeInTheDocument();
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

  it("opens a new chat from the row's plus", () => {
    renderChat();

    expect(screen.getByRole("link", { name: "New chat" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/chat?new=1",
    );
    expect(
      screen.getByRole("link", { name: "Chat, back to the menu" }),
    ).toHaveAttribute("href", "/console/orgs/acme");
  });

  it("says so when there is no chat yet", () => {
    renderChat({ rows: [], next: null, unread: 0 });

    expect(
      screen.getByText("No chat yet. Start one with New chat."),
    ).toBeInTheDocument();
  });

  it("says the chats could not be read rather than showing none", () => {
    renderChat(null);

    expect(
      screen.getByText("The chats could not be read."),
    ).toBeInTheDocument();
    expect(
      screen.queryByText("No chat yet. Start one with New chat."),
    ).not.toBeInTheDocument();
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
      "More chats could not be read.",
    );
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "More chats" })).toBeEnabled(),
    );
    expect(screen.getByRole("link", { name: /eng/ })).toBeInTheDocument();
  });

  it("is the entry's own static list for every other entry", () => {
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
        <ShellList orgs={orgs} />
      </LocaleProvider>,
    );

    expect(
      screen.queryByRole("navigation", { name: "Chat list" }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Bots" })).toBeInTheDocument();
  });
});
