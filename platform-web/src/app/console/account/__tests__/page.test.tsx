import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { env } from "@/env";
import AccountPage from "@/app/console/account/page";
import { changePassword, deleteAccount } from "@/features/auth/actions";
import { accountPath, appAccountOf } from "@/lib/account-path";
import { API_URL, alice } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { renderServerComponent } from "@/testing/render";
import { server } from "@/testing/setup";
import { TooltipProvider } from "@garam/design/ui/tooltip";

vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => ({ push: () => {}, refresh: () => {} }),
  usePathname: () => "/console/account",
  useSearchParams: () => new URLSearchParams(),
}));

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const BOB = "grn:root/iam/user/bob";
const OTHER = "This browser is signed in to a different account than the app.";

/** The sign-in that comes back to the account screen as `next`. */
const signInTo = (next: string) =>
  `/auth/sign-in?${new URLSearchParams({ next, again: "1" })}`;

function renderAccount(query: Record<string, string | string[]> = {}) {
  return renderServerComponent(
    AccountPage({ searchParams: Promise.resolve(query) }),
    { wrapper: TooltipProvider },
  );
}

beforeEach(() => {
  env.GARAM_ACCOUNT_DELETION = true;
  server.use(
    http.get(`${API_URL}/v1/me`, () =>
      HttpResponse.json({ ...alice, hasPassword: true }),
    ),
    http.get(`${API_URL}/v1/me/sign-ins`, () =>
      HttpResponse.json({
        ways: ["email", "apple"].map((kind) => ({
          kind,
          addedAt: "2026-01-02T03:04:05Z",
          current: kind === "email",
        })),
      }),
    ),
    // Signed in a minute ago, so the dialog may open.
    http.get(`${API_URL}/v1/me/sessions`, () =>
      HttpResponse.json([
        {
          id: "s-browser",
          kind: "browser",
          createdAt: new Date(Date.now() - 60_000).toISOString(),
          expiresAt: "2099-01-01T00:00:00Z",
          current: true,
        },
      ]),
    ),
    http.get(`${API_URL}/v1/me/deletion`, () =>
      HttpResponse.json({
        nickname: "Alice",
        handOver: [],
        connections: 0,
        appleByHand: false,
      }),
    ),
  );
});

afterEach(() => {
  env.GARAM_ACCOUNT_DELETION = false;
});

/** Everything that changes the account is there to press. */
function expectOpen() {
  expect(screen.queryByText(OTHER)).toBeNull();
  expect(screen.getByRole("button", { name: "Change password" })).toBeEnabled();
  expect(screen.getByRole("link", { name: "Connect" })).toBeInTheDocument();
  expect(
    screen.getAllByRole("link", { name: "Disconnect" }).length,
  ).toBeGreaterThan(0);
}

describe("the account screen", () => {
  it("holds the ways to sign in, the password and deleting", async () => {
    await renderAccount();

    expect(
      screen.getByRole("heading", { level: 1, name: "My account" }),
    ).toBeInTheDocument();
    expectOpen();
    expect(
      screen.getByRole("link", { name: "Delete account" }),
    ).toHaveAttribute("href", signInTo("/console/account?delete=1"));
    expect(screen.queryByRole("region", { name: "Devices" })).toBeNull();
  });

  it("changes nothing for the app's own account", async () => {
    await renderAccount({ account: alice.grn });

    expectOpen();
    expect(
      screen.getByRole("link", { name: "Delete account" }),
    ).toHaveAttribute(
      "href",
      signInTo(
        `/console/account?${new URLSearchParams({ delete: "1", account: alice.grn })}`,
      ),
    );
  });

  it("holds every change where the browser is signed in as another", async () => {
    await renderAccount({ account: BOB, delete: "1" });

    const banner = screen.getByRole("alert");
    expect(banner).toHaveTextContent(OTHER);
    expect(banner).toHaveTextContent("Signed in as Alice");
    expect(
      within(banner).getByRole("link", {
        name: "Sign in with another account",
      }),
    ).toHaveAttribute(
      "href",
      signInTo(`/console/account?${new URLSearchParams({ account: BOB })}`),
    );
    for (const name of ["Change password", "Connect", "Delete account"]) {
      expect(screen.getByRole("button", { name })).toBeDisabled();
    }
    for (const button of screen.getAllByRole("button", {
      name: "Disconnect",
    })) {
      expect(button).toBeDisabled();
    }
    for (const name of ["Connect", "Disconnect", "Delete account"]) {
      expect(screen.queryByRole("link", { name })).toBeNull();
    }
    expect(screen.queryByRole("alertdialog")).toBeNull();
    // The app's value is not written on the screen.
    expect(document.body).not.toHaveTextContent("bob");
  });

  it.each([
    ["no user's GRN", "grn:root/iam/org/acme"],
    ["a bare name", "bob"],
    ["given twice", [BOB, BOB]],
  ])("takes a value that is %s as none", async (_, account) => {
    await renderAccount({ account });

    expectOpen();
    expect(
      screen.getByRole("link", { name: "Delete account" }),
    ).toHaveAttribute("href", signInTo("/console/account?delete=1"));
  });

  it("posts the accounts drawn for and named by the app with the deletion", async () => {
    await renderAccount({ account: alice.grn, delete: "1" });

    const form = screen.getByRole("alertdialog").querySelector("form");
    expect(Object.fromEntries(new FormData(form ?? undefined))).toEqual({
      screen: "account",
      account: alice.grn,
      shown: alice.grn,
    });
  });

  it("sends the site's page the accounts it is drawn for and named", async () => {
    await renderAccount({ account: alice.grn });

    const query = (change: object) =>
      new URLSearchParams({
        ...change,
        shown: alice.grn,
        account: alice.grn,
      });
    expect(screen.getByRole("link", { name: "Connect" })).toHaveAttribute(
      "href",
      expect.stringContaining(`?${query({ add: "google" })}`),
    );
    expect(
      screen.getAllByRole("link", { name: "Disconnect" })[0],
    ).toHaveAttribute(
      "href",
      expect.stringContaining(`?${query({ remove: "email" })}`),
    );
  });

  it.each([
    ["sign-ins", "/v1/me/sign-ins", "Sign-in methods"],
    ["sessions", "/v1/me/sessions", "sessions"],
  ])("says that the %s could not be read", async (_, path, subject) => {
    server.use(http.get(`${API_URL}${path}`, () => HttpResponse.error()));
    await renderAccount();

    expect(screen.getByRole("alert")).toHaveTextContent(subject);
  });

  it("offers nothing to press where the person could not be read", async () => {
    server.use(http.get(`${API_URL}/v1/me`, () => HttpResponse.error()));
    await renderAccount();

    expect(
      screen.getByRole("heading", { level: 1, name: "My account" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button")).toBeNull();
    expect(screen.queryByRole("link")).toBeNull();
  });

  it("keeps the app's account when the dialog is closed", async () => {
    const address = `/console/account?${new URLSearchParams({ account: alice.grn })}`;
    window.history.replaceState(null, "", `${address}&delete=1`);
    const user = userEvent.setup();
    await renderAccount({ account: alice.grn, delete: "1" });

    await user.click(
      within(screen.getByRole("alertdialog")).getByRole("button", {
        name: "Cancel",
      }),
    );

    expect(window.location.search).toBe(
      `?${new URLSearchParams({ account: alice.grn })}`,
    );
  });
});

describe("an old sign-in asking from the account screen", () => {
  async function ask(fields: Record<string, string>) {
    server.use(
      http.put(`${API_URL}/v1/me/deletion`, () =>
        problem(403, "permission_denied", "old", { reason: "sign_in_again" }),
      ),
    );
    const posted = new FormData();
    for (const [name, value] of Object.entries(fields)) {
      posted.set(name, value);
    }
    return deleteAccount({ status: "idle" }, posted);
  }

  it("returns to that screen, with the app's account", async () => {
    await expect(
      ask({ screen: "account", account: alice.grn, shown: alice.grn }),
    ).rejects.toThrow(
      `NEXT_REDIRECT:${signInTo(accountPath(alice.grn, { deleting: true }))}`,
    );
  });

  it("carries no value that is not a user's GRN", async () => {
    await expect(
      ask({
        screen: "account",
        account: "//elsewhere.example",
        shown: alice.grn,
      }),
    ).rejects.toThrow(`NEXT_REDIRECT:${signInTo("/console/account?delete=1")}`);
    expect(appAccountOf("//elsewhere.example")).toBeNull();
  });
});

describe("a tab left on another account", () => {
  const CHANGED =
    "This browser’s sign-in changed, so nothing was done. Reload the page.";
  let written = 0;

  beforeEach(() => {
    written = 0;
    const write = () => {
      written += 1;
      return new HttpResponse(null, { status: 204 });
    };
    server.use(
      http.put(`${API_URL}/v1/me/deletion`, write),
      http.put(`${API_URL}/v1/me/password`, write),
    );
  });

  const posted = (fields: Record<string, string>) => {
    const form = new FormData();
    for (const [name, value] of Object.entries(fields)) form.set(name, value);
    return form;
  };
  const passwords = {
    currentPassword: "old-password-of-fifteen",
    newPassword: "new-password-of-fifteen",
  };

  it.each([
    ["drawn for another account", { shown: BOB }],
    ["that names no account", {}],
  ])("changes nothing from a form %s", async (_, fields) => {
    const refused = { status: "error", message: CHANGED };

    await expect(
      deleteAccount({ status: "idle" }, posted(fields)),
    ).resolves.toEqual(refused);
    await expect(
      changePassword({ status: "idle" }, posted({ ...passwords, ...fields })),
    ).resolves.toEqual(refused);
    expect(written).toBe(0);
  });

  it("changes nothing where the session cannot be read", async () => {
    server.use(http.get(`${API_URL}/v1/me`, () => HttpResponse.error()));

    await expect(
      deleteAccount({ status: "idle" }, posted({ shown: alice.grn })),
    ).resolves.toMatchObject({ status: "error" });
    expect(written).toBe(0);
  });
});
