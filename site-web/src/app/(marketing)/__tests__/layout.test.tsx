import { screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import MarketingLayout from "@/app/(marketing)/layout";
import { renderServerComponent } from "@/testing/render";
import { requestHeaders } from "@/testing/setup";

const renderLayout = () =>
  renderServerComponent(MarketingLayout({ children: null }));

describe("marketing layout", () => {
  it("offers the way in from the header, and the download only as the page's own button", async () => {
    await renderLayout();

    const header = screen.getByRole("banner");
    expect(
      within(header).getByRole("link", { name: "Sign in" }),
    ).toHaveAttribute("href", "/login");
    // Download is the landing's one button; the header does not repeat
    // it, and Sign in is not offered twice as "Open the console".
    expect(within(header).queryByRole("link", { name: "Download" })).toBeNull();
    expect(
      within(header).queryByRole("link", { name: "Open the console" }),
    ).toBeNull();
  });

  it("closes without saying the landing page's sentence again", async () => {
    await renderLayout();

    expect(screen.getByRole("contentinfo")).not.toHaveTextContent(
      "Make bots on your PC",
    );
  });

  it("closes on one row of the privacy page, the terms and where to report abuse", async () => {
    await renderLayout();

    const footer = screen.getByRole("contentinfo");
    const legal = within(footer).getByRole("navigation", { name: "Legal" });
    expect(
      within(legal).getByRole("link", { name: "Privacy" }),
    ).toHaveAttribute("href", "/privacy");
    expect(within(legal).getByRole("link", { name: "Terms" })).toHaveAttribute(
      "href",
      "/terms",
    );
    expect(
      within(legal).getByRole("link", { name: "Report abuse" }),
    ).toHaveAttribute("href", "/abuse");
    // The ways in are the header's and the page's; the footer does not
    // list them again, nor point at an anchor of one page.
    expect(within(footer).queryByRole("link", { name: "Sign in" })).toBeNull();
    for (const link of within(footer).getAllByRole("link")) {
      expect(link.getAttribute("href")).not.toMatch(/^#/u);
    }
  });

  it("is in Korean for a browser that asks for Korean, and links the Korean legal pages", async () => {
    requestHeaders.set("accept-language", "ko-KR,ko;q=0.9");
    await renderLayout();

    expect(
      within(screen.getByRole("banner")).getByRole("link", { name: "로그인" }),
    ).toHaveAttribute("href", "/login");
    const footer = screen.getByRole("contentinfo");
    expect(
      within(footer).getByRole("link", { name: "개인정보" }),
    ).toHaveAttribute("href", "/privacy/ko");
    expect(within(footer).getByRole("link", { name: "약관" })).toHaveAttribute(
      "href",
      "/terms/ko",
    );
  });
});
