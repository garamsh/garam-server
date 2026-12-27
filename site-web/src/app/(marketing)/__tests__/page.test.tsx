import { screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import LandingPage from "@/app/(marketing)/page";
import { renderServerComponent } from "@/testing/render";
import { requestHeaders } from "@/testing/setup";

const renderLanding = () => renderServerComponent(LandingPage());

describe("landing page", () => {
  it("says what garam is for in one sentence", async () => {
    await renderLanding();

    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "Make bots on your PC and work together with them.",
      }),
    ).toBeInTheDocument();
    // Count: the sentence is the page's only heading.
    expect(screen.getAllByRole("heading")).toHaveLength(1);
  });

  it("offers Download as its one action", async () => {
    await renderLanding();

    // Count: one link, and it is the download page.
    const links = screen.getAllByRole("link");
    expect(links).toHaveLength(1);
    expect(links[0]).toHaveAccessibleName("Download");
    expect(links[0]).toHaveAttribute("href", "/download");
  });

  it("shows the desktop app under the sentence and the button, in the page's language", async () => {
    await renderLanding();

    expect(
      screen.getByRole("img", { name: /^The garam desktop app/ }),
    ).toHaveAttribute("src", expect.stringContaining("desktop-chat-en.webp"));
  });

  it("is in Korean for a browser that asks for Korean, its shot too", async () => {
    requestHeaders.set("accept-language", "ko-KR,ko;q=0.9,en;q=0.8");
    await renderLanding();

    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "PC에서 봇을 만들고, 봇과 함께 일하세요.",
      }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "내려받기" })).toHaveAttribute(
      "href",
      "/download",
    );
    expect(
      screen.getByRole("img", { name: /^garam 데스크톱 앱/ }),
    ).toHaveAttribute("src", expect.stringContaining("desktop-chat-ko.webp"));
  });

  it.each([
    ["en", "/en/download", "Download"],
    ["ko", "/ko/download", "내려받기"],
  ])(
    "keeps the language its address names (%s) on the way to the download",
    async (address, href, name) => {
      requestHeaders.set("x-garam-address-locale", address);
      requestHeaders.set("x-garam-locale", address);
      await renderLanding();

      expect(screen.getByRole("link", { name })).toHaveAttribute("href", href);
    },
  );

  it("has the button there from the first frame, not rising in after the sentence", async () => {
    await renderLanding();

    expect(
      screen.getByRole("link", { name: "Download" }).className,
    ).not.toMatch(/animate-in/);
  });

  it("names no decision record and no identifier format", async () => {
    const { container } = await renderLanding();

    // Presence: an ADR number or a GRN anywhere in the page's text is
    // the builders' vocabulary reaching a first-time visitor.
    expect(container).not.toHaveTextContent(/ADR-\d|\bGRN\b/u);
  });
});
