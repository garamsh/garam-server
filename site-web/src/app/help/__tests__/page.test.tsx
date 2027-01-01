import { render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import HelpKoPage from "@/app/help/ko/page";
import HelpPage from "@/app/help/page";
import { env } from "@/env";

// The addresses the app opens the page at, those of the downloads on a
// Mac left out until the Mac app is out.
const ANCHORS = [
  "ai-download",
  "ai-download-missing",
  "ai-download-old",
  "ai-sign-in",
  "ai-sign-in-browser",
  "ai-sign-in-code",
  "ai-sign-in-codex",
  "ai-sign-in-again",
  "bot-not-answering",
  "bot-service-off",
  "bot-paused",
  "bot-limit",
  "bot-sign-in",
  "bot-failed-answer",
  "bot-stuck",
  "bot-organization",
  "contact",
];

afterEach(() => {
  env.GARAM_HELP_PAGE = false;
});

describe.each([
  ["/help", HelpPage, "en", "Help", /\bMac\b|Try again|disk/],
  ["/help/ko", HelpKoPage, "ko", "도움말", /Mac|다시 시도|디스크/],
] as const)("%s", (_address, Page, lang, title, macWords) => {
  it("is not found where the deployment leaves the page off", () => {
    expect(() => render(<Page />)).toThrow(
      expect.objectContaining({
        digest: "NEXT_HTTP_ERROR_FALLBACK;404",
      }),
    );
  });

  it("has every heading at its address, and none of the Mac's", () => {
    env.GARAM_HELP_PAGE = true;
    const { container } = render(<Page />);

    expect(screen.getByRole("main")).toHaveAttribute("lang", lang);
    expect(
      screen.getByRole("heading", { level: 1, name: title }),
    ).toBeInTheDocument();
    const headings = [...container.querySelectorAll("h2, h3")];
    expect(headings.map((heading) => heading.id)).toEqual(ANCHORS);
    for (const link of container.querySelectorAll('a[href^="#"]')) {
      expect(ANCHORS).toContain(link.getAttribute("href")!.slice(1));
    }
    expect(container.textContent).not.toMatch(macWords);
  });
});
