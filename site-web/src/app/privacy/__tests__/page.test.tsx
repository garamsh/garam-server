import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import PrivacyKoPage from "@/app/privacy/ko/page";
import PrivacyKoPreviousPage from "@/app/privacy/ko/previous/page";
import PrivacyPage from "@/app/privacy/page";

describe("privacy page", () => {
  it("says what a Google sign-in keeps and that no model key is received", () => {
    render(<PrivacyPage />);

    expect(
      screen.getByRole("heading", { level: 1, name: "Privacy" }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/keeps your Google account ID/),
    ).toBeInTheDocument();
    expect(screen.getByText(/Your photo is not read/)).toBeInTheDocument();
    expect(
      screen.getByText(/garam does not receive your model API keys/),
    ).toBeInTheDocument();
  });

  it("says an address is kept only as a hash", () => {
    render(<PrivacyPage />);

    expect(
      screen.getByText(/keeps a hash of an address, never the address/),
    ).toBeInTheDocument();
  });

  it("says when a deleted account is erased and what an only owner does", () => {
    render(<PrivacyPage />);

    expect(
      screen.getByText(/After 7 days garam permanently deletes/),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/only owner of an organization, you cannot delete/),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/in backups for up to 70 more days/),
    ).toBeInTheDocument();
  });

  it("lists each cookie garam sets", () => {
    render(<PrivacyPage />);

    for (const name of [
      "garam_session",
      "garam_known",
      "garam_org",
      "garam-locale",
      "garam-tz",
    ]) {
      expect(screen.getByRole("cell", { name })).toBeInTheDocument();
    }
  });

  it("links the previous version, which links back", () => {
    render(<PrivacyKoPage />);
    expect(screen.getByRole("link", { name: "이전 판 보기" })).toHaveAttribute(
      "href",
      "/privacy/ko/previous",
    );

    render(<PrivacyKoPreviousPage />);
    expect(
      screen.getByRole("link", { name: "지금의 판 보기" }),
    ).toHaveAttribute("href", "/privacy/ko");
  });

  it("links its Korean version", () => {
    render(<PrivacyPage />);
    expect(screen.getByRole("link", { name: "한국어" })).toHaveAttribute(
      "href",
      "/privacy/ko",
    );

    render(<PrivacyKoPage />);
    expect(
      screen.getByRole("heading", { level: 1, name: "개인정보 처리방침" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "English" })).toHaveAttribute(
      "href",
      "/privacy",
    );
  });

  it("has the same parts, points and rows in both languages", () => {
    const shape = (page: React.ReactElement) => {
      const { container, unmount } = render(page);
      const parts = [...container.querySelectorAll("section")].map((part) => [
        part.querySelectorAll("p").length,
        part.querySelectorAll("li").length,
        part.querySelectorAll("tr").length,
      ]);
      unmount();
      return parts;
    };

    expect(shape(<PrivacyKoPage />)).toEqual(shape(<PrivacyPage />));
  });
});
