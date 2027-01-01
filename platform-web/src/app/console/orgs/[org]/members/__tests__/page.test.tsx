import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import MembersPage from "@/app/console/orgs/[org]/members/page";
import { UndoToasts } from "@/app/console/_components/undo-toast";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { renderServerComponent } from "@/testing/render";
import {
  API_URL,
  aliceMembership,
  answerPermissionChecks,
} from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

const route = vi.hoisted(() => ({ push: vi.fn() }));

vi.mock("next/navigation", () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/members",
  useSearchParams: () => new URLSearchParams(window.location.search),
  useRouter: () => ({ push: route.push, refresh: () => {} }),
}));

vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

// cmdk-free, but Radix Select measures with ResizeObserver.
vi.stubGlobal(
  "ResizeObserver",
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
);

const ALICE = aliceMembership.userGrn;
const BOB = "grn:root/iam/user/bob";

/** The undo time, short enough for a test to wait it out. */
const UNDO = 150;

function Shell({ children }: { children: React.ReactNode }) {
  return (
    <TooltipProvider>
      <UndoToasts delay={UNDO}>{children}</UndoToasts>
    </TooltipProvider>
  );
}

function renderPeople(query: Record<string, string> = {}) {
  window.history.replaceState(null, "", `?${new URLSearchParams(query)}`);
  return renderServerComponent(
    MembersPage({
      params: Promise.resolve({ org: "acme" }),
      searchParams: Promise.resolve(query),
    }),
    { wrapper: Shell },
  );
}

function refuse(path: string) {
  return http.get(`${API_URL}/v1/orgs/acme/${path}`, () =>
    problem(403, "permission_denied", "no"),
  );
}

/** The names of the members listed, in order. */
function names(): string[] {
  const list = screen.getByRole("table", { name: "Members" });
  return [...list.querySelectorAll("[data-name]")].map(
    (name) => name.textContent ?? "",
  );
}

/** The row that says `text`. */
function rowOf(text: string) {
  const row = screen.getByText(text).closest<HTMLElement>("tr");
  if (!row) throw new Error(`no row says ${text}`);
  return row;
}

const withBob = (bob: Record<string, unknown> = {}) =>
  http.get(`${API_URL}/v1/orgs/acme/members`, () =>
    HttpResponse.json([
      aliceMembership,
      {
        userGrn: BOB,
        nickname: "Bob",
        role: "member",
        since: "2026-01-03T03:04:05Z",
        ...bob,
      },
    ]),
  );

describe("members", () => {
  it("lists the organization's members alone, with their page behind the row's menu (ADR-0116)", async () => {
    const user = userEvent.setup();
    await renderPeople();

    // The organization also holds agents; they are Teams' to list.
    expect(names()).toEqual(["Alice"]);
    await user.click(screen.getByRole("button", { name: "Menu of Alice" }));
    await user.click(await screen.findByRole("menuitem", { name: "Open" }));
    expect(route.push).toHaveBeenCalledWith("/console/orgs/acme/people/alice");
  });

  it("offers to mail everyone only where there is someone else", async () => {
    await renderPeople();

    expect(
      screen.queryByRole("button", { name: "More for members" }),
    ).toBeNull();
  });

  it("opens the mail to everyone from the members' menu", async () => {
    server.use(withBob());
    const user = userEvent.setup();
    await renderPeople();

    await user.click(screen.getByRole("button", { name: "More for members" }));
    await user.click(
      await screen.findByRole("menuitem", { name: "Mail everyone" }),
    );

    expect(
      screen.getByRole("alertdialog", { name: "Mail everyone" }),
    ).toBeInTheDocument();
  });

  it("says a refused list of people, never an empty one", async () => {
    server.use(refuse("members"));

    await renderPeople();

    expect(
      screen.getByText("You can't view this organization's members"),
    ).toBeInTheDocument();
    expect(screen.queryByRole("group")).not.toBeInTheDocument();
  });

  it("says where a team filter could not be read, and lists everyone", async () => {
    server.use(refuse("groups/eng/members"));

    await renderPeople({ team: "eng" });

    expect(
      screen.getByText("Some teams could not be read."),
    ).toBeInTheDocument();
    expect(names()).toEqual(["Alice"]);
  });

  it("keeps adding on the page, inactive with its reason, where the server denies both kinds", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:org.invitation-manage" || action === "iam:bot.create"
          ? "deny"
          : "allow",
      ),
    );

    await renderPeople();

    const add = screen.getByRole("button", { name: "Add member" });
    expect(add).toHaveAttribute("aria-disabled", "true");
    expect(add).toHaveAccessibleDescription(
      "No policy lets you invite members.",
    );
  });

  it("links to the add member page where the server allows it", async () => {
    // The control for the case above.
    await renderPeople();

    expect(screen.getByRole("link", { name: "Add member" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/members/add",
    );
  });

  it("opens on the bot's side for one who may make a bot and not invite", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:org.invitation-manage" ? "deny" : "allow",
      ),
    );

    await renderPeople();

    expect(screen.getByRole("link", { name: "Add member" })).toHaveAttribute(
      "href",
      "/console/orgs/acme/members/add?kind=bot",
    );
  });

  it("sends an address asking to invite on to the add member page", async () => {
    await expect(renderPeople({ invite: "" })).rejects.toThrow(
      "NEXT_REDIRECT:/console/orgs/acme/members/add",
    );
  });

  it("says who is suspended and offers Resume", async () => {
    server.use(withBob({ suspendedAt: "2026-02-03T03:04:05Z" }));
    const user = userEvent.setup();

    await renderPeople();

    expect(rowOf("Bob")).toHaveTextContent("Suspended");
    expect(rowOf("Alice")).not.toHaveTextContent("Suspended");
    await user.click(screen.getByRole("button", { name: "Menu of Bob" }));
    expect(
      await screen.findByRole("menuitem", { name: "Resume" }),
    ).toBeVisible();
  });

  it("looks a member up by name", async () => {
    server.use(withBob());
    const user = userEvent.setup();
    await renderPeople();

    await user.type(
      screen.getByRole("searchbox", { name: "Find members" }),
      "bo",
    );

    expect(names()).toEqual(["Bob"]);
  });

  it("lists those suspended alone where the address asks for them", async () => {
    server.use(withBob({ suspendedAt: "2026-02-03T03:04:05Z" }));

    await renderPeople({ status: "suspended" });

    expect(names()).toEqual(["Bob"]);
  });

  it("shows fifty members a page and steps to the rest", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        HttpResponse.json([
          aliceMembership,
          ...Array.from({ length: 50 }, (_, n) => ({
            userGrn: `grn:root/iam/user/u${n}`,
            nickname: `User ${n}`,
            role: "member",
            since: "2026-01-03T03:04:05Z",
          })),
        ]),
      ),
    );
    const user = userEvent.setup();
    await renderPeople();
    expect(names()).toHaveLength(50);

    await user.click(screen.getByRole("button", { name: "Next page" }));

    expect(names()).toHaveLength(1);
    expect(screen.getByText("51–51 of 51")).toBeInTheDocument();
  });

  describe("pending invitations", () => {
    const ID = "0f8c2a5e-9d1b-4c3a-8e7f-6a5b4c3d2e1f";
    const pendingOne = (createdByGrn: string) =>
      http.get(`${API_URL}/v1/orgs/acme/invitations`, () =>
        HttpResponse.json({
          invitations: [
            {
              id: ID,
              role: "admin",
              createdByGrn,
              createdAt: "2026-01-02T03:04:05Z",
              expiresAt: "2026-01-09T03:04:05Z",
              emailed: false,
            },
          ],
          mails: false,
        }),
      );

    const TITLE = "Admin";
    const cancel = async (user: ReturnType<typeof userEvent.setup>) =>
      user.click(
        screen.getByRole("button", { name: /^Cancel the invitation sent/ }),
      );

    it("names who sent each one and sends the cancel only once the undo time has passed (ADR-0136)", async () => {
      const revoked: string[] = [];
      server.use(
        pendingOne(ALICE),
        http.delete(
          `${API_URL}/v1/orgs/acme/invitations/:invitation`,
          ({ params }) => {
            revoked.push(String(params.invitation));
            return new HttpResponse(null, { status: 204 });
          },
        ),
      );
      const user = userEvent.setup();

      await renderPeople({ tab: "invitations" });

      expect(rowOf(TITLE)).toHaveTextContent("Alice");
      await cancel(user);

      // No dialog asks first; the row is gone and the toast offers Undo.
      expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
      expect(screen.queryByText(TITLE)).not.toBeInTheDocument();
      expect(screen.getByRole("status")).toHaveTextContent(
        "The invitation will be cancelled.",
      );
      expect(revoked).toEqual([]);

      await new Promise((r) => setTimeout(r, UNDO * 2));
      await waitFor(() => expect(revoked).toEqual([ID]));
      await waitFor(() =>
        expect(screen.getByRole("status")).toHaveTextContent(
          "The invitation was cancelled.",
        ),
      );
    });

    it("brings the invitation back and sends nothing when the cancel is undone", async () => {
      const revoked: string[] = [];
      server.use(
        pendingOne(ALICE),
        http.delete(
          `${API_URL}/v1/orgs/acme/invitations/:invitation`,
          ({ params }) => {
            revoked.push(String(params.invitation));
            return new HttpResponse(null, { status: 204 });
          },
        ),
      );
      const user = userEvent.setup();
      await renderPeople({ tab: "invitations" });
      await cancel(user);

      await user.click(screen.getByRole("button", { name: "Undo" }));
      await new Promise((r) => setTimeout(r, UNDO * 3));

      expect(screen.getByText(TITLE)).toBeInTheDocument();
      expect(revoked).toEqual([]);
    });

    it("says an inviter who left is a former member", async () => {
      server.use(pendingOne("grn:root/iam/user/gone"));

      await renderPeople({ tab: "invitations" });

      expect(rowOf(TITLE)).toHaveTextContent("Former member");
    });

    it("says so with none pending", async () => {
      await renderPeople({ tab: "invitations" });

      expect(screen.getByText("No invitation is waiting.")).toBeInTheDocument();
    });

    it("does not read them for a caller the server denies inviting", async () => {
      let read = false;
      server.use(
        answerPermissionChecks((action) =>
          action === "iam:org.invitation-manage" ? "deny" : "allow",
        ),
        http.get(`${API_URL}/v1/orgs/acme/invitations`, () => {
          read = true;
          return HttpResponse.json({ invitations: [], mails: false });
        }),
      );

      await renderPeople();

      expect(read).toBe(false);
      expect(
        screen.queryByRole("link", { name: /^Invitations/ }),
      ).not.toBeInTheDocument();
    });

    it("says a list garam never answered, rather than leaving it out", async () => {
      server.use(
        http.get(`${API_URL}/v1/orgs/acme/invitations`, () =>
          HttpResponse.error(),
        ),
      );

      await renderPeople({ tab: "invitations" });

      expect(screen.getByRole("alert").textContent).toMatch(
        // Presence: the banner's sentence wraps the subject.
        /pending invitations/,
      );
    });

    it("says a refused list, where the check let the read through", async () => {
      server.use(refuse("invitations"));

      await renderPeople({ tab: "invitations" });

      expect(
        screen.getByText(
          "You can't view this organization's pending invitations",
        ),
      ).toBeInTheDocument();
    });
  });

  it("adds a person to a team from their row", async () => {
    const added: string[] = [];
    server.use(
      http.post(
        `${API_URL}/v1/orgs/acme/groups/:group/members`,
        async ({ request, params }) => {
          const { memberGrn } = (await request.json()) as {
            memberGrn: string;
          };
          added.push(`${String(params.group)} ${memberGrn}`);
          return HttpResponse.json({ memberGrn }, { status: 201 });
        },
      ),
    );
    const user = userEvent.setup();
    await renderPeople();

    await user.click(screen.getByRole("button", { name: "Menu of Alice" }));
    await user.click(
      await screen.findByRole("menuitem", { name: "Add to a team…" }),
    );
    const dialog = screen.getByRole("alertdialog", {
      name: "Add Alice to a team?",
    });
    await user.click(within(dialog).getByRole("combobox", { name: "Team" }));
    await user.click(screen.getByRole("option", { name: "Engineering" }));
    await user.click(
      within(dialog).getByRole("button", { name: "Add to team" }),
    );

    await waitFor(() => expect(added).toEqual([`eng ${ALICE}`]));
  });

  it("offers no team the server denies adding to", async () => {
    server.use(
      answerPermissionChecks((action) =>
        action === "iam:group.member-add" ? "deny" : "allow",
      ),
    );
    const user = userEvent.setup();

    await renderPeople();
    await user.click(screen.getByRole("button", { name: "Menu of Alice" }));
    await screen.findByRole("menuitem", { name: "Open" });

    expect(
      screen.queryByRole("menuitem", { name: "Add to a team…" }),
    ).not.toBeInTheDocument();
  });
});
