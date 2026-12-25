import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { PasswordSignInReveal } from "@/features/auth/components/password-sign-in-reveal";
import { navigate } from "@/lib/navigate";
import { enter } from "@/testing/enter";
import { API_URL, alice } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

vi.mock("@/lib/navigate", () => ({ navigate: vi.fn() }));

/** The password these tests sign in with; it is a fixture, not a value. */
const PASSWORD = "correct-horse-battery-staple";

describe("password sign-in reveal", () => {
  it("shows a link first and the form only once the link is followed", async () => {
    const user = userEvent.setup();
    render(<PasswordSignInReveal providers={["google"]} locale="en" />);
    expect(screen.queryByLabelText("Password")).not.toBeInTheDocument();

    await user.click(
      screen.getByRole("button", { name: "Sign in with password" }),
    );

    expect(screen.getByLabelText("Email or username")).toHaveFocus();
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
      http.post(`${API_URL}/v1/auth/password/login`, () =>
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
      <PasswordSignInReveal
        providers={["google"]}
        locale="en"
        next="/console"
      />,
    );
    await user.click(
      screen.getByRole("button", { name: "Sign in with password" }),
    );
    await enter(user, screen.getByLabelText("Email or username"), "alice");
    await enter(user, screen.getByLabelText("Password"), PASSWORD);
    await user.click(screen.getByRole("button", { name: "Sign in" }));

    await waitFor(() => expect(navigate).toHaveBeenCalledWith("/console"));
  });

  it("announces a refusal as an alert", async () => {
    server.use(
      http.post(`${API_URL}/v1/auth/password/login`, () =>
        problem(401, "unauthenticated", "refused"),
      ),
    );
    const user = userEvent.setup();
    render(<PasswordSignInReveal providers={["google"]} locale="en" />);
    await user.click(
      screen.getByRole("button", { name: "Sign in with password" }),
    );
    await enter(user, screen.getByLabelText("Email or username"), "alice");
    await enter(user, screen.getByLabelText("Password"), "wrong-password-here");
    await user.click(screen.getByRole("button", { name: "Sign in" }));

    expect(await screen.findByRole("alert")).toBeInTheDocument();
  });
});
