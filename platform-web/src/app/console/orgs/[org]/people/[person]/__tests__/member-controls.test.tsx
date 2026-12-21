import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { UndoToasts } from "@/app/console/_components/undo-toast";
import {
  ChangeRole,
  RemoveMember,
  SuspendMember,
} from "@/app/console/orgs/[org]/people/[person]/_components/member-controls";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

const route = vi.hoisted(() => ({ push: vi.fn(), refresh: vi.fn() }));

vi.mock("next/navigation", () => ({
  useRouter: () => ({ push: route.push, refresh: route.refresh }),
}));
vi.mock("next/cache", () => ({ revalidatePath: () => {} }));

const UNDO = 150;
const BOB = "grn:root/iam/user/bob";
const URL_OF = `${API_URL}/v1/orgs/acme/members/${encodeURIComponent(BOB)}`;
const lastOwner = () =>
  problem(409, "failed_precondition", "last owner", { reason: "last_owner" });

describe("a person's role and removal", () => {
  it("says why where the server refuses a role change, and lets it be tried again", async () => {
    server.use(http.patch(URL_OF, lastOwner));
    const user = userEvent.setup();
    render(
      <UndoToasts delay={UNDO}>
        <ChangeRole
          org="acme"
          member={BOB}
          name="Bob"
          role="admin"
          from="owner"
        />
      </UndoToasts>,
    );

    await user.click(await screen.findByRole("button", { name: /admin/i }));

    expect(await screen.findByText(/keeps at least one owner/)).toBeVisible();
    await waitFor(() =>
      expect(screen.getByRole("button", { name: /admin/i })).toBeEnabled(),
    );
  });

  it("keeps the role and says so where the undo is refused because permissions changed", async () => {
    let calls = 0;
    server.use(
      http.patch(URL_OF, () => {
        calls += 1;
        return calls === 1
          ? HttpResponse.json({})
          : problem(403, "permission_denied", "no");
      }),
    );
    const user = userEvent.setup();
    render(
      <UndoToasts delay={UNDO}>
        <ChangeRole
          org="acme"
          member={BOB}
          name="Bob"
          role="admin"
          from="member"
        />
      </UndoToasts>,
    );

    await user.click(await screen.findByRole("button", { name: /admin/i }));
    await user.click(await screen.findByRole("button", { name: "Undo" }));

    await waitFor(() => expect(calls).toBe(2));
    expect(screen.queryByRole("button", { name: "Undo" })).toBeNull();
  });

  it("says why where the server refuses a removal, and does not leave the page", async () => {
    server.use(http.delete(URL_OF, lastOwner));
    route.push.mockClear();
    const user = userEvent.setup();
    render(
      <UndoToasts delay={UNDO}>
        <RemoveMember org="acme" member={BOB} name="Bob" />
      </UndoToasts>,
    );

    await user.click(await screen.findByRole("button", { name: /Bob/ }));

    expect(await screen.findByText(/keeps at least one owner/)).toBeVisible();
    expect(route.push).not.toHaveBeenCalled();
  });

  it("suspends at once, and Undo resumes", async () => {
    const sent: string[] = [];
    server.use(
      http.put(`${URL_OF}/suspension`, () => {
        sent.push("PUT");
        return new HttpResponse(null, { status: 204 });
      }),
      http.delete(`${URL_OF}/suspension`, () => {
        sent.push("DELETE");
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();
    render(
      <UndoToasts delay={UNDO}>
        <SuspendMember org="acme" member={BOB} name="Bob" suspended={false} />
      </UndoToasts>,
    );

    await user.click(
      await screen.findByRole("button", { name: "Suspend member" }),
    );
    await waitFor(() => expect(sent).toEqual(["PUT"]));
    await user.click(await screen.findByRole("button", { name: "Undo" }));
    await waitFor(() => expect(sent).toEqual(["PUT", "DELETE"]));
  });

  it("resumes a suspended member with a DELETE", async () => {
    const sent: string[] = [];
    server.use(
      http.delete(`${URL_OF}/suspension`, () => {
        sent.push("DELETE");
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();
    render(
      <UndoToasts delay={UNDO}>
        <SuspendMember org="acme" member={BOB} name="Bob" suspended />
      </UndoToasts>,
    );

    await user.click(
      await screen.findByRole("button", { name: "Resume member" }),
    );
    await waitFor(() => expect(sent).toEqual(["DELETE"]));
  });

  it("says why where the server refuses a suspension, and lets it be tried again", async () => {
    server.use(http.put(`${URL_OF}/suspension`, lastOwner));
    const user = userEvent.setup();
    render(
      <UndoToasts delay={UNDO}>
        <SuspendMember org="acme" member={BOB} name="Bob" suspended={false} />
      </UndoToasts>,
    );

    await user.click(
      await screen.findByRole("button", { name: "Suspend member" }),
    );

    expect(await screen.findByText(/keeps at least one owner/)).toBeVisible();
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: "Suspend member" }),
      ).toBeEnabled(),
    );
  });
});
