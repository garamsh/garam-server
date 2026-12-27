import { screen } from "@testing-library/react";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import RegisterPage from "@/app/(auth)/register/page";
import { renderServerComponent } from "@/testing/render";
import { API_URL, acmeInvitation, signedOut } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
}));

const NO_PARAMS = { searchParams: Promise.resolve({}) };

/** The page as reached from an invitation link the proxy redirected. */
function invitedTo(token: string) {
  return {
    searchParams: Promise.resolve({ next: `/console/invitations/${token}` }),
  };
}

/**
 * The page as the issuer sends a visitor it found signed out to it:
 * continuing to the console's authorization request, which carries
 * `next` where given.
 */
function continuing(next?: string) {
  const authorize = `/api/oauth/authorize?${new URLSearchParams({
    client_id: "console",
    state: "s",
    ...(next === undefined ? {} : { next }),
  })}`;
  return {
    authorize,
    props: { searchParams: Promise.resolve({ continue: authorize }) },
  };
}

describe("register page", () => {
  it("offers the form to anyone, asking for no invitation", async () => {
    server.use(...signedOut());

    await renderServerComponent(RegisterPage(NO_PARAMS));

    expect(
      screen.getByRole("heading", { name: "Create an account" }),
    ).toBeInTheDocument();
    expect(screen.queryByLabelText("Invitation token")).toBeNull();
    expect(screen.getByLabelText("Username")).toBeRequired();
    expect(screen.getByLabelText("Password")).toBeRequired();
    expect(
      screen.getByRole("button", { name: "Create account" }),
    ).toBeInTheDocument();
  });

  it("offers the providers registered, each landing where the visitor was going", async () => {
    server.use(
      ...signedOut(),
      http.get(`${API_URL}/v1/auth/providers`, () =>
        HttpResponse.json(["google"]),
      ),
    );

    const { container } = await renderServerComponent(
      RegisterPage(invitedTo("secret-token")),
    );

    expect(
      screen.getByRole("button", { name: "Continue with Google" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Continue with Apple" }),
    ).toBeNull();
    expect(container.querySelector('input[name="next"]')).toHaveValue(
      "/console/invitations/secret-token",
    );
    expect(
      container.querySelector('input[type="hidden"][name="ageConfirmed"]'),
    ).toBeNull();
    expect(
      screen.getByRole("checkbox", { name: "I am 14 or older" }),
    ).not.toBeChecked();
  });

  it("says why a first sign-in came back, and only then", async () => {
    const notice =
      "New here? Confirm you are 14 or older and agree to the Terms of Service, then choose the button again.";
    server.use(...signedOut());
    const back = await renderServerComponent(
      RegisterPage({ searchParams: Promise.resolve({ age: "required" }) }),
    );
    expect(screen.getByRole("status")).toHaveTextContent(notice);
    back.unmount();

    await renderServerComponent(RegisterPage(NO_PARAMS));
    expect(screen.queryByText(notice)).toBeNull();
  });

  it("sends a visitor who already holds a session to the console", async () => {
    // Registering again would mint a second account and sign this
    // browser into it; an invitation is accepted from the console
    // instead (ADR-0041).
    await expect(
      renderServerComponent(RegisterPage(NO_PARAMS)),
    ).rejects.toThrow("NEXT_REDIRECT:/console");
  });

  it("says the API is unreachable instead of failing", async () => {
    server.use(http.get(`${API_URL}/v1/me`, () => HttpResponse.error()));

    await renderServerComponent(RegisterPage(NO_PARAMS));

    expect(
      screen.getByRole("heading", { name: "Cannot reach the API" }),
    ).toBeInTheDocument();
    expect(screen.queryByLabelText("Invitation token")).not.toBeInTheDocument();
  });

  it("fills the invitation in when reached from an invitation link", async () => {
    server.use(...signedOut());

    const { container } = await renderServerComponent(
      RegisterPage(invitedTo("secret-token")),
    );

    expect(
      screen.getByRole("heading", {
        name: "Create an account to join Acme",
      }),
    ).toBeInTheDocument();
    expect(screen.getByText("Joining as an admin")).toBeInTheDocument();
    // Nobody copies the token by hand: the field is not asked for, and
    // the form carries the token the link held.
    expect(screen.queryByLabelText("Invitation token")).toBeNull();
    expect(
      container.querySelector('input[type="hidden"][name="invitationToken"]'),
    ).toHaveValue("secret-token");
    expect(screen.getByRole("link", { name: "Sign in" })).toHaveAttribute(
      "href",
      "/login?next=%2Fconsole%2Finvitations%2Fsecret-token",
    );
  });

  it.each(["accepted", "expired"] as const)(
    "says an %s invitation can no longer be used instead of offering a form that would be refused",
    async (state) => {
      server.use(
        ...signedOut(),
        http.get(`${API_URL}/v1/invitations/secret-token`, () =>
          HttpResponse.json({ ...acmeInvitation, state }),
        ),
      );

      await renderServerComponent(RegisterPage(invitedTo("secret-token")));

      expect(screen.getByRole("status")).toHaveTextContent(
        state === "accepted"
          ? "This invitation has already been used"
          : "This invitation has expired",
      );
      expect(
        screen.queryByRole("button", { name: "Create account" }),
      ).toBeNull();
    },
  );

  it("fills in the invitation the authorization request carries, and carries the request on", async () => {
    server.use(...signedOut());
    const { authorize, props } = continuing(
      "/console/invitations/secret-token",
    );

    const { container } = await renderServerComponent(RegisterPage(props));

    expect(
      screen.getByRole("heading", { name: "Create an account to join Acme" }),
    ).toBeInTheDocument();
    expect(
      container.querySelector('input[type="hidden"][name="invitationToken"]'),
    ).toHaveValue("secret-token");
    expect(
      container.querySelector('input[type="hidden"][name="continue"]'),
    ).toHaveValue(authorize);
    expect(screen.getByRole("link", { name: "Sign in" })).toHaveAttribute(
      "href",
      `/login?${new URLSearchParams({ continue: authorize })}`,
    );
  });

  it.each([
    [
      "an invitation",
      invitedTo("secret-token"),
      "Create an account to join Acme",
    ],
    ["another app's request", continuing().props, "Create an account"],
  ])(
    "asks for an address where garam mails codes, reached by %s",
    async (_, props, heading) => {
      server.use(
        ...signedOut(),
        http.get(`${API_URL}/v1/auth/providers`, () =>
          HttpResponse.json(["google", "email"]),
        ),
      );

      const { container } = await renderServerComponent(RegisterPage(props));

      expect(
        screen.getByRole("heading", { name: heading }),
      ).toBeInTheDocument();
      expect(screen.getByLabelText("Email")).toBeInTheDocument();
      expect(screen.queryByLabelText("Username")).toBeNull();
      // Both ways land where the visitor was going.
      const next = container.querySelector('input[name="next"]');
      expect(next?.getAttribute("value")).toMatch(
        /secret-token|^\/api\/oauth\/authorize\?/u,
      );
    },
  );

  it("sends a signed-in visitor on to the authorization request it continues", async () => {
    const { authorize, props } = continuing();

    await expect(renderServerComponent(RegisterPage(props))).rejects.toThrow(
      `NEXT_REDIRECT:${authorize}`,
    );
  });

  it("sends a signed-in visitor on to the invitation rather than registering again", async () => {
    await expect(
      renderServerComponent(RegisterPage(invitedTo("secret-token"))),
    ).rejects.toThrow("NEXT_REDIRECT:/console/invitations/secret-token");
  });
});
