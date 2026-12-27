import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import PersonPage from "@/app/console/orgs/[org]/people/[person]/page";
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

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("next/navigation", async () => ({
  notFound: () => {
    throw new Error("NEXT_NOT_FOUND");
  },
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
  usePathname: () => "/console/orgs/acme/people/alice",
  useRouter: () => ({ push: () => {}, refresh: () => {} }),
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
}));

/** The undo time, short enough for a test to wait it out. */
const UNDO = 150;

function Shell({ children }: { children: React.ReactNode }) {
  return (
    <TooltipProvider>
      <UndoToasts delay={UNDO}>{children}</UndoToasts>
    </TooltipProvider>
  );
}

function renderPerson(person = "alice") {
  return renderServerComponent(
    PersonPage({ params: Promise.resolve({ org: "acme", person }) }),
    { wrapper: Shell },
  );
}

describe("a person's page", () => {
  it("names the person, offers the identifier to copy, and prints no GRN", async () => {
    const { container } = await renderPerson();

    expect(
      screen.getByRole("heading", { level: 1, name: "Alice" }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("group", { name: "Member identifier" }),
    ).toHaveTextContent("alice");
    expect(container.textContent).not.toContain("grn:");
  });

  it("carries Your access, asked of garam", async () => {
    await renderPerson();

    const panel = screen.getByRole("region", { name: "Your access" });
    expect(panel).toHaveTextContent("Invite a member");
    expect(panel).toHaveTextContent("Your organization role owner");
  });

  it("says on its Access tab where each of the person's roles comes from (ADR-0363)", async () => {
    const user = userEvent.setup();
    await renderPerson();

    await user.click(screen.getByRole("tab", { name: "Access" }));

    // The fixture's one entry: Alice's own membership of Acme.
    expect(screen.getByText("Direct, from the membership")).toBeVisible();
    expect(
      screen.getByRole("heading", { name: "Where each role comes from" }),
    ).toBeVisible();
  });

  it("answers not found for someone the organization does not hold", async () => {
    await expect(renderPerson("nobody")).rejects.toThrow("NEXT_NOT_FOUND");
  });

  it("says a refused list of people rather than not found", async () => {
    server.use(
      http.get(`${API_URL}/v1/orgs/acme/members`, () =>
        problem(403, "permission_denied", "no"),
      ),
    );

    await renderPerson();

    expect(
      screen.getByText("You can't view this organization's members"),
    ).toBeInTheDocument();
  });

  describe("changing who is in the organization", () => {
    const bob = {
      userGrn: "grn:root/iam/user/bob",
      nickname: "Bob",
      role: "member" as const,
      since: "2026-02-03T04:05:06Z",
    };
    const carol = {
      ...bob,
      userGrn: "grn:root/iam/user/carol",
      nickname: "Carol",
      role: "owner" as const,
    };
    const people = () =>
      server.use(
        http.get(`${API_URL}/v1/orgs/acme/members`, () =>
          HttpResponse.json([aliceMembership, bob, carol]),
        ),
      );
    const button = (name: RegExp) => screen.queryByRole("button", { name });

    it("offers an owner every change to another member", async () => {
      people();

      await renderPerson("bob");

      expect(button(/^Make admin$/)).toBeInTheDocument();
      expect(button(/^Make owner$/)).toBeInTheDocument();
      expect(button(/^Transfer ownership$/)).toBeInTheDocument();
      expect(button(/Remove Bob/)).toBeInTheDocument();
      expect(button(/Leave organization/)).not.toBeInTheDocument();
    });

    it("changes a role at once and takes it back with Undo", async () => {
      people();
      const sent: string[] = [];
      server.use(
        http.patch(
          `${API_URL}/v1/orgs/acme/members/:member`,
          async ({ request }) => {
            sent.push(((await request.json()) as { role: string }).role);
            return HttpResponse.json({});
          },
        ),
      );
      const user = userEvent.setup();
      await renderPerson("bob");

      await user.click(screen.getByRole("button", { name: "Make admin" }));
      expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
      await waitFor(() =>
        expect(screen.getByRole("status")).toHaveTextContent(
          "Bob is now admin.",
        ),
      );
      expect(sent).toEqual(["admin"]);

      await user.click(screen.getByRole("button", { name: "Undo" }));
      await waitFor(() => expect(sent).toEqual(["admin", "member"]));
    });

    it("removes a member only after the undo time, and not when it is undone", async () => {
      people();
      let removed = 0;
      server.use(
        http.delete(`${API_URL}/v1/orgs/acme/members/:member`, () => {
          removed += 1;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      const user = userEvent.setup();
      await renderPerson("bob");

      await user.click(screen.getByRole("button", { name: /Remove Bob/ }));
      expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
      expect(screen.getByRole("status")).toHaveTextContent(
        "Bob will be removed.",
      );
      await user.click(screen.getByRole("button", { name: "Undo" }));
      await new Promise((r) => setTimeout(r, UNDO * 3));
      expect(removed).toBe(0);

      await user.click(screen.getByRole("button", { name: /Remove Bob/ }));
      await new Promise((r) => setTimeout(r, UNDO * 2));
      await waitFor(() => expect(removed).toBe(1));
    });

    it("leaves an owner's role and removal to an owner alone", async () => {
      people();
      server.use(
        answerPermissionChecks((action) =>
          action === "iam:org.delete" ? "deny" : "allow",
        ),
      );

      await renderPerson("carol");

      expect(button(/^Make /)).not.toBeInTheDocument();
      expect(button(/Remove Carol/)).not.toBeInTheDocument();
      // The control: the same caller changes a plain member's role.
      await renderPerson("bob");
      expect(button(/^Make admin$/)).toBeInTheDocument();
      expect(button(/^Make owner$/)).not.toBeInTheDocument();
      expect(button(/Remove Bob/)).toBeInTheDocument();
    });

    it("draws nothing of admin for a member who may invite", async () => {
      server.use(
        http.get(`${API_URL}/v1/orgs/acme/members`, () =>
          HttpResponse.json([
            { ...aliceMembership, role: "member" },
            bob,
            { ...carol, role: "admin" },
          ]),
        ),
      );

      await renderPerson("bob");
      // The control: they still change a plain member.
      expect(button(/Remove Bob/)).toBeInTheDocument();
      expect(button(/^Make admin$/)).not.toBeInTheDocument();
      expect(button(/^Make owner$/)).not.toBeInTheDocument();
      cleanup();
      await renderPerson("carol");
      expect(button(/^Make /)).not.toBeInTheDocument();
      expect(button(/Remove Carol/)).not.toBeInTheDocument();
    });

    it("offers a person their own page's leave and no change of role", async () => {
      people();

      await renderPerson("alice");

      expect(button(/Leave organization/)).toBeInTheDocument();
      expect(button(/^Make /)).not.toBeInTheDocument();
      expect(button(/Remove Alice/)).not.toBeInTheDocument();
    });

    it("turns Leave off for the only owner and says what to do first", async () => {
      server.use(
        http.get(`${API_URL}/v1/orgs/acme/members`, () =>
          HttpResponse.json([aliceMembership, bob]),
        ),
      );

      await renderPerson("alice");

      expect(button(/Leave organization/)).toBeDisabled();
      expect(
        screen.getByText("You're the only owner. Hand over ownership first."),
      ).toBeInTheDocument();
    });
  });
});
