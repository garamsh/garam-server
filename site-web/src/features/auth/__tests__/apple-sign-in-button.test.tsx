import { readFileSync } from "node:fs";
import { join } from "node:path";

import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { AppleSignInButton } from "@/features/auth/components/apple-sign-in-button";

// Apple's guidelines allow only the logo artwork Apple publishes, and
// an approved title in black or white:
// https://developer.apple.com/design/human-interface-guidelines/sign-in-with-apple
describe("Apple sign-in button", () => {
  it("posts to the backend OAuth entry point under the approved title", () => {
    render(<AppleSignInButton locale="en" />);

    const button = screen.getByRole("button", { name: "Sign in with Apple" });
    const form = button.closest("form");
    expect(form).toHaveAttribute("method", "post");
    expect(form).toHaveAttribute("action", "/api/v1/auth/login/apple");
    expect(form?.querySelector('input[name="next"]')).toBeNull();
  });

  it("carries the return path in the form body, not the URL", () => {
    render(<AppleSignInButton locale="en" next="/console/invitations/tok-1" />);

    const form = screen
      .getByRole("button", { name: "Sign in with Apple" })
      .closest("form");
    expect(form).toHaveAttribute("action", "/api/v1/auth/login/apple");
    expect(
      form?.querySelector('input[type="hidden"][name="next"]'),
    ).toHaveValue("/console/invitations/tok-1");
  });

  it("carries the authorization request the sign-in continues to in the form body", () => {
    const authorize = "/api/oauth/authorize?client_id=desktop&state=s";
    render(<AppleSignInButton locale="en" next={authorize} />);

    const form = screen
      .getByRole("button", { name: "Sign in with Apple" })
      .closest("form");
    expect(
      form?.querySelector('input[type="hidden"][name="next"]'),
    ).toHaveValue(authorize);
    // No app is named: the landing is the whole of what the form carries.
    expect(form?.querySelector('input[name="app"]')).toBeNull();
  });

  it("draws Apple's own black logo file on the white button", () => {
    const { container } = render(<AppleSignInButton locale="en" />);

    const sources = [...container.querySelectorAll("img")].map((image) =>
      decodeURIComponent(image.getAttribute("src") ?? ""),
    );

    expect(sources).toHaveLength(1);
    expect(sources[0]).toContain(
      "/apple/Logo - SIWA - Left-aligned - Black - Medium.svg",
    );
    const file = sources[0]!.slice(sources[0]!.indexOf("/apple/"));
    expect(() =>
      readFileSync(join(process.cwd(), "public", file)),
    ).not.toThrow();
    // The design package's colours, the same on either theme.
    expect(screen.getByRole("button")).toHaveClass(
      "bg-apple",
      "text-apple-foreground",
      "border-apple-border",
    );
  });
});
