import { screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import MarketingLayout from "@/app/(marketing)/layout";
import { renderServerComponent } from "@/testing/render";
import { requestHeaders } from "@/testing/setup";

// The path the language switch reads; outside the router there is none.
const path = vi.hoisted(() => ({ name: "/" }));
vi.mock("next/navigation", () => ({ usePathname: () => path.name }));

const renderLayout = () =>
  renderServerComponent(MarketingLayout({ children: null }));

describe("marketing layout", () => {
  it("offers the way in and the download from the header", async () => {
    await renderLayout();

    const header = screen.getByRole("banner");
    expect(
      within(header).getByRole("link", { name: "Sign in" }),
    ).toHaveAttribute("href", "/login");
    expect(
      within(header).getByRole("link", { name: "Download" }),
    ).toHaveAttribute("href", "/download");
    // Sign in is not offered twice as "Open the console".
    expect(
      within(header).queryByRole("link", { name: "Open the console" }),
    ).toBeNull();
  });

  it.each(["/download", "/ko/download"])(
    "leaves the header's download off the download page (%s)",
    async (pathname) => {
      path.name = pathname;
      await renderLayout();

      expect(
        within(screen.getByRole("banner")).queryByRole("link", {
          name: "Download",
        }),
      ).toBeNull();
      path.name = "/";
    },
  );

  it("closes without saying the landing page's sentence again", async () => {
    await renderLayout();

    expect(screen.getByRole("contentinfo")).not.toHaveTextContent(
      "Make bots on your PC",
    );
  });

  it("closes on the privacy page, the terms, abuse reports and support", async () => {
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
    expect(
      within(footer).getByRole("link", { name: "support@garam.sh" }),
    ).toHaveAttribute("href", "mailto:support@garam.sh");
    expect(
      within(footer).getByRole("link", { name: "Sign in" }),
    ).toHaveAttribute("href", "/login");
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
      within(footer).getByRole("link", { name: "개인정보 처리방침" }),
    ).toHaveAttribute("href", "/privacy/ko");
    expect(
      within(footer).getByRole("link", { name: "이용약관" }),
    ).toHaveAttribute("href", "/terms/ko");
  });

  it.each([
    // The browser's address, then the path the server renders under a
    // rewrite: both name the same page.
    ["/", "en-US", "/ko", "한국어"],
    ["/download", "en-US", "/ko/download", "한국어"],
    ["/ko/download", "ko-KR", "/en/download", "English"],
    ["/en", "en-US", "/ko", "한국어"],
  ])(
    "offers %s in the other language, once, from the footer",
    async (pathname, acceptLanguage, href, name) => {
      path.name = pathname;
      requestHeaders.set("accept-language", acceptLanguage);
      await renderLayout();

      expect(screen.getAllByRole("link", { name })).toHaveLength(1);
      expect(
        within(screen.getByRole("contentinfo")).getByRole("link", { name }),
      ).toHaveAttribute("href", href);
      path.name = "/";
    },
  );

  it.each([
    [null, "/"],
    ["en", "/en"],
    ["ko", "/ko"],
  ])(
    "links the brand home in the language the address names (%s)",
    async (address, home) => {
      if (address) requestHeaders.set("x-garam-address-locale", address);
      await renderLayout();

      for (const region of ["banner", "contentinfo"]) {
        expect(
          within(screen.getByRole(region)).getByRole("link", {
            name: "GARAM",
          }),
        ).toHaveAttribute("href", home);
      }
    },
  );
});
