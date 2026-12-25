import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import LookPage from "@/app/console/settings/look/page";
import { LocaleProvider } from "@/lib/messages/locale-context";
import { THEME_STORAGE_KEY } from "@garam/design/lib/theme";
import { stubLocalStorage } from "@garam/design/testing/storage";

vi.mock("next/navigation", () => ({
  usePathname: () => "/console/settings/look",
  useSearchParams: () => new URLSearchParams(),
}));

const chosen = vi.hoisted(() => vi.fn());
vi.mock("@/lib/set-locale", () => ({ setLocale: chosen }));

// Radix's select scrolls to and captures what jsdom implements neither of.
Element.prototype.scrollIntoView ??= () => {};
Element.prototype.hasPointerCapture ??= () => false;

beforeEach(() => {
  chosen.mockReset();
  stubLocalStorage();
  document.documentElement.className = "";
});

function renderPage(locale: "en" | "ko" = "en") {
  return render(
    <LocaleProvider locale={locale}>
      <LookPage />
    </LocaleProvider>,
  );
}

const choice = (name: string) => screen.getByRole("combobox", { name });

describe("the screen and language settings", () => {
  it("offers the theme and applies the one chosen", async () => {
    const user = userEvent.setup();
    renderPage();

    expect(choice("Theme")).toHaveTextContent("System");
    await user.click(choice("Theme"));
    await user.click(await screen.findByRole("option", { name: "Dark" }));

    expect(document.documentElement).toHaveClass("dark");
    expect(window.localStorage.getItem(THEME_STORAGE_KEY)).toBe("dark");
  });

  it("follows the browser's language until one is chosen", async () => {
    const user = userEvent.setup();
    renderPage();

    await user.click(choice("Language"));
    await user.click(await screen.findByRole("option", { name: "한국어" }));

    expect(chosen).toHaveBeenCalledWith("ko");
  });

  it("marks the language this browser chose, and hands the browser's back", async () => {
    document.cookie = "garam-locale=en; path=/";
    try {
      const user = userEvent.setup();
      renderPage();

      expect(choice("Language")).toHaveTextContent("English");
      await user.click(choice("Language"));
      await user.click(screen.getAllByRole("option")[0]!);

      expect(chosen).toHaveBeenCalledWith("system");
    } finally {
      document.cookie = "garam-locale=; path=/; max-age=0";
    }
  });
});
