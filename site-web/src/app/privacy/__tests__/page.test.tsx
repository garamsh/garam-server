import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import PrivacyKoPage from "@/app/privacy/ko/page";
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

  it("says an invited address is kept only as a hash", () => {
    render(<PrivacyPage />);

    expect(
      screen.getByText(
        /keeps\s+only a hash of your address, never the address/,
      ),
    ).toBeInTheDocument();
  });

  it("lists each cookie garam sets", () => {
    render(<PrivacyPage />);

    for (const name of ["garam_session", "garam-locale", "garam-tz"]) {
      expect(screen.getByRole("cell", { name })).toBeInTheDocument();
    }
  });

  it("links its Korean version, which says the same parts", () => {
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
    expect(screen.getAllByRole("heading", { level: 2 })).toHaveLength(2 * 7);
  });
});
