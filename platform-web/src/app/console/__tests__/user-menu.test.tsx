import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { LocaleProvider } from "@/lib/messages/locale-context";
import { portFor } from "@/app/console/_components/cowork/ports";
import { AppSettingsMenu, UserMenu } from "@/app/console/_components/user-menu";
import { commentMethods } from "@/features/orgs/actions";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { THEME_STORAGE_KEY } from "@garam/design/lib/theme";
import { stubLocalStorage } from "@garam/design/testing/storage";

// The settings button's tooltip opens as focus comes back to it from
// the menu, and Radix measures it with an observer jsdom lacks.
globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
};

// The Server Action revokes the session and redirects; the menu's own
// contract is that submitting the control reaches it.
const loggedOut = vi.hoisted(() => vi.fn());

const read = vi.hoisted(() => vi.fn());
const written = vi.hoisted(() => vi.fn());
vi.mock("@/features/auth/actions", () => ({
  logOut: loggedOut,
  readNotifications: read,
  setNotification: written,
}));

const ALL_ON = {
  status: "ok",
  notifications: { chats: true, handOffs: true, faults: true, email: false },
} as const;

const chosen = vi.hoisted(() => vi.fn());
vi.mock("@/lib/set-locale", () => ({ setLocale: chosen }));

beforeEach(() => {
  read.mockReset().mockResolvedValue(ALL_ON);
  written.mockReset();
  stubLocalStorage();
  document.documentElement.className = "";
});

function renderMenu(nickname: string, locale: "en" | "ko" = "en") {
  return render(
    <TooltipProvider>
      <LocaleProvider locale={locale}>
        <AppSettingsMenu />
        <UserMenu nickname={nickname} />
      </LocaleProvider>
    </TooltipProvider>,
  );
}

describe("user menu", () => {
  it("names the signed-in user", () => {
    renderMenu("Alice");

    expect(
      screen.getByRole("button", { name: "Your account" }),
    ).toHaveAttribute("title", "Alice");
  });

  it("signs the user out", async () => {
    const user = userEvent.setup();
    renderMenu("Alice");
    localStorage.setItem("garam.unsent.draft.task-1", "{}");
    const held = portFor("alice", "acme");

    await user.click(screen.getByRole("button", { name: "Your account" }));
    await user.click(await screen.findByRole("menuitem", { name: "Sign out" }));

    expect(loggedOut).toHaveBeenCalled();
    // What was written of a task leaves with the person.
    expect(localStorage.getItem("garam.unsent.draft.task-1")).toBeNull();
    // So does the port holding what the server had not kept.
    expect(portFor("alice", "acme")).not.toBe(held);
  });

  it("drops the comments written and not sent as the person signs out", async () => {
    const kept = commentMethods({ org: "acme" });
    await kept.keepReply("alice acme new/p-plan", "half a thought");
    window.localStorage.setItem("another", "stays");
    const user = userEvent.setup();
    renderMenu("Alice");

    await user.click(screen.getByRole("button", { name: "Your account" }));
    await user.click(await screen.findByRole("menuitem", { name: "Sign out" }));

    expect(await kept.readReply("alice acme new/p-plan")).toBe("");
    expect(window.localStorage.getItem("another")).toBe("stays");
  });

  it("offers the theme and applies the one chosen", async () => {
    const user = userEvent.setup();
    renderMenu("Alice");

    await user.click(screen.getByRole("button", { name: "Display settings" }));
    expect(
      await screen.findByRole("menuitemradio", { name: "System" }),
    ).toHaveAttribute("aria-checked", "true");
    await user.click(screen.getByRole("menuitemradio", { name: "Dark" }));

    expect(document.documentElement).toHaveClass("dark");
    expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe("dark");
  });

  it("follows the browser's language until one is chosen", async () => {
    const user = userEvent.setup();
    renderMenu("Alice");

    await user.click(screen.getByRole("button", { name: "Display settings" }));
    expect(
      await screen.findByRole("menuitemradio", { name: "Browser language" }),
    ).toHaveAttribute("aria-checked", "true");
    await user.click(screen.getByRole("menuitemradio", { name: "한국어" }));

    expect(chosen).toHaveBeenCalledWith("ko");
  });

  it("marks the language this browser chose, and hands System back", async () => {
    document.cookie = "garam-locale=en; path=/";
    try {
      const user = userEvent.setup();
      renderMenu("Alice");

      await user.click(
        screen.getByRole("button", { name: "Display settings" }),
      );
      expect(
        await screen.findByRole("menuitemradio", { name: "English" }),
      ).toHaveAttribute("aria-checked", "true");
      await user.click(
        screen.getByRole("menuitemradio", { name: "Browser language" }),
      );

      expect(chosen).toHaveBeenCalledWith("system");
    } finally {
      document.cookie = "garam-locale=; path=/; max-age=0";
    }
  });

  it("words its language label in the language it is in", async () => {
    const user = userEvent.setup();
    renderMenu("Alice", "ko");

    await user.click(screen.getByRole("button", { name: "화면 설정" }));

    expect(await screen.findByText("언어")).toBeInTheDocument();
  });

  it("shows what the platform holds for each notification and writes one change at a time", async () => {
    written.mockResolvedValue({
      status: "ok",
      notifications: { ...ALL_ON.notifications, handOffs: false },
    });
    const user = userEvent.setup();
    renderMenu("Alice");

    await user.click(screen.getByRole("button", { name: "Display settings" }));
    expect(
      await screen.findByRole("menuitemcheckbox", { name: "Chats" }),
    ).toBeChecked();
    const handOffs = screen.getByRole("menuitemcheckbox", {
      name: "Hand-offs",
    });
    expect(handOffs).toBeChecked();
    expect(
      screen.queryByRole("menuitemcheckbox", { name: /email/i }),
      "nothing sends mail yet, so no choice for it is offered",
    ).toBeNull();
    await user.click(handOffs);

    expect(written).toHaveBeenCalledExactlyOnceWith("handOffs", false);
    await waitFor(() =>
      expect(
        screen.getByRole("menuitemcheckbox", { name: "Hand-offs" }),
      ).not.toBeChecked(),
    );
  });

  it("says so when the notifications could not be read, rather than showing them off", async () => {
    read.mockResolvedValue({ status: "unavailable" });
    const user = userEvent.setup();
    renderMenu("Alice");

    await user.click(screen.getByRole("button", { name: "Display settings" }));

    expect(
      await screen.findByText("Your notification settings could not be read."),
    ).toBeInTheDocument();
    expect(screen.queryByRole("menuitemcheckbox")).toBeNull();
  });

  it("says a change was not saved and keeps what was shown", async () => {
    written.mockResolvedValue({ status: "unavailable" });
    const user = userEvent.setup();
    renderMenu("Alice");

    await user.click(screen.getByRole("button", { name: "Display settings" }));
    await user.click(
      await screen.findByRole("menuitemcheckbox", { name: "Chats" }),
    );

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "That change was not saved.",
    );
    expect(
      screen.getByRole("menuitemcheckbox", { name: "Chats" }),
    ).toBeChecked();
  });

  it("words the notifications in Korean", async () => {
    const user = userEvent.setup();
    renderMenu("Alice", "ko");

    await user.click(screen.getByRole("button", { name: "화면 설정" }));

    expect(
      await screen.findByRole("menuitemcheckbox", { name: "넘겨받은 일" }),
    ).toBeInTheDocument();
  });
});
