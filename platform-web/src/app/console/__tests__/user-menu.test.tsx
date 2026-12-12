import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { LocaleProvider } from "@/lib/messages/locale-context";
import { AppSettingsMenu, UserMenu } from "@/app/console/_components/user-menu";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { THEME_STORAGE_KEY } from "@garam/design/lib/theme";
import { stubLocalStorage } from "@garam/design/testing/storage";

// The Server Action revokes the session and redirects; the menu's own
// contract is that submitting the control reaches it.
const loggedOut = vi.hoisted(() => vi.fn());

vi.mock("@/features/auth/actions", () => ({ logOut: loggedOut }));

const chosen = vi.hoisted(() => vi.fn());
vi.mock("@/lib/set-locale", () => ({ setLocale: chosen }));

beforeEach(() => {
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

    await user.click(screen.getByRole("button", { name: "Your account" }));
    await user.click(await screen.findByRole("menuitem", { name: "Sign out" }));

    expect(loggedOut).toHaveBeenCalled();
  });

  it("offers the theme and applies the one chosen", async () => {
    const user = userEvent.setup();
    renderMenu("Alice");

    await user.click(screen.getByRole("button", { name: "App settings" }));
    expect(
      await screen.findByRole("menuitemradio", { name: "System" }),
    ).toHaveAttribute("aria-checked", "true");
    await user.click(screen.getByRole("menuitemradio", { name: "Dark" }));

    expect(document.documentElement).toHaveClass("dark");
    expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe("dark");
  });

  it("offers the language and remembers the one chosen", async () => {
    const user = userEvent.setup();
    renderMenu("Alice");

    await user.click(screen.getByRole("button", { name: "App settings" }));
    expect(
      await screen.findByRole("menuitemradio", { name: "English" }),
    ).toHaveAttribute("aria-checked", "true");
    await user.click(screen.getByRole("menuitemradio", { name: "한국어" }));

    expect(chosen).toHaveBeenCalledWith("ko");
  });

  it("words its language label in the language it is in", async () => {
    const user = userEvent.setup();
    renderMenu("Alice", "ko");

    await user.click(screen.getByRole("button", { name: "앱 설정" }));

    expect(await screen.findByText("언어")).toBeInTheDocument();
  });
});
