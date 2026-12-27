import { readFileSync } from "node:fs";
import { join } from "node:path";

import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { GoogleSignInButton } from "@/features/auth/components/google-sign-in-button";

// Google's branding guidelines set a custom button's mark, its
// approved title in each language, and its colours in both themes:
// https://developers.google.com/identity/branding-guidelines
describe("Google sign-in button", () => {
  it("posts to the backend OAuth entry point under the approved label", () => {
    render(<GoogleSignInButton locale="en" />);

    const button = screen.getByRole("button", { name: "Sign in with Google" });
    const form = button.closest("form");
    expect(form).toHaveAttribute("method", "post");
    expect(form).toHaveAttribute("action", "/api/v1/auth/login/google");
    expect(form?.querySelector('input[name="next"]')).toBeNull();
  });

  it("carries the return path in the form body, not the URL", () => {
    render(
      <GoogleSignInButton locale="en" next="/console/invitations/tok-1" />,
    );

    const form = screen
      .getByRole("button", { name: "Sign in with Google" })
      .closest("form");
    expect(form).toHaveAttribute("action", "/api/v1/auth/login/google");
    expect(
      form?.querySelector('input[type="hidden"][name="next"]'),
    ).toHaveValue("/console/invitations/tok-1");
  });

  it("carries the authorization request the sign-in continues to in the form body", () => {
    const authorize = "/api/oauth/authorize?client_id=desktop&state=s";
    render(<GoogleSignInButton locale="en" next={authorize} />);

    const form = screen
      .getByRole("button", { name: "Sign in with Google" })
      .closest("form");
    expect(
      form?.querySelector('input[type="hidden"][name="next"]'),
    ).toHaveValue(authorize);
    // No app is named: the landing is the whole of what the form carries.
    expect(form?.querySelector('input[name="app"]')).toBeNull();
  });

  it("draws Google's G file beside the approved title, in the page's language", () => {
    const { rerender } = render(<GoogleSignInButton locale="en" />);

    const button = screen.getByRole("button", { name: "Sign in with Google" });
    const mark = button.querySelector("img");
    expect(mark).toHaveAttribute(
      "src",
      expect.stringContaining("/google/g.svg"),
    );
    // Hidden from the name.
    expect(mark).toHaveAttribute("alt", "");
    expect(() =>
      readFileSync(join(process.cwd(), "public/google/g.svg")),
    ).not.toThrow();
    expect(button).toHaveClass(
      "bg-google",
      "text-google-foreground",
      "border-google-border",
    );

    rerender(<GoogleSignInButton locale="ko" />);
    expect(
      screen.getByRole("button", { name: "Google 계정으로 로그인" }),
    ).toBeInTheDocument();
  });
});
