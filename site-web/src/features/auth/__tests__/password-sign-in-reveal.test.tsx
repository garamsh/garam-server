import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { Component, type ReactNode } from "react";
import { describe, expect, it, vi } from "vitest";

import { PasswordSignInReveal } from "@/features/auth/components/password-sign-in-reveal";
import { enter } from "@/testing/enter";
import { API_URL, alice } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
}));

/** The password these tests sign in with; it is a fixture, not a value. */
const PASSWORD = "correct-horse-battery-staple";

/** Shows where the action's `redirect()` was sending the reader. */
class Navigation extends Component<
  { children: ReactNode },
  { to: string | null }
> {
  state = { to: null };
  static getDerivedStateFromError(error: Error) {
    return { to: error.message };
  }
  render() {
    return this.state.to ?? this.props.children;
  }
}

describe("password sign-in reveal", () => {
  it("shows a link first and the form only once the link is followed", async () => {
    const user = userEvent.setup();
    render(<PasswordSignInReveal />);
    expect(screen.queryByLabelText("Password")).not.toBeInTheDocument();

    await user.click(
      screen.getByRole("button", { name: "Sign in with password" }),
    );

    expect(screen.getByLabelText("Username")).toHaveFocus();
    expect(screen.getByLabelText("Password")).toHaveAttribute(
      "type",
      "password",
    );
    expect(
      screen.queryByRole("button", { name: "Sign in with password" }),
    ).not.toBeInTheDocument();
  });

  it("signs a password-only account in once revealed", async () => {
    server.use(
      http.post(`${API_URL}/auth/password/login`, () =>
        HttpResponse.json(alice, {
          headers: {
            "set-cookie":
              "garam_session=s; Path=/; Max-Age=3600; HttpOnly; SameSite=Lax",
          },
        }),
      ),
    );
    const user = userEvent.setup();
    render(
      <Navigation>
        <PasswordSignInReveal returnPath="/console" />
      </Navigation>,
    );
    await user.click(
      screen.getByRole("button", { name: "Sign in with password" }),
    );
    await enter(user, screen.getByLabelText("Username"), "alice");
    await enter(user, screen.getByLabelText("Password"), PASSWORD);
    await user.click(screen.getByRole("button", { name: "Sign in" }));

    expect(
      await screen.findByText(
        "NEXT_REDIRECT:http://console.garam.localhost:3000/console",
      ),
    ).toBeInTheDocument();
  });

  it("announces a refusal as an alert", async () => {
    server.use(
      http.post(`${API_URL}/auth/password/login`, () =>
        HttpResponse.json(
          { kind: "unauthenticated", message: "refused" },
          { status: 401 },
        ),
      ),
    );
    const user = userEvent.setup();
    render(<PasswordSignInReveal />);
    await user.click(
      screen.getByRole("button", { name: "Sign in with password" }),
    );
    await enter(user, screen.getByLabelText("Username"), "alice");
    await enter(user, screen.getByLabelText("Password"), "wrong-password-here");
    await user.click(screen.getByRole("button", { name: "Sign in" }));

    expect(await screen.findByRole("alert")).toBeInTheDocument();
  });
});
