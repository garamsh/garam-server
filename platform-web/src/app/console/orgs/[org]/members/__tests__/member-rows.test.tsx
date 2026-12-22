import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import {
  MemberList,
  type MemberFilters,
  type MemberRow,
} from "@/app/console/_components/member-list";
import { UndoToasts } from "@/app/console/_components/undo-toast";
import { TooltipProvider } from "@garam/design/ui/tooltip";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

const route = vi.hoisted(() => ({ push: vi.fn(), refresh: vi.fn() }));

vi.mock("next/navigation", () => ({
  usePathname: () => "/console/orgs/acme/members",
  useRouter: () => ({ push: route.push, refresh: route.refresh }),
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
const FILTERS: MemberFilters = { team: "", runs: "", teams: [], runsOn: null };
const BOB = "grn:root/iam/user/bob";
const MEMBER_URL = `${API_URL}/v1/orgs/acme/members/${encodeURIComponent(BOB)}`;

const BOB_ROW: MemberRow = {
  kind: "person",
  grn: BOB,
  identifier: "bob",
  name: "Bob",
  href: "/console/orgs/acme/people/bob",
  status: { tone: "neutral", label: "Member" },
  runsOn: null,
  lastSeen: null,
  role: "member",
  roleOptions: ["admin", "owner"],
  removable: true,
  teams: ["Engineering", "Design"],
  source: "Invited by Alice",
};

function renderRows(rows: MemberRow[]) {
  return render(
    <TooltipProvider>
      <UndoToasts delay={UNDO}>
        <MemberList
          org="acme"
          kind="mixed"
          rows={rows}
          filters={FILTERS}
          teamChoices={[]}
          empty={null}
        />
      </UndoToasts>
    </TooltipProvider>,
  );
}

describe("a role changed elsewhere", () => {
  it("is shown once the list is read again", () => {
    const table = (role: MemberRow["role"]) => (
      <TooltipProvider>
        <UndoToasts delay={UNDO}>
          <MemberList
            org="acme"
            kind="mixed"
            rows={[{ ...BOB_ROW, role }]}
            filters={FILTERS}
            teamChoices={[]}
            empty={null}
          />
        </UndoToasts>
      </TooltipProvider>
    );
    const { rerender } = render(table("member"));

    rerender(table("admin"));

    expect(screen.getByRole("combobox", { name: /Bob/ })).toHaveTextContent(
      "Admin",
    );
  });
});

const lastOwner = () =>
  problem(409, "failed_precondition", "last owner", { reason: "last_owner" });

async function pickRole(
  user: ReturnType<typeof userEvent.setup>,
  role: string,
) {
  await user.click(screen.getByRole("combobox", { name: "Role of Bob" }));
  await user.click(await screen.findByRole("option", { name: role }));
}

async function removeBob(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole("button", { name: "Actions for Bob" }));
  await user.click(
    await screen.findByRole("menuitem", { name: "Remove from organization" }),
  );
}

describe("members table rows", () => {
  it("shows teams, source and last active beside the name and role", () => {
    renderRows([{ ...BOB_ROW, lastSeen: "2026-01-02T03:04:05Z" }]);

    const headers = screen
      .getAllByRole("columnheader")
      .map((header) => header.textContent);
    expect(headers).toEqual(
      expect.arrayContaining(["Name", "Teams", "Role", "Source"]),
    );
    expect(screen.getByText("Engineering, Design")).toBeInTheDocument();
    expect(screen.getByText("Invited by Alice")).toBeInTheDocument();
  });

  it("gives an invitation no link, no checkbox and only a cancel", async () => {
    const user = userEvent.setup();
    renderRows([
      BOB_ROW,
      {
        ...BOB_ROW,
        kind: "invitation",
        grn: "invitation:i1",
        identifier: "i1",
        name: "Pending invitation",
        href: "",
        role: undefined,
        roleOptions: undefined,
        removable: false,
        teams: [],
        invitationId: "i1",
        cancellable: true,
      },
    ]);

    const row = screen.getByText("Pending invitation").closest("tr")!;
    expect(within(row).queryByRole("link")).not.toBeInTheDocument();
    expect(within(row).queryByRole("checkbox")).not.toBeInTheDocument();
    await user.click(
      within(row).getByRole("button", {
        name: "Actions for Pending invitation",
      }),
    );
    expect(
      await screen.findByRole("menuitem", { name: "Cancel invitation" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("menuitem", { name: "Remove from organization" }),
    ).not.toBeInTheDocument();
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

  it("puts the select back and says why where the server refuses the change", async () => {
    server.use(http.patch(MEMBER_URL, lastOwner));
    const user = userEvent.setup();
    renderRows([BOB_ROW]);

    await pickRole(user, "Owner");

    expect(await screen.findByText(/keeps at least one owner/)).toBeVisible();
    expect(
      screen.getByRole("combobox", { name: "Role of Bob" }),
    ).toHaveTextContent("Member");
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
    expect(
      screen.getByRole("combobox", { name: "Role of Bob" }),
    ).toHaveTextContent("Admin");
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
    expect(screen.getByRole("link", { name: "Bob" })).toBeInTheDocument();
  });

  it("marks a suspended member with a chip and offers Resume, not Suspend", async () => {
    const user = userEvent.setup();
    renderRows([{ ...BOB_ROW, suspended: true, suspendable: true }]);

    expect(screen.getByText("Suspended")).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Actions for Bob" }));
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

    expect(screen.queryByText("Suspended")).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Actions for Bob" }));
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

    await user.click(screen.getByRole("button", { name: "Actions for Bob" }));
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

    await user.click(screen.getByRole("button", { name: "Actions for Bob" }));
    await user.click(await screen.findByRole("menuitem", { name: "Resume" }));
    await waitFor(() => expect(sent).toEqual(["DELETE"]));

    await user.click(await screen.findByRole("button", { name: "Undo" }));
    await waitFor(() => expect(sent).toEqual(["DELETE", "PUT"]));
  });

  it("says why where the server refuses a suspension", async () => {
    server.use(http.put(`${MEMBER_URL}/suspension`, lastOwner));
    const user = userEvent.setup();
    renderRows([{ ...BOB_ROW, suspendable: true }]);

    await user.click(screen.getByRole("button", { name: "Actions for Bob" }));
    await user.click(await screen.findByRole("menuitem", { name: "Suspend" }));

    expect(await screen.findByText(/keeps at least one owner/)).toBeVisible();
  });
});
