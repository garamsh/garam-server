import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import {
  MembersScreen,
  type Person,
} from "@/app/console/orgs/[org]/members/_components/members-screen";
import { UndoToasts } from "@/app/console/_components/undo-toast";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { translator } from "@/lib/messages";
import { SettingsProvider } from "@garam/design/settings/env.tsx";
import { problem } from "@/testing/mocks/problem";

const route = vi.hoisted(() => ({ push: vi.fn(), refresh: vi.fn() }));

vi.mock("next/navigation", async () => ({
  usePathname: () => "/console/orgs/acme/members",
  useRouter: () => ({ push: route.push, refresh: route.refresh }),
  useSearchParams: (await import("@/testing/address")).useWindowSearchParams,
}));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.stubGlobal(
  "ResizeObserver",
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
);

const UNDO = 150;
const BOB = "grn:root/iam/user/bob";
const MEMBER_URL = `${API_URL}/v1/orgs/acme/members/${encodeURIComponent(BOB)}`;

const BOB_ROW: Person = {
  grn: BOB,
  name: "Bob",
  you: false,
  href: "/console/orgs/acme/people/bob",
  teams: [{ value: "eng", label: "Engineering" }],
  role: "member",
  joined: "Jan 3, 2026",
  roleOptions: ["admin", "owner"],
  suspended: false,
  suspendable: false,
  removable: true,
};

function screenOf(people: Person[]) {
  return (
    <TooltipProvider>
      <UndoToasts delay={UNDO}>
        <SettingsProvider env={{ t: translator("en") }}>
          <MembersScreen org="acme" people={people} teams={[]} />
        </SettingsProvider>
      </UndoToasts>
    </TooltipProvider>
  );
}

const renderRows = (people: Person[]) => render(screenOf(people));

/** The cell that says Bob's role. */
const roleOfBob = () =>
  screen.getByText("Bob").closest("tr")!.querySelectorAll("td")[1];

describe("a role changed elsewhere", () => {
  it("is shown once the list is read again", () => {
    const { rerender } = renderRows([BOB_ROW]);

    rerender(screenOf([{ ...BOB_ROW, role: "admin" }]));

    expect(roleOfBob()).toHaveTextContent("Admin");
  });
});

const lastOwner = () =>
  problem(409, "failed_precondition", "last owner", { reason: "last_owner" });

async function pickRole(
  user: ReturnType<typeof userEvent.setup>,
  role: string,
) {
  await user.click(screen.getByRole("button", { name: "Menu of Bob" }));
  await user.click(
    await screen.findByRole("menuitem", {
      name: `Make ${role.toLowerCase()}`,
    }),
  );
}

async function removeBob(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole("button", { name: "Menu of Bob" }));
  await user.click(
    await screen.findByRole("menuitem", { name: "Remove from organization" }),
  );
}

describe("a member's row", () => {
  it("says a person's teams and the day they joined in their row", () => {
    renderRows([BOB_ROW]);

    expect(screen.getByText("Engineering")).toBeInTheDocument();
    expect(screen.getByText("Jan 3, 2026")).toBeInTheDocument();
  });

  it("sends a role change at once and offers Undo", async () => {
    const sent: unknown[] = [];
    server.use(
      http.patch(MEMBER_URL, async ({ request }) => {
        sent.push(await request.json());
        return HttpResponse.json({});
      }),
    );
    const user = userEvent.setup();
    renderRows([BOB_ROW]);

    await pickRole(user, "Admin");

    await waitFor(() => expect(sent).toEqual([{ role: "admin" }]));
    expect(await screen.findByRole("button", { name: "Undo" })).toBeVisible();
  });

  it("puts the role back and says why where the server refuses the change", async () => {
    server.use(http.patch(MEMBER_URL, lastOwner));
    const user = userEvent.setup();
    renderRows([BOB_ROW]);

    await pickRole(user, "Owner");

    expect(await screen.findByText(/keeps at least one owner/)).toBeVisible();
    expect(roleOfBob()).toHaveTextContent("Member");
  });

  it("keeps the new role and says so where the undo is refused", async () => {
    let calls = 0;
    server.use(
      http.patch(MEMBER_URL, () => {
        calls += 1;
        return calls === 1
          ? HttpResponse.json({})
          : problem(403, "permission_denied", "no");
      }),
    );
    const user = userEvent.setup();
    renderRows([BOB_ROW]);

    await pickRole(user, "Admin");
    await user.click(await screen.findByRole("button", { name: "Undo" }));

    await waitFor(() => expect(calls).toBe(2));
    expect(roleOfBob()).toHaveTextContent("Admin");
  });

  it("removes a member only after the undo time, and not when undone", async () => {
    const removed: string[] = [];
    server.use(
      http.delete(MEMBER_URL, () => {
        removed.push(BOB);
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();
    renderRows([BOB_ROW]);

    await removeBob(user);
    expect(removed).toEqual([]);
    await user.click(screen.getByRole("button", { name: "Undo" }));
    await new Promise((r) => setTimeout(r, UNDO * 2));
    expect(removed).toEqual([]);

    await removeBob(user);
    await waitFor(() => expect(removed).toEqual([BOB]));
  });

  it("says why where the server refuses a removal, and the row stays", async () => {
    server.use(http.delete(MEMBER_URL, lastOwner));
    const user = userEvent.setup();
    renderRows([BOB_ROW]);

    await removeBob(user);

    expect(await screen.findByText(/keeps at least one owner/)).toBeVisible();
    expect(screen.getByText("Bob")).toBeInTheDocument();
  });

  it("marks a suspended member and offers Resume, not Suspend", async () => {
    const user = userEvent.setup();
    renderRows([{ ...BOB_ROW, suspended: true, suspendable: true }]);

    expect(screen.getByText("Suspended", { exact: false })).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Menu of Bob" }));
    expect(
      await screen.findByRole("menuitem", { name: "Resume" }),
    ).toBeVisible();
    expect(
      screen.queryByRole("menuitem", { name: "Suspend" }),
    ).not.toBeInTheDocument();
  });

  it("offers no Suspend where the caller may not suspend the person", async () => {
    const user = userEvent.setup();
    renderRows([BOB_ROW]);

    expect(
      screen.queryByText("Suspended", { exact: false }),
    ).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Menu of Bob" }));
    await screen.findByRole("menuitem", { name: "Remove from organization" });
    expect(
      screen.queryByRole("menuitem", { name: "Suspend" }),
    ).not.toBeInTheDocument();
  });

  it("sends the suspension at once, and Undo sends the resumption", async () => {
    const sent: string[] = [];
    server.use(
      http.put(`${MEMBER_URL}/suspension`, () => {
        sent.push("PUT");
        return new HttpResponse(null, { status: 204 });
      }),
      http.delete(`${MEMBER_URL}/suspension`, () => {
        sent.push("DELETE");
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();
    renderRows([{ ...BOB_ROW, suspendable: true }]);

    await user.click(screen.getByRole("button", { name: "Menu of Bob" }));
    await user.click(await screen.findByRole("menuitem", { name: "Suspend" }));
    await waitFor(() => expect(sent).toEqual(["PUT"]));

    await user.click(await screen.findByRole("button", { name: "Undo" }));
    await waitFor(() => expect(sent).toEqual(["PUT", "DELETE"]));
  });

  it("sends Resume as a DELETE and Undo suspends again", async () => {
    const sent: string[] = [];
    server.use(
      http.put(`${MEMBER_URL}/suspension`, () => {
        sent.push("PUT");
        return new HttpResponse(null, { status: 204 });
      }),
      http.delete(`${MEMBER_URL}/suspension`, () => {
        sent.push("DELETE");
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();
    renderRows([{ ...BOB_ROW, suspended: true, suspendable: true }]);

    await user.click(screen.getByRole("button", { name: "Menu of Bob" }));
    await user.click(await screen.findByRole("menuitem", { name: "Resume" }));
    await waitFor(() => expect(sent).toEqual(["DELETE"]));

    await user.click(await screen.findByRole("button", { name: "Undo" }));
    await waitFor(() => expect(sent).toEqual(["DELETE", "PUT"]));
  });

  it("says why where the server refuses a suspension", async () => {
    server.use(http.put(`${MEMBER_URL}/suspension`, lastOwner));
    const user = userEvent.setup();
    renderRows([{ ...BOB_ROW, suspendable: true }]);

    await user.click(screen.getByRole("button", { name: "Menu of Bob" }));
    await user.click(await screen.findByRole("menuitem", { name: "Suspend" }));

    expect(await screen.findByText(/keeps at least one owner/)).toBeVisible();
  });
});
