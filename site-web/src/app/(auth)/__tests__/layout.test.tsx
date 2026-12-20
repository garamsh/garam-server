import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import AuthLayout from "@/app/(auth)/layout";

describe("sign-in layout", () => {
  it("links the privacy page and the terms under the form", () => {
    render(<AuthLayout>{null}</AuthLayout>);

    const legal = within(screen.getByRole("main")).getByRole("navigation", {
      name: "Legal",
    });
    expect(
      within(legal).getByRole("link", { name: "Privacy" }),
    ).toHaveAttribute("href", "/privacy");
    expect(within(legal).getByRole("link", { name: "Terms" })).toHaveAttribute(
      "href",
      "/terms",
    );
  });
});
