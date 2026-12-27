import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { env } from "@/env";
import ProfilePage from "@/app/console/settings/profile/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { renderServerComponent } from "@/testing/render";
import { deleteAccount } from "@/features/auth/actions";
import { API_URL } from "@/testing/mocks/handlers";
import { problem } from "@/testing/mocks/problem";
import { server } from "@/testing/setup";
import type { components } from "@garam/platform-sdk-ts/api";

vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  useRouter: () => ({ push: () => {}, refresh: () => {} }),
  usePathname: () => "/console/settings/profile",
  useSearchParams: () => new URLSearchParams(),
}));

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

function renderProfile(query: Record<string, string> = {}) {
  return renderServerComponent(
    ProfilePage({ searchParams: Promise.resolve(query) }),
    { wrapper: TooltipProvider },
  );
}

describe("the profile screen", () => {
  it("says this device first and folds the others behind their number", async () => {
    const user = userEvent.setup();
    await renderProfile();

    const devices = screen.getByRole("group", { name: "Devices" });
    expect(devices).toHaveTextContent("This device");
    expect(screen.queryByText("CLI on alice-laptop")).toBeNull();
    const fold = within(devices).getByRole("button", { name: /Other devices/ });
    expect(fold).toHaveTextContent("1");

    await user.click(fold);

    const rows = within(
      screen.getByRole("list", { name: "Other devices" }),
    ).getAllByRole("listitem");
    expect(rows).toHaveLength(1);
    expect(rows[0]).toHaveTextContent("CLI on alice-laptop");
    expect(rows[0]).toHaveTextContent("Signed in");
    // When it ends is not said.
    expect(devices).not.toHaveTextContent("Expires");
  });

  it("names this browser only where it is one it knows", async () => {
    const agent = vi.spyOn(window.navigator, "userAgent", "get");
    agent.mockReturnValue(
      "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36",
    );
    const page = await renderProfile();
    expect(screen.getByText("Chrome on Linux")).toBeInTheDocument();
    page.unmount();

    agent.mockReturnValue("curl/8.0");
    await renderProfile();
    expect(screen.queryByText(/ on Linux/)).toBeNull();
    agent.mockRestore();
  });

  it("revokes another device by its identifier after a confirmation", async () => {
    const deleted: string[] = [];
    server.use(
      http.delete(`${API_URL}/v1/me/sessions/:session`, ({ params }) => {
        deleted.push(String(params.session));
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();
    await renderProfile();

    await user.click(screen.getByRole("button", { name: /Other devices/ }));
    await user.click(
      screen.getByRole("button", { name: "Sign out CLI on alice-laptop" }),
    );
    const dialog = screen.getByRole("alertdialog", {
      name: "Sign out CLI on alice-laptop?",
    });
    expect(dialog).toHaveTextContent("It stops working from its next request.");
    expect(deleted).toEqual([]);
    await user.click(within(dialog).getByRole("button", { name: "Sign out" }));

    await vi.waitFor(() => expect(deleted).toEqual(["s-cli"]));
  });

  it("says garam did not answer rather than showing no sessions", async () => {
    server.use(
      http.get(`${API_URL}/v1/me/sessions`, () => HttpResponse.error()),
    );

    await renderProfile();

    expect(
      screen.getByRole("heading", { name: "Cannot reach the API" }),
    ).toBeInTheDocument();
    // Signing this device out needs no list.
    expect(
      screen.getByRole("button", { name: "Sign out of this device" }),
    ).toBeInTheDocument();
  });
});

describe("changing the password", () => {
  const me = (hasPassword: boolean) =>
    http.get(`${API_URL}/v1/me`, () =>
      HttpResponse.json({
        grn: "grn:root/iam/user/local-alice",
        nickname: "alice",
        hasPassword,
      }),
    );

  async function submit() {
    const user = userEvent.setup();
    await renderProfile();
    await user.click(screen.getByRole("button", { name: "Change password" }));
    await user.type(
      screen.getByLabelText("Current password"),
      "correct-horse-battery-staple",
    );
    await user.type(
      screen.getByLabelText("New password"),
      "another-horse-battery-staple",
    );
    await user.click(screen.getByRole("button", { name: "Change password" }));
  }

  it("sends both passwords and says the password changed", async () => {
    const sent: unknown[] = [];
    server.use(
      me(true),
      http.put(`${API_URL}/v1/me/password`, async ({ request }) => {
        sent.push(await request.json());
        return new HttpResponse(null, { status: 204 });
      }),
    );

    await submit();

    expect(await screen.findByRole("status")).toHaveTextContent(
      "Password changed.",
    );
    expect(sent).toEqual([
      {
        currentPassword: "correct-horse-battery-staple",
        newPassword: "another-horse-battery-staple",
      },
    ]);
  });

  it("says the current password is wrong when garam refuses it", async () => {
    server.use(
      me(true),
      http.put(`${API_URL}/v1/me/password`, () =>
        HttpResponse.json(
          {
            type: "about:blank",
            title: "Unauthorized",
            status: 401,
            kind: "unauthenticated",
          },
          { status: 401 },
        ),
      ),
    );

    await submit();

    expect(await screen.findByRole("alert")).toHaveTextContent(
      "The current password is wrong.",
    );
  });

  it("is not offered to an account without a password", async () => {
    server.use(me(false));

    await renderProfile();

    expect(
      screen.queryByRole("button", { name: "Change password" }),
    ).toBeNull();
  });
});

describe("deleting the account", () => {
  beforeEach(() => {
    env.GARAM_ACCOUNT_DELETION = true;
  });
  afterEach(() => {
    env.GARAM_ACCOUNT_DELETION = false;
  });

  const SIGN_IN = `/auth/sign-in?${new URLSearchParams({
    next: "/console/settings/profile?delete=1",
    again: "1",
  })}`;

  /** A sign-in `minutes` old, of a person whose deletion would do `does`. */
  function signedIn(
    minutes: number,
    does: Partial<components["schemas"]["AccountDeletion"]> = {},
  ) {
    server.use(
      http.get(`${API_URL}/v1/me/sessions`, () =>
        HttpResponse.json([
          {
            id: "s-browser",
            kind: "browser",
            createdAt: new Date(Date.now() - minutes * 60_000).toISOString(),
            expiresAt: "2099-01-01T00:00:00Z",
            current: true,
          },
        ]),
      ),
      http.get(`${API_URL}/v1/me/deletion`, () =>
        HttpResponse.json({
          nickname: "Ada",
          handOver: [],
          connections: 0,
          ...does,
        }),
      ),
    );
  }

  it("offers nothing where it is off, and says so to who came for it", async () => {
    env.GARAM_ACCOUNT_DELETION = false;
    signedIn(1);
    const line = "Account deletion is not available yet.";
    const page = await renderProfile();
    expect(screen.queryByRole("link", { name: "Delete account" })).toBeNull();
    expect(screen.queryByText(line)).toBeNull();
    page.unmount();

    await renderProfile({ delete: "1" });
    expect(screen.getByText(line)).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "Delete account" })).toBeNull();
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });

  it("leads to signing in again, and opens nothing by itself", async () => {
    signedIn(1);
    await renderProfile();

    expect(
      screen.getByRole("link", { name: "Delete account" }),
    ).toHaveAttribute("href", SIGN_IN);
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });

  it("opens no dialog for a sign-in older than ten minutes, and one for a new one", async () => {
    signedIn(11);
    const old = await renderProfile({ delete: "1" });
    expect(screen.queryByRole("alertdialog")).toBeNull();
    old.unmount();

    signedIn(9);
    await renderProfile({ delete: "1" });
    expect(
      screen.getByRole("alertdialog", { name: "Delete account" }),
    ).toBeInTheDocument();
  });

  it("opens no dialog, and keeps the page, against an api that deletes no account", async () => {
    signedIn(1);
    server.use(
      http.get(`${API_URL}/v1/me/deletion`, () =>
        HttpResponse.json({ message: "not found" }, { status: 404 }),
      ),
    );
    await renderProfile({ delete: "1" });

    expect(
      screen.getByRole("link", { name: "Delete account" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("alertdialog")).toBeNull();
  });

  it("says what it does, with the focus on Cancel", async () => {
    signedIn(1, { connections: 2 });
    await renderProfile({ delete: "1" });

    const dialog = screen.getByRole("alertdialog");
    expect(
      [...dialog.querySelectorAll("p")].map((line) => line.textContent),
    ).toEqual([
      "Account: Ada",
      "You are signed out everywhere now, and your account is erased for good in 7 days.",
      "To keep the account, sign in again within 7 days and choose “Keep account”.",
      "2 services you connected are disconnected now.",
      "What you wrote for an organization stays without your name. The names and instructions of your bots there stay too.",
      "An owner will be able to see the organization’s pages that only you could.",
      "Bots and documents on your PC stay. Delete them in the app.",
    ]);
    expect(
      within(dialog).getByRole("button", { name: "Cancel" }),
    ).toHaveFocus();
  });

  it("leaves out what is not of somebody with no connection and no organization", async () => {
    signedIn(1);
    server.use(
      http.get(`${API_URL}/v1/orgs`, () =>
        HttpResponse.json({ organizations: [] }),
      ),
    );
    await renderProfile({ delete: "1" });

    const dialog = screen.getByRole("alertdialog");
    expect(dialog).not.toHaveTextContent("disconnected");
    expect(dialog).not.toHaveTextContent("An owner will be able");
  });

  it("shows the one owner of an organization which, and no way to delete", async () => {
    signedIn(1, { handOver: [{ slug: "acme", name: "Acme" }] });
    await renderProfile({ delete: "1" });

    const dialog = screen.getByRole("dialog", { name: "Delete account" });
    expect(dialog).toHaveTextContent("Account: Ada");
    expect(dialog).toHaveTextContent("Hand over or delete these first:");
    expect(
      within(dialog).getByRole("link", { name: "Hand over Acme" }),
    ).toHaveAttribute("href", "/console/orgs/acme/members");
    expect(
      within(dialog).getByRole("link", { name: "Delete Acme" }),
    ).toHaveAttribute("href", "/console/orgs/acme/settings");
    expect(
      within(dialog).queryByRole("button", { name: "Delete account" }),
    ).toBeNull();
  });

  /** What the action does with garam answering the request `answer`. */
  function asking(answer: () => Response) {
    let asked = 0;
    server.use(
      http.put(`${API_URL}/v1/me/deletion`, () => {
        asked += 1;
        return answer();
      }),
    );
    return { done: deleteAccount(), asked: () => asked };
  }

  it("asks garam and lands on the site's sign-in", async () => {
    const { done, asked } = asking(() =>
      HttpResponse.json({ dueAt: "2027-01-02T00:00:00Z" }),
    );
    await expect(done).rejects.toThrow(/NEXT_REDIRECT:.*\/login$/);
    expect(asked()).toBe(1);
  });

  it("sends an old sign-in to sign in again and back to the dialog", async () => {
    await expect(
      asking(() =>
        problem(403, "permission_denied", "old", { reason: "sign_in_again" }),
      ).done,
    ).rejects.toThrow(`NEXT_REDIRECT:${SIGN_IN}`);
  });

  it("deletes nothing for who became an organization's one owner meanwhile", async () => {
    await expect(
      asking(() =>
        problem(409, "failed_precondition", "owner", { reason: "last_owner" }),
      ).done,
    ).resolves.toEqual({ status: "held" });
  });
});
