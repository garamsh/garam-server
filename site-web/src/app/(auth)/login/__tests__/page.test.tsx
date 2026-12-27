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
import { requestHeaders, server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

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

describe("login page", () => {
  it("says nothing of agreeing, which making an account does", async () => {
    server.use(...signedOutWith(["google", "email"]));
    await renderServerComponent(LoginPage(NO_PARAMS));

    expect(screen.getByRole("button", { name: /Google/u })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Terms of Service" })).toBeNull();
  });

  it("says why a sign-in refused for how often it was started did not start", async () => {
    server.use(...signedOutWith(["google"]));
    await renderServerComponent(
      LoginPage({
        searchParams: Promise.resolve({ error: "too_many_sign_ins" }),
      }),
    );
    expect(
      screen.getByText(/Too many sign-ins were started from your network/),
    ).toBeInTheDocument();
  });

  /** An account being deleted, due at `dueAt`, `acme` its alone. */
  function closing(dueAt?: string) {
    return [
      http.get(`${API_URL}/v1/me`, () =>
        problem(403, "permission_denied", "closing", {
          reason: "account_closing",
        }),
      ),
      http.get(`${API_URL}/v1/me/deletion`, () =>
        HttpResponse.json({
          nickname: "Ada",
          dueAt,
          handOver: [{ slug: "acme", name: "Acme" }],
          connections: 0,
        }),
      ),
    ];
  }

  it("shows an account being deleted its date and no way in, and what holds it up once past", async () => {
    server.use(...closing(new Date(Date.now() + 86_400_000).toISOString()));
    const before = await renderServerComponent(LoginPage(NO_PARAMS));
    expect(
      screen.getByRole("heading", { name: /^This account will be erased on/ }),
    ).toBeInTheDocument();
    expect(screen.queryByText("Acme")).toBeNull();
    expect(screen.queryByRole("button", { name: /Sign in/ })).toBeNull();
    before.unmount();

    server.use(...closing("2020-01-02T12:00:00Z"));
    await renderServerComponent(LoginPage(NO_PARAMS));
    expect(
      screen.getByRole("heading", { name: "Not erased yet because of:" }),
    ).toBeInTheDocument();
    expect(screen.getByText("Acme")).toBeInTheDocument();
  });

  it("sends on somebody whose account was kept meanwhile", async () => {
    server.use(...closing());

    await expect(LoginPage(NO_PARAMS)).rejects.toThrow(
      "NEXT_REDIRECT:/console",
    );
  });

  it("asks somebody signed in to sign in again where the issuer asked", async () => {
    const { authorize } = continuing();
    await expect(
      LoginPage({ searchParams: Promise.resolve({ continue: authorize }) }),
    ).rejects.toThrow(`NEXT_REDIRECT:${authorize}`);

    await renderServerComponent(
      LoginPage({
        searchParams: Promise.resolve({ continue: authorize, again: "1" }),
      }),
    );
    expect(
      screen.getByRole("button", { name: "Sign in with Google" }),
    ).toBeInTheDocument();
  });

  it("says a provider's account is being deleted", async () => {
    server.use(...signedOutWith(["google"]));

    await renderServerComponent(
      LoginPage({
        searchParams: Promise.resolve({ error: "account_erasing" }),
      }),
    );

    expect(screen.getByRole("alert")).toHaveTextContent(
      "This account is being deleted.",
    );
  });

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
    ).toHaveAttribute("action", "/api/v1/auth/login/google");
    // The brand above the card leads home; the card does not again.
    expect(
      screen.queryByRole("link", { name: "Back to the home page" }),
    ).toBeNull();
  });

  it("is in Korean for a browser that asks for Korean", async () => {
    server.use(...signedOutWith(["google"]));
    requestHeaders.set("accept-language", "ko-KR,ko;q=0.9,en;q=0.8");

    await renderServerComponent(LoginPage(NO_PARAMS));

    expect(
      screen.getByRole("heading", { name: "garam에 로그인" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "Google 계정으로 로그인" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: "비밀번호로 로그인" }),
    ).toBeInTheDocument();
  });

  it("names an invited member's role as the console does, in Korean", async () => {
    server.use(
      ...signedOutWith([]),
      http.get(`${API_URL}/v1/invitations/secret-token`, () =>
        HttpResponse.json({ ...acmeInvitation, role: "member" }),
      ),
    );
    requestHeaders.set("accept-language", "ko");

    await renderServerComponent(LoginPage(invitedTo("secret-token")));

    expect(screen.getByText("참여 역할: 구성원")).toBeInTheDocument();
  });

  // #2460 §9: where the backend registers a provider, its buttons are
  // the way in, and the password form is the fallback for a deployment
  // that registers none. Each half is the other's control. The way to
  // register is offered in both, since anyone may create a password
  // account (ADR-0353).
  it("offers the provider buttons where one is registered and the password form where none is, and the way to register in both", async () => {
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
      screen.getByRole("link", { name: "Create an account" }),
    ).toHaveAttribute("href", "/register");
    expect(screen.queryByText("or")).not.toBeInTheDocument();
    registered.unmount();

    server.use(...signedOutWith([]));
    await renderServerComponent(LoginPage(NO_PARAMS));
    expect(screen.getByLabelText("Email or username")).toBeInTheDocument();
    expect(screen.getByLabelText("Password")).toHaveAttribute(
      "type",
      "password",
    );
    expect(screen.getByRole("button", { name: "Sign in" })).toBeInTheDocument();
    expect(
      screen.getByRole("link", { name: "Create an account" }),
    ).toHaveAttribute("href", "/register");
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
      "/api/v1/auth/login/apple",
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
      http.get(`${API_URL}/v1/auth/providers`, () => HttpResponse.error()),
    );
    await renderServerComponent(LoginPage(NO_PARAMS));
    expect(
      screen.queryByRole("button", { name: "Sign in with Google" }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Sign in" })).toBeInTheDocument();
  });

  it("says the API is unreachable instead of failing", async () => {
    server.use(http.get(`${API_URL}/v1/me`, () => HttpResponse.error()));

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
      http.get(`${API_URL}/v1/me`, () =>
        problem(503, "unavailable", "internal error"),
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
      "NEXT_REDIRECT:/console",
    );
  });

  it("sends an already signed-in visitor on to where they were going", async () => {
    await expect(
      renderServerComponent(LoginPage(invitedTo("secret-token"))),
    ).rejects.toThrow("NEXT_REDIRECT:/console/invitations/secret-token");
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
    ).rejects.toThrow(/^NEXT_REDIRECT:\/console$/);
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
    expect(
      screen.getByRole("link", { name: "Create an account" }),
    ).toHaveAttribute(
      "href",
      "/register?next=%2Fconsole%2Finvitations%2Fsecret-token",
    );
  });

  it("says an invitation can no longer be used, and still offers to sign in", async () => {
    server.use(
      ...signedOutWith([]),
      http.get(`${API_URL}/v1/invitations/secret-token`, () =>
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

  it("sends an already signed-in visitor on to the authorization request it continues", async () => {
    const { authorize, props } = continuing("/console/orgs");

    await expect(renderServerComponent(LoginPage(props))).rejects.toThrow(
      `NEXT_REDIRECT:${authorize}`,
    );
  });

  // The control is the authorization request above: only a continue
  // that is not one is dropped.
  it.each([
    ["another endpoint of the issuer", "/api/oauth/token?client_id=console"],
    ["another origin", "https://evil.example/api/oauth/authorize?x=1"],
    ["a protocol-relative address", "//evil.example/api/oauth/authorize?x=1"],
    ["a dot segment", "/api/oauth/authorize/../token?x=1"],
  ])("drops a continue to %s", async (_, value) => {
    await expect(
      renderServerComponent(
        LoginPage({ searchParams: Promise.resolve({ continue: value }) }),
      ),
    ).rejects.toThrow(/^NEXT_REDIRECT:\/console$/);
  });

  it("names the invitation the authorization request carries, lands on the request, and carries it to register", async () => {
    server.use(...signedOutWith([]));
    const { authorize, props } = continuing(
      "/console/invitations/secret-token",
    );

    const { container } = await renderServerComponent(LoginPage(props));

    expect(
      screen.getByRole("heading", { name: "Sign in to join Acme" }),
    ).toBeInTheDocument();
    expect(
      container.querySelector('input[type="hidden"][name="next"]'),
    ).toHaveValue(authorize);
    expect(
      screen.getByRole("link", { name: "Create an account" }),
    ).toHaveAttribute(
      "href",
      `/register?${new URLSearchParams({ continue: authorize })}`,
    );
  });

  it.each([
    ["another origin", "https://evil.example/console/invitations/secret-token"],
    ["a path outside the console", "/api/oauth/authorize?next=x"],
    ["a dot segment", "/console/invitations/%2e%2e"],
  ])(
    "reads no invitation from a next inside the request that is %s, and still lands on the request",
    async (_, next) => {
      const read: string[] = [];
      server.use(
        ...signedOutWith([]),
        http.get(`${API_URL}/v1/*`, ({ request }) => {
          read.push(new URL(request.url).pathname);
        }),
      );
      const { authorize, props } = continuing(next);

      const { container } = await renderServerComponent(LoginPage(props));

      expect(
        screen.getByRole("heading", { name: "Sign in to garam" }),
      ).toBeInTheDocument();
      expect(
        container.querySelector('input[type="hidden"][name="next"]'),
      ).toHaveValue(authorize);
      expect(read.filter((path) => !path.startsWith("/v1/auth/"))).toEqual([]);
    },
  );

  it("hands the Google sign-in the invitation it was reached for, in the form body", async () => {
    server.use(...signedOutWith(["google"]));

    await renderServerComponent(LoginPage(invitedTo("secret-token")));

    const form = screen
      .getByRole("button", { name: "Sign in with Google" })
      .closest("form");
    expect(form).toHaveAttribute("action", "/api/v1/auth/login/google");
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
