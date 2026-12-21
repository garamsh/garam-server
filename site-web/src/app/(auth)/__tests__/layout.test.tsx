import { screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import AuthLayout from "@/app/(auth)/layout";
import { renderServerComponent } from "@/testing/render";

describe("sign-in layout", () => {
  it("links the privacy page and the terms under the form, and home from the brand", async () => {
    await renderServerComponent(AuthLayout({ children: null }));

    const main = screen.getByRole("main");
    const legal = within(main).getByRole("navigation", { name: "Legal" });
    expect(
      within(legal).getByRole("link", { name: "Privacy" }),
    ).toHaveAttribute("href", "/privacy");
    expect(within(legal).getByRole("link", { name: "Terms" })).toHaveAttribute(
      "href",
      "/terms",
    );
    expect(within(main).getByRole("link", { name: "GARAM" })).toHaveAttribute(
      "href",
      "/",
    );
  });
});
