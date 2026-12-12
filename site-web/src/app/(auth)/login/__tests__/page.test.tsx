import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import LoginPage from "@/app/(auth)/login/page";
import { renderServerComponent } from "@/testing/render";
import {
  API_URL,
  acmeInvitation,
  signedOutWith,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";

vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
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

describe("login page", () => {
  it("offers the Google sign-in button while signed out", async () => {
    server.use(...signedOutWith(["google"]));

    await renderServerComponent(LoginPage(NO_PARAMS));

    expect(
      screen.getByRole("heading", { name: "Sign in to garam" }),
    ).toBeInTheDocument();
    expect(
      screen
        .getByRole("button", { name: "Sign in with Google" })
        .closest("form"),
    ).toHaveAttribute("action", "/api/auth/login/google");
    expect(
      screen.getByRole("link", { name: "Back to the home page" }),
    ).toHaveAttribute("href", "/");
  });

  // #2460 §9: where the backend registers a provider, its buttons are
  // the whole way in; the password form and the way to register are the
  // fallback for a deployment that registers none. Each half is the
  // other's control.
  it("offers only the provider buttons where one is registered, and the password form and the way to register where none is", async () => {
    server.use(...signedOutWith(["google", "apple"]));
    const registered = await renderServerComponent(LoginPage(NO_PARAMS));
    expect(
      screen.getByRole("button", { name: "Sign in with Google" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Sign in with Apple" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Sign in" }),
    ).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Password")).not.toBeInTheDocument();
    // The form is one link away, for an account that holds only a password.
    expect(
      screen.getByRole("button", { name: "Sign in with password" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("link", { name: "Create one" }),
    ).not.toBeInTheDocument();
    expect(screen.queryByText("or")).not.toBeInTheDocument();
    registered.unmount();

    server.use(...signedOutWith([]));
    await renderServerComponent(LoginPage(NO_PARAMS));
    expect(screen.getByLabelText("Username")).toBeInTheDocument();
    expect(screen.getByLabelText("Password")).toHaveAttribute(
      "type",
      "password",
    );
    expect(screen.getByRole("button", { name: "Sign in" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Create one" })).toHaveAttribute(
      "href",
      "/register",
    );
    // No link to the form where it is already shown.
    expect(
      screen.queryByRole("button", { name: "Sign in with password" }),
    ).not.toBeInTheDocument();
  });

  it("reveals the password form on the same page where a provider is registered", async () => {
    server.use(...signedOutWith(["google"]));
    await renderServerComponent(LoginPage(NO_PARAMS));
    expect(screen.queryByLabelText("Password")).not.toBeInTheDocument();

    await userEvent.click(
      screen.getByRole("button", { name: "Sign in with password" }),
    );

    expect(screen.getByLabelText("Password")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Sign in" })).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Sign in with Google" }),
    ).toBeInTheDocument();
  });

  // The three tests below assert a refusal, so each carries the control
  // that isolates the mechanism in the same test (`testing.md`
  // §Failing): the same page, the same query, with the backend
  // registering the provider. Without it an absent button could be a
  // page that failed to render or a query that never matched anything.
  it("offers a provider button only when the backend registers one", async () => {
    server.use(...signedOutWith(["google"]));
    const registered = await renderServerComponent(LoginPage(NO_PARAMS));
    expect(
      screen.getByRole("button", { name: "Sign in with Google" }),
    ).toBeInTheDocument();
    registered.unmount();

    server.use(...signedOutWith([]));
    await renderServerComponent(LoginPage(NO_PARAMS));
    expect(
      screen.queryByRole("button", { name: "Sign in with Google" }),
    ).not.toBeInTheDocument();
    // Presence, and wide on purpose: no element's text names the
    // provider.
    expect(screen.queryByText(/Google/)).not.toBeInTheDocument();
    // The password form is the way in that remains, so a deployment
    // that configures no provider is still usable.
    expect(screen.getByRole("button", { name: "Sign in" })).toBeInTheDocument();
  });

  it("offers the Apple button only where the backend registers apple, above Google's", async () => {
    server.use(...signedOutWith(["google", "apple"]));
    const both = await renderServerComponent(LoginPage(NO_PARAMS));
    const apple = screen.getByRole("button", { name: "Sign in with Apple" });
    const google = screen.getByRole("button", { name: "Sign in with Google" });
    expect(apple.closest("form")).toHaveAttribute(
      "action",
      "/api/auth/login/apple",
    );
    expect(
      apple.compareDocumentPosition(google) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    both.unmount();

    server.use(...signedOutWith(["apple"]));
    const appleOnly = await renderServerComponent(LoginPage(NO_PARAMS));
    expect(
      screen.getByRole("button", { name: "Sign in with Apple" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Sign in with Google" }),
    ).not.toBeInTheDocument();
    expect(screen.queryByText(/Google/)).not.toBeInTheDocument();
    appleOnly.unmount();

    server.use(...signedOutWith(["google"]));
    await renderServerComponent(LoginPage(NO_PARAMS));
    expect(
      screen.queryByRole("button", { name: "Sign in with Apple" }),
    ).not.toBeInTheDocument();
    expect(screen.queryByText(/Apple/)).not.toBeInTheDocument();
  });

  it("offers no button for a provider it holds none for", async () => {
    server.use(...signedOutWith(["google"]));
    const known = await renderServerComponent(LoginPage(NO_PARAMS));
    expect(
      screen.getByRole("button", { name: "Sign in with Google" }),
    ).toBeInTheDocument();
    known.unmount();

    server.use(...signedOutWith(["github"]));
    await renderServerComponent(LoginPage(NO_PARAMS));
    expect(
      screen.queryByRole("button", { name: "Sign in with Google" }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Sign in" })).toBeInTheDocument();
  });

  it("offers no provider button when the provider list cannot be read", async () => {
    server.use(...signedOutWith(["google"]));
    const readable = await renderServerComponent(LoginPage(NO_PARAMS));
    expect(
      screen.getByRole("button", { name: "Sign in with Google" }),
    ).toBeInTheDocument();
    readable.unmount();

    server.use(
      ...signedOutWith([]),
      http.get(`${API_URL}/auth/providers`, () => HttpResponse.error()),
    );
    await renderServerComponent(LoginPage(NO_PARAMS));
    expect(
      screen.queryByRole("button", { name: "Sign in with Google" }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Sign in" })).toBeInTheDocument();
  });

  // The account sentence renders in the provider branch and the
  // membership sentence in the fallback, so each render is the other's
  // control (`testing.md` §Failing).
  it("says the first sign-in creates an account only where a provider is registered, and what an invitation joins where none is", async () => {
    server.use(...signedOutWith(["google"]));
    const registered = await renderServerComponent(LoginPage(NO_PARAMS));
    expect(
      screen.getByText("Your first sign-in creates your account."),
    ).toBeInTheDocument();
    expect(
      screen.queryByText(/Membership in an organization is by invitation/),
    ).not.toBeInTheDocument();
    registered.unmount();

    server.use(...signedOutWith([]));
    await renderServerComponent(LoginPage(NO_PARAMS));
    expect(
      screen.queryByText(/first sign-in creates your account/),
    ).not.toBeInTheDocument();
    expect(
      screen.getByText(/Membership in an organization is by invitation/),
    ).toBeInTheDocument();
  });

  it("says the API is unreachable instead of failing", async () => {
    server.use(http.get(`${API_URL}/me`, () => HttpResponse.error()));

    await renderServerComponent(LoginPage(NO_PARAMS));

    expect(
      screen.getByRole("heading", { name: "Cannot reach the API" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Sign in with Google" }),
    ).not.toBeInTheDocument();
  });

  it("says the API is unreachable when a dependency garam needs is down", async () => {
    server.use(
      http.get(`${API_URL}/me`, () =>
        HttpResponse.json(
          { kind: "unavailable", message: "internal error" },
          { status: 503 },
        ),
      ),
    );

    await renderServerComponent(LoginPage(NO_PARAMS));

    expect(
      screen.getByRole("heading", { name: "Cannot reach the API" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Sign in" }),
    ).not.toBeInTheDocument();
  });

  it("sends an already signed-in visitor to the console", async () => {
    await expect(renderServerComponent(LoginPage(NO_PARAMS))).rejects.toThrow(
      "NEXT_REDIRECT:http://console.garam.localhost:3000/console",
    );
  });

  it("sends an already signed-in visitor on to where they were going", async () => {
    await expect(
      renderServerComponent(LoginPage(invitedTo("secret-token"))),
    ).rejects.toThrow(
      "NEXT_REDIRECT:http://console.garam.localhost:3000/console/invitations/secret-token",
    );
  });

  // The control is the console path the same parameter carries above:
  // only a path outside the console is dropped.
  it("drops a return path that leaves the console", async () => {
    await expect(
      renderServerComponent(
        LoginPage({
          searchParams: Promise.resolve({ next: "//evil.example/console" }),
        }),
      ),
    ).rejects.toThrow(
      /^NEXT_REDIRECT:http:\/\/console\.garam\.localhost:3000\/console$/,
    );
  });

  it("names the invitation it was reached for and carries it to sign-in and to register", async () => {
    server.use(...signedOutWith([]));

    const { container } = await renderServerComponent(
      LoginPage(invitedTo("secret-token")),
    );

    expect(
      screen.getByRole("heading", { name: "Sign in to join Acme" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Joining as an admin")).toBeInTheDocument();
    expect(
      container.querySelector('input[type="hidden"][name="next"]'),
    ).toHaveValue("/console/invitations/secret-token");
    expect(screen.getByRole("link", { name: "Create one" })).toHaveAttribute(
      "href",
      "/register?next=%2Fconsole%2Finvitations%2Fsecret-token",
    );
  });

  // The test above is the control: the same path, read for the console.
  it("reads no invitation from a path on cowork, which only spells like one", async () => {
    const read = vi.fn();
    server.use(
      ...signedOutWith([]),
      http.get(`${API_URL}/invitations/secret-token`, () => {
        read();
        return HttpResponse.json(acmeInvitation);
      }),
    );

    await renderServerComponent(
      LoginPage({
        searchParams: Promise.resolve({
          app: "cowork",
          next: "/console/invitations/secret-token",
        }),
      }),
    );

    expect(read).not.toHaveBeenCalled();
    expect(
      screen.getByRole("heading", { name: "Sign in to garam" }),
    ).toBeInTheDocument();
  });

  it("says an invitation can no longer be used, and still offers to sign in", async () => {
    server.use(
      ...signedOutWith([]),
      http.get(`${API_URL}/invitations/secret-token`, () =>
        HttpResponse.json({ ...acmeInvitation, state: "expired" }),
      ),
    );

    await renderServerComponent(LoginPage(invitedTo("secret-token")));

    expect(screen.getByRole("status")).toHaveTextContent(
      "This invitation has expired",
    );
    expect(
      screen.getByRole("heading", { name: "Sign in to garam" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Sign in" })).toBeInTheDocument();
  });

  it("sends a visitor signed in here on to the cowork path they were going to", async () => {
    await expect(
      renderServerComponent(
        LoginPage({
          searchParams: Promise.resolve({ app: "cowork", next: "/acme" }),
        }),
      ),
    ).rejects.toThrow(
      /^NEXT_REDIRECT:http:\/\/cowork\.garam\.localhost:3100\/acme$/,
    );
  });

  it("has no page for an app off the list, rather than signing in to the console", async () => {
    await expect(
      renderServerComponent(
        LoginPage({
          searchParams: Promise.resolve({ app: "evil", next: "/console" }),
        }),
      ),
    ).rejects.toThrow("NEXT_NOT_FOUND");
  });

  it("carries cowork in every form, and leaves its path off the way to register", async () => {
    const cowork = {
      searchParams: Promise.resolve({ app: "cowork", next: "/acme" }),
    };
    server.use(...signedOutWith(["google", "apple"]));
    const registered = await renderServerComponent(LoginPage(cowork));
    const forms = ["Sign in with Google", "Sign in with Apple"].map((name) =>
      screen.getByRole("button", { name }).closest("form"),
    );
    for (const form of forms) {
      expect(form?.querySelector('input[name="app"]')).toHaveValue("cowork");
      expect(form?.querySelector('input[name="next"]')).toHaveValue("/acme");
    }
    registered.unmount();

    server.use(...signedOutWith([]));
    await renderServerComponent(LoginPage(cowork));
    const password = screen
      .getByRole("button", { name: "Sign in" })
      .closest("form");
    expect(password?.querySelector('input[name="app"]')).toHaveValue("cowork");
    expect(password?.querySelector('input[name="next"]')).toHaveValue("/acme");
    expect(screen.getByRole("link", { name: "Create one" })).toHaveAttribute(
      "href",
      "/register",
    );
  });

  it("hands the Google sign-in the invitation it was reached for, in the form body", async () => {
    server.use(...signedOutWith(["google"]));

    await renderServerComponent(LoginPage(invitedTo("secret-token")));

    const form = screen
      .getByRole("button", { name: "Sign in with Google" })
      .closest("form");
    expect(form).toHaveAttribute("action", "/api/auth/login/google");
    expect(
      form?.querySelector('input[type="hidden"][name="next"]'),
    ).toHaveValue("/console/invitations/secret-token");
    expect(screen.queryByText(/open your invitation link again/)).toBeNull();
  });
  // The backend's form callback sends a sign-in that stopped at the
  // provider back here with `error` (#2590). The control is the same
  // page without the parameter, and with one the page does not know.
  it("says a sign-in stopped at the provider, and only for the values the backend sends", async () => {
    server.use(...signedOutWith(["apple"]));

    const cancelled = await renderServerComponent(
      LoginPage({
        searchParams: Promise.resolve({ error: "oauth_cancelled" }),
      }),
    );
    expect(screen.getByRole("status")).toHaveTextContent(
      "Sign-in was cancelled at the provider.",
    );
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    cancelled.unmount();

    const failed = await renderServerComponent(
      LoginPage({ searchParams: Promise.resolve({ error: "oauth_failed" }) }),
    );
    expect(screen.getByRole("alert")).toHaveTextContent(
      "The provider did not complete the sign-in.",
    );
    failed.unmount();

    for (const searchParams of [
      Promise.resolve({}),
      Promise.resolve({ error: "toString" }),
      Promise.resolve({ error: ["oauth_failed", "oauth_failed"] }),
    ]) {
      const page = await renderServerComponent(LoginPage({ searchParams }));
      expect(
        screen.getByRole("button", { name: "Sign in with Apple" }),
      ).toBeInTheDocument();
      expect(screen.queryByRole("status")).not.toBeInTheDocument();
      expect(screen.queryByRole("alert")).not.toBeInTheDocument();
      page.unmount();
    }
  });
});
