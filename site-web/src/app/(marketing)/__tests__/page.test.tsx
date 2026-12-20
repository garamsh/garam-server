import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import LandingPage from "@/app/(marketing)/page";

describe("landing page", () => {
  it("says what garam is for in one sentence", () => {
    render(<LandingPage />);

    expect(
      screen.getByRole("heading", {
        level: 1,
        name: "Make bots on your PC and work together with them.",
      }),
    ).toBeInTheDocument();
    // Count: the sentence is the page's only heading.
    expect(screen.getAllByRole("heading")).toHaveLength(1);
  });

  it("offers Download as its one action", () => {
    render(<LandingPage />);

    // Count: one link, and it is the download page.
    const links = screen.getAllByRole("link");
    expect(links).toHaveLength(1);
    expect(links[0]).toHaveAccessibleName("Download");
    expect(links[0]).toHaveAttribute("href", "/download");
  });

  it("shows the desktop app under the sentence and the button", () => {
    render(<LandingPage />);

    expect(
      screen.getByRole("img", { name: /^The garam desktop app/ }),
    ).toHaveAttribute("src", expect.stringContaining("desktop-cowork.webp"));
  });

  it("has the button there from the first frame, not rising in after the sentence", () => {
    render(<LandingPage />);

    expect(
      screen.getByRole("link", { name: "Download" }).className,
    ).not.toMatch(/animate-in/);
  });

  it("names no decision record and no identifier format", () => {
    const { container } = render(<LandingPage />);

    // Presence: an ADR number or a GRN anywhere in the page's text is
    // the builders' vocabulary reaching a first-time visitor.
    expect(container).not.toHaveTextContent(/ADR-\d|\bGRN\b/u);
  });
});
