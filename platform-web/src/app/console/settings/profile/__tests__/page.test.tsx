import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { env } from "@/env";
import ProfilePage from "@/app/console/settings/profile/page";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { renderServerComponent } from "@/testing/render";
import { deleteAccount } from "@/features/auth/actions";
import { API_URL, alice } from "@/testing/mocks/handlers";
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

describe("the devices signed in", () => {
  const devices = () => screen.getByRole("region", { name: "Devices" });

  function revoking() {
    const deleted: string[] = [];
    server.use(
      http.delete(`${API_URL}/v1/me/sessions/:session`, ({ params }) => {
        deleted.push(String(params.session));
        return new HttpResponse(null, { status: 204 });
      }),
    );
    return deleted;
  }

  it("lists browser and terminal sessions, this device first", async () => {
    await renderProfile();

    const rows = within(devices()).getAllByRole("listitem");
    expect(rows[0]).toHaveTextContent("This device");
    expect(rows[1]).toHaveTextContent("Terminal on alice-laptop");
    expect(rows[1]).toHaveTextContent("Signed in ");
    expect(rows[1]).not.toHaveTextContent("This device");
  });

  it("revokes a session by its identifier after a confirmation", async () => {
    const deleted = revoking();
    const user = userEvent.setup();
    await renderProfile();

    await user.click(
      screen.getByRole("button", {
        name: "Sign out: Terminal on alice-laptop",
      }),
    );
    const dialog = screen.getByRole("alertdialog", {
      name: "Sign out of Terminal on alice-laptop?",
    });
    expect(dialog).toHaveTextContent("It stops working from its next request.");
    expect(deleted).toEqual([]);
    await user.click(within(dialog).getByRole("button", { name: "Sign out" }));

    await vi.waitFor(() => expect(deleted).toEqual(["s-cli"]));
  });

  it("warns that signing out this device signs this browser out", async () => {
    const user = userEvent.setup();
    await renderProfile();

    await user.click(screen.getByRole("button", { name: "Sign out: Browser" }));

    expect(
      screen.getByRole("alertdialog", { name: "Sign out of Browser?" }),
    ).toHaveTextContent("This signs you out here.");
  });

  it("signs out every other device and leaves this one", async () => {
    const deleted = revoking();
    const user = userEvent.setup();
    await renderProfile();

    await user.click(
      screen.getByRole("button", { name: "Sign out all other devices" }),
    );
    await user.click(
      within(screen.getByRole("alertdialog")).getByRole("button", {
        name: "Sign out",
      }),
    );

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
    expect(screen.queryByRole("region", { name: "Devices" })).toBeNull();
  });
});

describe("changing the name", () => {
  async function save(name: string) {
    const user = userEvent.setup();
    await renderProfile();
    await user.click(screen.getByRole("button", { name: "Change name" }));
    const field = screen.getByRole("textbox", { name: "Name" });
    await user.clear(field);
    await user.type(field, name);
    await user.click(screen.getByRole("button", { name: "Save" }));
  }

  it("sends the new name", async () => {
    const sent: unknown[] = [];
    server.use(
      http.patch(`${API_URL}/v1/me`, async ({ request }) => {
        sent.push(await request.json());
        return HttpResponse.json({});
      }),
    );

    await save("Ada");

    await vi.waitFor(() => expect(sent).toEqual([{ nickname: "Ada" }]));
  });

  it("says why garam refused it and keeps what was written", async () => {
    server.use(
      http.patch(`${API_URL}/v1/me`, () =>
        problem(400, "invalid_argument", "that name is taken"),
      ),
    );

    await save("Ada");

    expect(await screen.findByRole("alert")).not.toBeEmptyDOMElement();
    expect(screen.getByRole("textbox", { name: "Name" })).toHaveValue("Ada");
  });
});

describe("how the person signs in", () => {
  const ways = (...kinds: string[]) =>
    http.get(`${API_URL}/v1/me/sign-ins`, () =>
      HttpResponse.json({
        ways: kinds.map((kind) => ({
          kind,
          addedAt: "2026-01-02T03:04:05Z",
          current: false,
        })),
      }),
    );
  const block = () => screen.getByRole("region", { name: "Sign-in methods" });
  const SITE = "http://garam.localhost:3001/sign-in-methods";
  const SHOWN = new URLSearchParams({ shown: alice.grn });
  const hrefs = (name: string) =>
    within(block())
      .queryAllByRole("link", { name })
      .map((link) => link.getAttribute("href"));

  it("lists the ways, and one it does not know in general terms", async () => {
    server.use(ways("apple", "email", "passkey"));
    await renderProfile();

    const rows = within(block()).getAllByRole("listitem");
    expect(rows.map((row) => row.querySelector("b")?.textContent)).toEqual([
      "Apple",
      "Email",
      "Another way",
      // The one the server has and the person does not, to connect.
      "Google",
    ]);
    expect(rows[0]).toHaveTextContent("Added ");
    expect(hrefs("Disconnect")).toEqual([
      `${SITE}?remove=apple&${SHOWN}`,
      `${SITE}?remove=email&${SHOWN}`,
      `${SITE}?remove=passkey&${SHOWN}`,
    ]);
  });

  it("says an email way with a password is both", async () => {
    server.use(
      ways("email"),
      http.get(`${API_URL}/v1/me`, () =>
        HttpResponse.json({
          grn: "grn:root/iam/user/local-alice",
          nickname: "alice",
          hasPassword: true,
        }),
      ),
    );
    await renderProfile();

    expect(within(block()).getByText("Email and password")).toBeInTheDocument();
  });

  it("folds disconnecting into a menu beside changing the password", async () => {
    server.use(
      ways("apple", "email"),
      http.get(`${API_URL}/v1/me`, () =>
        HttpResponse.json({
          grn: "grn:root/iam/user/local-alice",
          nickname: "alice",
          hasPassword: true,
        }),
      ),
    );
    await renderProfile();

    // The line's own link is left out on a phone, where the menu holds it.
    const line = within(block()).getByText("Email and password").closest("li")!;
    expect(within(line).getByRole("link", { name: "Disconnect" })).toHaveClass(
      "max-md:hidden",
    );
    // A way with one button keeps it on the line.
    expect(
      within(block()).getAllByRole("button", { name: "More" }),
    ).toHaveLength(1);

    await userEvent.click(within(line).getByRole("button", { name: "More" }));
    expect(
      screen.getByRole("menuitem", { name: "Disconnect" }),
    ).toHaveAttribute("href", expect.stringContaining("?remove=email"));
  });

  it("offers to disconnect nothing where there is one way", async () => {
    await renderProfile();

    expect(hrefs("Disconnect")).toEqual([]);
  });

  it("offers to connect what the server has and the person does not", async () => {
    server.use(
      ways("apple"),
      http.get(`${API_URL}/v1/auth/providers`, () =>
        HttpResponse.json(["google", "apple"]),
      ),
    );
    await renderProfile();

    expect(hrefs("Connect")).toEqual([`${SITE}?add=google&${SHOWN}`]);
  });

  it("leaves them out where garam does not tell them, and keeps the rest", async () => {
    server.use(
      http.get(`${API_URL}/v1/me/sign-ins`, () =>
        problem(404, "not_found", "no such route"),
      ),
    );
    await renderProfile();

    expect(
      screen.queryByRole("region", { name: "Sign-in methods" }),
    ).toBeNull();
    expect(screen.getByRole("region", { name: "Devices" })).toBeInTheDocument();
  });
});

describe("changing the password", () => {
  const email = http.get(`${API_URL}/v1/me/sign-ins`, () =>
    HttpResponse.json({
      ways: [{ kind: "email", addedAt: "2026-01-02T03:04:05Z", current: true }],
    }),
  );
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
    server.use(email);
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
    await user.click(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "Change password",
      }),
    );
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
    server.use(me(false), email);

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

  it("says how to end garam's access at Apple where garam cannot", async () => {
    const line =
      "Remove garam under “Sign in with Apple” in your Apple Account settings.";
    signedIn(1, { appleByHand: true });
    const { unmount } = await renderProfile({ delete: "1" });
    expect(screen.getByRole("alertdialog")).toHaveTextContent(line);
    unmount();

    signedIn(1);
    await renderProfile({ delete: "1" });
    expect(screen.getByRole("alertdialog")).not.toHaveTextContent(line);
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
    const posted = new FormData();
    posted.set("shown", alice.grn);
    return {
      done: deleteAccount({ status: "idle" }, posted),
      asked: () => asked,
    };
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

describe("the organizations", () => {
  const listed = () => screen.getByRole("region", { name: "Organizations" });

  function orgs() {
    server.use(
      http.get(`${API_URL}/v1/orgs`, () =>
        HttpResponse.json({
          organizations: (["owner", "member"] as const).map((role) => ({
            grn: `grn:root/iam/org/${role}-co`,
            name: `${role}-co`,
            role,
            createdAt: "2026-01-01T00:00:00Z",
          })),
        }),
      ),
    );
  }

  it("says each role and offers leaving where the person owns none", async () => {
    orgs();
    await renderProfile();

    expect(listed()).toHaveTextContent("Owner");
    expect(listed()).toHaveTextContent("Member");
    expect(
      within(listed()).queryByRole("button", { name: "Leave owner-co" }),
    ).toBeNull();
    expect(
      within(listed()).getByRole("button", { name: "Leave member-co" }),
    ).toBeInTheDocument();
  });

  it("leaves after a confirmation, and says why it could not", async () => {
    orgs();
    const left: string[] = [];
    server.use(
      http.post(`${API_URL}/v1/orgs/:org/leave`, ({ params }) => {
        left.push(String(params.org));
        return problem(409, "conflict", "last owner");
      }),
    );
    const user = userEvent.setup();
    await renderProfile();
    const leave = () =>
      within(listed()).getByRole("button", { name: "Leave member-co" });

    await user.click(leave());
    expect(left).toEqual([]);
    await user.click(leave());

    await vi.waitFor(() => expect(left).toEqual(["member-co"]));
    expect(
      await within(listed()).findByRole("alert"),
    ).not.toBeEmptyDOMElement();
  });
});
