import { render } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { ThemeKeeper } from "@/components/theme-keeper";
import { THEME_STORAGE_KEY } from "@garam/design/lib/theme";

afterEach(() => {
  window.localStorage.removeItem(THEME_STORAGE_KEY);
  document.documentElement.classList.remove("dark");
});

describe("ThemeKeeper", () => {
  it("puts back the stored theme a client render of the document dropped", () => {
    window.localStorage.setItem(THEME_STORAGE_KEY, "dark");
    document.documentElement.className = "h-full antialiased";

    render(<ThemeKeeper />);

    expect(document.documentElement).toHaveClass("dark");
  });
});
