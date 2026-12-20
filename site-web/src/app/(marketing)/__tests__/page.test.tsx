import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import LandingPage from "@/app/(marketing)/page";

describe("landing page", () => {
  it("introduces the service without asking for a session", () => {
    render(<LandingPage />);

    expect(
      screen.getByRole("heading", {
        name: "One organization for the people and the agents that work in it.",
      }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "What an organization holds" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("heading", { name: "Invitation, not signup" }),
    ).toBeInTheDocument();
  });

  it("names no decision record and no identifier format", () => {
    const { container } = render(<LandingPage />);

    // Presence: an ADR number or a GRN anywhere in the page's text is
    // the builders' vocabulary reaching a first-time visitor.
    expect(container).not.toHaveTextContent(/ADR-\d|\bGRN\b/u);
  });

  it("offers the console and the login page as the ways in", () => {
    render(<LandingPage />);

    for (const link of screen.getAllByRole("link", {
      name: "Open the console",
    })) {
      expect(link).toHaveAttribute("href", "/console");
    }
    expect(screen.getByRole("link", { name: "Sign in" })).toHaveAttribute(
      "href",
      "/login",
    );
  });
});
