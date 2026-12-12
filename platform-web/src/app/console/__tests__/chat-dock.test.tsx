import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ChatDock } from "@/app/console/_components/chat-dock";
import {
  ReportOrgShell,
  type ShellChats,
} from "@/app/console/_components/org-shell";
import { LocaleProvider } from "@/lib/messages/locale-context";

const path = vi.hoisted(() => ({ current: "/console/orgs/acme/agents" }));
const more = vi.hoisted(() => ({ moreChats: vi.fn() }));

vi.mock("@/app/console/_components/load-more-chats", () => more);

vi.mock("next/navigation", () => ({
  usePathname: () => path.current,
  useRouter: () => ({ push: () => {} }),
  useSearchParams: () => new URLSearchParams(),
}));

const ENG = "grn:acme/iam/group/eng";
const MINA = "grn:root/iam/user/mina";
const OPS = "grn:acme/iam/registered-bot/ops";

const chats: ShellChats = {
  rows: [
    { with: ENG, group: true, name: "eng", unread: 3, last: "ship it" },
    { with: MINA, group: false, name: "Mina", unread: 0, last: "ok" },
    { with: OPS, group: false, name: "Ops", unread: 1, last: null },
  ],
  next: "cursor-2",
  unread: 9,
};

function renderDock(shellChats: ShellChats | null | undefined = chats) {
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
      <ChatDock />
    </LocaleProvider>,
  );
}

beforeEach(() => {
  path.current = "/console/orgs/acme/agents";
  more.moreChats.mockReset();
});

describe("the floating Chats", () => {
  it("is folded at first, with the unread count over every conversation", () => {
    renderDock();

    const button = screen.getByRole("button", { name: /Chats/ });
    expect(button).toHaveAttribute("aria-expanded", "false");
    expect(
      within(button).getByLabelText("9 unread"),
      "the whole count, not the page's rows (4)",
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Mina/ }),
    ).not.toBeInTheDocument();
  });

  it("opens a list of the chats that goes to the Chat page", async () => {
    renderDock();

    await userEvent.click(screen.getByRole("button", { name: /Chats/ }));

    const panel = screen.getByRole("region", { name: "Chats" });
    expect(within(panel).getByRole("link", { name: /Mina/ })).toHaveAttribute(
      "href",
      "/console/orgs/acme/chat?with=" + encodeURIComponent(MINA),
    );
    expect(within(panel).getByRole("link", { name: /eng/ })).toHaveAttribute(
      "href",
      "/console/orgs/acme/chat?with=" + encodeURIComponent(ENG),
    );
    expect(
      within(panel).getByRole("link", { name: "All chats" }),
    ).toHaveAttribute("href", "/console/orgs/acme/chat");
  });

  it("searches the chats by name", async () => {
    renderDock();
    await userEvent.click(screen.getByRole("button", { name: /Chats/ }));

    await userEvent.type(
      screen.getByRole("searchbox", { name: "Search chats" }),
      "OP",
    );

    expect(screen.getByRole("link", { name: /Ops/ })).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: /Mina/ }),
    ).not.toBeInTheDocument();

    await userEvent.type(screen.getByRole("searchbox"), "zzz");
    expect(screen.getByText("No chats match.")).toBeInTheDocument();
  });

  it("draws each chat's last message under its name, and the new chat button", async () => {
    renderDock();

    await userEvent.click(screen.getByRole("button", { name: /Chats/ }));

    const panel = screen.getByRole("region", { name: "Chats" });
    expect(within(panel).getByText("ship it")).toBeInTheDocument();
    expect(within(panel).getByText("ok")).toBeInTheDocument();
    expect(
      within(panel).getByRole("link", { name: "New chat" }),
    ).toHaveAttribute("href", "/console/orgs/acme/chat?new=1");
  });

  it("searches every chat, reading the pages after the first when it opens", async () => {
    more.moreChats
      .mockResolvedValueOnce({
        rows: [
          {
            with: "grn:acme/iam/user/zed",
            group: false,
            name: "Zed",
            unread: 0,
            last: "late",
          },
        ],
        next: "cursor-3",
        unread: 9,
      })
      .mockResolvedValueOnce({
        rows: [
          {
            with: "grn:acme/iam/user/yan",
            group: false,
            name: "Yan",
            unread: 0,
            last: null,
          },
        ],
        next: null,
        unread: 9,
      });
    renderDock();

    await userEvent.click(screen.getByRole("button", { name: /Chats/ }));
    await userEvent.type(
      screen.getByRole("searchbox", { name: "Search chats" }),
      "yan",
    );

    expect(
      await screen.findByRole("link", { name: /Yan/ }),
      "a chat of the third page is found",
    ).toBeInTheDocument();
    expect(more.moreChats.mock.calls).toEqual([
      ["acme", "cursor-2"],
      ["acme", "cursor-3"],
    ]);
    expect(screen.queryByRole("link", { name: /Zed/ })).not.toBeInTheDocument();
  });

  it("reads the rest once, and not at all where the first page was the last", async () => {
    more.moreChats.mockResolvedValue({ rows: [], next: null, unread: 9 });
    renderDock();
    const button = screen.getByRole("button", { name: /Chats/ });

    await userEvent.click(button);
    await screen.findByRole("link", { name: "All chats" });
    await userEvent.click(button);
    await userEvent.click(button);
    expect(
      more.moreChats,
      "reopened, nothing is left to read",
    ).toHaveBeenCalledTimes(1);
  });

  it("says so, and keeps searching what it has, when a later page cannot be read", async () => {
    more.moreChats.mockResolvedValue(null);
    renderDock();

    await userEvent.click(screen.getByRole("button", { name: /Chats/ }));

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "More chats could not be read.",
    );
    expect(screen.getByRole("link", { name: /Mina/ })).toBeInTheDocument();
  });

  it("folds again on Escape and when a chat is chosen", async () => {
    renderDock();
    const button = screen.getByRole("button", { name: /Chats/ });

    await userEvent.click(button);
    await userEvent.keyboard("{Escape}");
    expect(button).toHaveAttribute("aria-expanded", "false");

    await userEvent.click(button);
    await userEvent.click(screen.getByRole("link", { name: /Mina/ }));
    expect(button).toHaveAttribute("aria-expanded", "false");
  });

  it("is not drawn on the Chat page, which lists the chats itself", () => {
    path.current = "/console/orgs/acme/chat";
    renderDock();

    expect(
      screen.queryByRole("button", { name: /Chats/ }),
    ).not.toBeInTheDocument();
  });

  it("is drawn on the Bots screen and the other pages of the organization", () => {
    for (const page of ["agents", "people", "products", "overview", ""]) {
      path.current = `/console/orgs/acme/${page}`;
      const { unmount } = renderDock();
      expect(
        screen.getByRole("button", { name: /Chats/ }),
        `on ${page || "the menu"}`,
      ).toBeInTheDocument();
      unmount();
    }
  });

  it("is not drawn outside an organization or where the chats were not read", () => {
    path.current = "/console/orgs";
    const outside = renderDock();
    expect(
      screen.queryByRole("button", { name: /Chats/ }),
    ).not.toBeInTheDocument();
    outside.unmount();

    path.current = "/console/store";
    const store = renderDock();
    expect(
      screen.queryByRole("button", { name: /Chats/ }),
    ).not.toBeInTheDocument();
    store.unmount();

    path.current = "/console/orgs/acme/agents";
    renderDock(null);
    expect(
      screen.queryByRole("button", { name: /Chats/ }),
      "a denied or unanswered read draws no dock",
    ).not.toBeInTheDocument();
  });

  it("does not read further where the first page was all there is", async () => {
    renderDock({ ...chats, next: null });

    await userEvent.click(screen.getByRole("button", { name: /Chats/ }));

    expect(more.moreChats).not.toHaveBeenCalled();
  });

  it("says there is no chat yet when the list is empty", async () => {
    renderDock({ rows: [], next: null, unread: 0 });

    await userEvent.click(screen.getByRole("button", { name: /Chats/ }));

    expect(
      screen.getByText("No chat yet. Start one with New chat."),
    ).toBeInTheDocument();
  });

  it("is worded in Korean", () => {
    render(
      <LocaleProvider locale="ko">
        <ReportOrgShell
          org="acme"
          name="Acme"
          user={null}
          role="member"
          hidden={[]}
          chats={chats}
        />
        <ChatDock />
      </LocaleProvider>,
    );

    expect(screen.getByRole("button", { name: /채팅/ })).toBeInTheDocument();
  });
});
