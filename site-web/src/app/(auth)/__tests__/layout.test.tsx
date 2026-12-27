import { screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import AuthLayout from "@/app/(auth)/layout";
import LoginLayout from "@/app/(auth)/login/layout";
import RegisterLayout from "@/app/(auth)/register/layout";
import { renderServerComponent } from "@/testing/render";

vi.mock("@/lib/locale-server", () => ({
  readLocale: vi.fn(() => Promise.resolve("en")),
}));

describe("sign-in layouts", () => {
  it("links home from the brand", async () => {
    await renderServerComponent(
      Promise.resolve(AuthLayout({ children: null })),
    );

    expect(
      within(screen.getByRole("main")).getByRole("link", { name: "GARAM" }),
    ).toHaveAttribute("href", "/");
  });

  it("links the privacy page and the terms under the sign-in card", async () => {
    await renderServerComponent(LoginLayout({ children: null }));

    const legal = screen.getByRole("navigation", { name: "Legal" });
    expect(
      within(legal).getByRole("link", { name: "Privacy" }),
    ).toHaveAttribute("href", "/privacy");
    expect(within(legal).getByRole("link", { name: "Terms" })).toHaveAttribute(
      "href",
      "/terms",
    );
  });

  it("links the privacy policy alone under the register card", async () => {
    await renderServerComponent(RegisterLayout({ children: null }));

    expect(
      screen.getByRole("link", { name: "Privacy Policy" }),
    ).toHaveAttribute("href", "/privacy");
    expect(screen.getAllByRole("link")).toHaveLength(1);
  });
});
