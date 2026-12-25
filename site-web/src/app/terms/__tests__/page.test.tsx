import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import TermsKoPage from "@/app/terms/ko/page";
import TermsPage from "@/app/terms/page";

describe("terms page", () => {
  it("says how one joins an organization and links the privacy page", () => {
    render(<TermsPage />);

    expect(
      screen.getByRole("heading", { level: 1, name: "Terms" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/only by an invitation from it/),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Privacy" })).toHaveAttribute(
      "href",
      "/privacy",
    );
  });

  it("has a Korean version that links back", () => {
    render(<TermsKoPage />);

    expect(
      screen.getByRole("heading", { level: 1, name: "서비스 약관" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "English" })).toHaveAttribute(
      "href",
      "/terms",
    );
    expect(
      screen.getByRole("link", { name: "개인정보 처리방침" }),
    ).toHaveAttribute("href", "/privacy/ko");
  });

  it("has the same parts and points in both languages", () => {
    const shape = (page: React.ReactElement) => {
      const { container, unmount } = render(page);
      const parts = [...container.querySelectorAll("section")].map((part) => [
        part.querySelectorAll("p").length,
        part.querySelectorAll("li").length,
      ]);
      unmount();
      return parts;
    };

    expect(shape(<TermsKoPage />)).toEqual(shape(<TermsPage />));
  });
});
