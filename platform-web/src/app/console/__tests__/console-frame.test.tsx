import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  ReportOrgShell,
  forgetOrgShells,
} from "@/app/console/_components/org-shell";
import { ShellChrome } from "@/app/console/_components/shell-sidebar";
import type { OrgRole } from "@/app/console/_components/org-role";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { setLocale } from "@/lib/set-locale";

const path = vi.hoisted(() => ({ current: "/console/orgs/acme/members" }));
const push = vi.hoisted(() => vi.fn());

vi.mock("next/navigation", () => ({
  usePathname: () => path.current,
  useRouter: () => ({ push }),
  useSearchParams: () => new URLSearchParams(),
}));
vi.mock("@/features/auth/actions", () => ({ logOut: vi.fn() }));
vi.mock("@/lib/set-locale", () => ({ setLocale: vi.fn() }));

const orgs = [
  { slug: "acme", name: "Acme", role: "owner" as const },
  { slug: "beta", name: "Beta", role: "member" as const },
  { slug: "gamma", name: "Gamma", role: "admin" as const },
];

function renderFrame(
  role: OrgRole | null,
  hidden: readonly string[] = [],
  locale: "en" | "ko" = "en",
  help: string | null = null,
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
      <ShellChrome orgs={orgs} nickname="sauce" help={help} />
    </LocaleProvider>,
  );
}

const menu = () => screen.getByRole("navigation", { name: "Console" });

beforeEach(() => {
  path.current = "/console/orgs/acme/members";
  push.mockReset();
  vi.mocked(setLocale).mockReset();
  forgetOrgShells();
});

describe("the console's frame", () => {
  it("draws the console's menu in three groups, the page on screen marked", () => {
    path.current = "/console/orgs/acme/connectors";
    renderFrame("owner");

    const groups = within(menu()).getAllByRole("list");
    expect(
      groups.map((group) => [
        group.getAttribute("aria-label"),
        ...within(group)
          .getAllByRole("link")
          .map((link) => link.textContent),
      ]),
    ).toEqual([
      ["People and access", "Members", "Teams", "Permissions", "Access log"],
      ["Bots", "Work", "Cluster bots", "Skills", "Connectors"],
      ["Organization", "Products", "Settings"],
    ]);
    expect(
      within(menu()).getByRole("link", { name: "Connectors" }),
    ).toHaveAttribute("aria-current", "page");
    expect(screen.queryByRole("link", { name: "Back to the app" })).toBeNull();
    expect(screen.queryByRole("complementary", { name: "Sidebar" })).toBeNull();
  });

  it("is not drawn for a member, who keeps the app's shell", () => {
    path.current = "/console/orgs/acme/teams";
    renderFrame("member");

    expect(screen.queryByRole("navigation", { name: "Console" })).toBeNull();
    expect(
      screen.getByRole("complementary", { name: "Sidebar" }),
    ).toBeInTheDocument();
  });

  it("is not drawn on an app screen", () => {
    path.current = "/console/orgs/acme/cowork";
    renderFrame("owner");

    expect(screen.queryByRole("navigation", { name: "Console" })).toBeNull();
  });

  it("marks the row a page without a row of its own belongs to", () => {
    path.current = "/console/orgs/acme/registered-bots";
    renderFrame("owner");

    expect(screen.getByRole("link", { name: "Members" })).toHaveAttribute(
      "aria-current",
      "page",
    );
  });

  it("leaves out a screen the server denies the caller", () => {
    renderFrame("admin", ["audit"]);

    expect(screen.getByRole("link", { name: "Connectors" })).toBeVisible();
    expect(screen.queryByRole("link", { name: "Access log" })).toBeNull();
  });

  it("changes to another organization the person manages", async () => {
    renderFrame("owner");

    await userEvent.click(
      screen.getByRole("button", { name: "Acme, switch organization" }),
    );

    expect(
      screen.getAllByRole("menuitem").map((item) => item.getAttribute("href")),
    ).toEqual(["/console/orgs/acme/members", "/console/orgs/gamma/members"]);
  });

  it("changes the language from the account menu and leads out", async () => {
    const user = userEvent.setup();
    renderFrame("owner");

    await user.click(screen.getByRole("button", { name: "Your account" }));
    expect(screen.getByRole("menu")).toHaveTextContent("Owner of Acme");
    expect(
      screen.getByRole("menuitem", { name: "Sign out" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("menuitemradio", { name: "English" }),
    ).toBeChecked();
    await user.click(screen.getByRole("menuitemradio", { name: "한국어" }));

    expect(setLocale).toHaveBeenCalledWith("ko");
  });

  it("finds a team from the bar, reached with the slash key", async () => {
    const user = userEvent.setup();
    renderFrame("owner");

    await user.keyboard("/");
    const field = screen.getByRole("combobox");
    expect(field).toHaveFocus();
    await user.keyboard("eng");
    await user.click(
      await screen.findByRole("option", { name: "Engineering" }),
    );

    expect(push).toHaveBeenCalledWith("/console/orgs/acme/teams/eng");
  });

  it.each([
    ["en", "Help", "https://garam.example/help"],
    ["ko", "도움말", "https://garam.example/help/ko"],
  ] as const)(
    "links the help page in %s from the bar and the menu's sheet",
    async (locale, name, href) => {
      const user = userEvent.setup();
      renderFrame("owner", [], locale, "https://garam.example/help");

      expect(screen.getByRole("link", { name })).toHaveAttribute("href", href);
      await user.click(
        screen.getByRole("button", {
          name: locale === "en" ? "Open the menu" : "메뉴 열기",
        }),
      );
      expect(
        within(screen.getByRole("dialog")).getByRole("link", { name }),
      ).toHaveAttribute("href", href);
    },
  );

  it("has no Help link where the site serves no help page", () => {
    renderFrame("owner");

    expect(
      screen.queryByRole("link", { name: "Help" }),
    ).not.toBeInTheDocument();
  });

  it("is worded in Korean where that was chosen", () => {
    renderFrame("owner", [], "ko");

    expect(
      screen.getByRole("navigation", { name: "콘솔" }),
    ).toBeInTheDocument();
  });
});
