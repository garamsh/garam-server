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
    render(<AppleSignInButton />);

    const button = screen.getByRole("button", { name: "Sign in with Apple" });
    const form = button.closest("form");
    expect(form).toHaveAttribute("method", "post");
    expect(form).toHaveAttribute("action", "/api/v1/auth/login/apple");
    expect(form?.querySelector('input[name="next"]')).toBeNull();
  });

  it("carries the return path in the form body, not the URL", () => {
    render(<AppleSignInButton returnPath="/console/invitations/tok-1" />);

    const form = screen
      .getByRole("button", { name: "Sign in with Apple" })
      .closest("form");
    expect(form).toHaveAttribute("action", "/api/v1/auth/login/apple");
    expect(
      form?.querySelector('input[type="hidden"][name="next"]'),
    ).toHaveValue("/console/invitations/tok-1");
  });

  it("names the app the sign-in is for in the form body", () => {
    render(<AppleSignInButton app="console" returnPath="/console/acme" />);

    const form = screen
      .getByRole("button", { name: "Sign in with Apple" })
      .closest("form");
    expect(form?.querySelector('input[type="hidden"][name="app"]')).toHaveValue(
      "console",
    );
  });

  it("draws Apple's own logo files for the black and the white button", () => {
    const { container } = render(<AppleSignInButton />);

    const sources = [...container.querySelectorAll("img")].map((image) =>
      decodeURIComponent(image.getAttribute("src") ?? ""),
    );

    expect(sources).toHaveLength(2);
    expect(sources[0]).toContain(
      "/apple/Logo - SIWA - Left-aligned - White - Medium.svg",
    );
    expect(sources[1]).toContain(
      "/apple/Logo - SIWA - Left-aligned - Black - Medium.svg",
    );
    for (const source of sources) {
      const file = source.slice(source.indexOf("/apple/"));
      expect(() =>
        readFileSync(join(process.cwd(), "public", file)),
      ).not.toThrow();
    }
  });
});
