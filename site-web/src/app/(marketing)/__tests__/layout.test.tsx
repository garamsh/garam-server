import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import MarketingLayout from "@/app/(marketing)/layout";

describe("marketing layout", () => {
  it("offers the download and the way in from the header", () => {
    render(<MarketingLayout>{null}</MarketingLayout>);

    const header = screen.getByRole("banner");
    expect(
      within(header).getByRole("link", { name: "Download" }),
    ).toHaveAttribute("href", "/download");
    expect(
      within(header).getByRole("link", { name: "Sign in" }),
    ).toHaveAttribute("href", "/login");
    // Sign in is the way to the console; it is not offered twice.
    expect(
      within(header).queryByRole("link", { name: "Open the console" }),
    ).toBeNull();
  });

  it("closes without saying the landing page's sentence again", () => {
    render(<MarketingLayout>{null}</MarketingLayout>);

    expect(screen.getByRole("contentinfo")).not.toHaveTextContent(
      "Make bots on your PC",
    );
  });

  it("repeats the product links in the footer, and no page anchors", () => {
    render(<MarketingLayout>{null}</MarketingLayout>);

    const footer = screen.getByRole("contentinfo");
    expect(
      within(footer).getByRole("link", { name: "Open the console" }),
    ).toHaveAttribute("href", "/console");
    expect(
      within(footer).getByRole("link", { name: "Sign in" }),
    ).toHaveAttribute("href", "/login");
    expect(
      within(footer).getByRole("link", { name: "Report abuse" }),
    ).toHaveAttribute("href", "/abuse");
    // The footer closes the download page too, where an anchor into
    // the landing page would point at nothing.
    for (const link of within(footer).getAllByRole("link")) {
      expect(link.getAttribute("href")).not.toMatch(/^#/u);
    }
  });

  it("links the privacy page and the terms from the footer", () => {
    render(<MarketingLayout>{null}</MarketingLayout>);

    const legal = within(screen.getByRole("contentinfo")).getByRole(
      "navigation",
      { name: "Legal" },
    );
    expect(
      within(legal).getByRole("link", { name: "Privacy" }),
    ).toHaveAttribute("href", "/privacy");
    expect(within(legal).getByRole("link", { name: "Terms" })).toHaveAttribute(
      "href",
      "/terms",
    );
  });
});
