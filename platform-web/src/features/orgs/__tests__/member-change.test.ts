import { HttpResponse, http } from "msw";
import { describe, expect, it, vi } from "vitest";

import { leaveOrg } from "@/features/orgs/api/leave-org";
import { removeOrgMember } from "@/features/orgs/api/remove-org-member";
import { transferOrgOwnership } from "@/features/orgs/api/transfer-org-ownership";
import { updateOrgMember } from "@/features/orgs/api/update-org-member";
import { API_URL } from "@/testing/mocks/handlers";
import { server } from "@/testing/setup";
import { problem } from "@/testing/mocks/problem";

vi.mock("next/cache", () => ({ revalidatePath: () => {} }));
vi.mock("next/navigation", () => ({
  redirect: (url: string) => {
    throw new Error(`NEXT_REDIRECT:${url}`);
  },
}));

const MEMBER = "grn:root/iam/user/ada";

function form(fields: Record<string, string>): FormData {
  const data = new FormData();
  for (const [key, value] of Object.entries(fields)) data.set(key, value);
  return data;
}

const lastOwner = () =>
  problem(409, "failed_precondition", "last owner", { reason: "last_owner" });

describe("updateOrgMember", () => {
  it("patches the member's role by their GRN", async () => {
    const sent: unknown[] = [];
    server.use(
      http.patch(
        `${API_URL}/v1/orgs/acme/members/${encodeURIComponent(MEMBER)}`,
        async ({ request }) => {
          sent.push(await request.json());
          return HttpResponse.json({});
        },
      ),
    );

    const state = await updateOrgMember(
      { status: "idle" },
      form({ org: "acme", member: MEMBER, role: "admin" }),
    );

    expect(state).toEqual({ status: "updated" });
    expect(sent).toEqual([{ role: "admin" }]);
  });

  it("sends nothing for a role garam does not know", async () => {
    const sent: unknown[] = [];
    server.use(
      http.patch(`${API_URL}/v1/orgs/acme/members/:member`, () => {
        sent.push(1);
        return HttpResponse.json({});
      }),
    );

    const state = await updateOrgMember(
      { status: "idle" },
      form({ org: "acme", member: MEMBER, role: "root" }),
    );

    expect(state.status).toBe("error");
    expect(sent).toEqual([]);
  });

  it("says that the last owner cannot be demoted", async () => {
    server.use(
      http.patch(`${API_URL}/v1/orgs/acme/members/:member`, lastOwner),
    );

    const state = await updateOrgMember(
      { status: "idle" },
      form({ org: "acme", member: MEMBER, role: "member" }),
    );

    expect(state).toEqual({
      status: "error",
      message:
        "An organization keeps at least one owner. Make another member an owner first, or delete the organization.",
    });
  });
});

describe("removeOrgMember", () => {
  it("deletes the member it names", async () => {
    const removed: string[] = [];
    server.use(
      http.delete(`${API_URL}/v1/orgs/acme/members/:member`, ({ params }) => {
        removed.push(String(params.member));
        return new HttpResponse(null, { status: 204 });
      }),
    );

    const state = await removeOrgMember(
      { status: "idle" },
      form({ org: "acme", member: MEMBER }),
    );

    expect(state).toEqual({ status: "removed" });
    expect(removed).toEqual([MEMBER]);
  });

  it("sends nothing without a member", async () => {
    const removed: string[] = [];
    server.use(
      http.delete(`${API_URL}/v1/orgs/acme/members/:member`, ({ params }) => {
        removed.push(String(params.member));
        return new HttpResponse(null, { status: 204 });
      }),
    );

    const state = await removeOrgMember(
      { status: "idle" },
      form({ org: "acme" }),
    );

    expect(state.status).toBe("error");
    expect(removed).toEqual([]);
  });
});

describe("transferOrgOwnership", () => {
  it("posts the member who becomes an owner", async () => {
    const sent: unknown[] = [];
    server.use(
      http.post(
        `${API_URL}/v1/orgs/acme/transfer-ownership`,
        async ({ request }) => {
          sent.push(await request.json());
          return new HttpResponse(null, { status: 204 });
        },
      ),
    );

    const state = await transferOrgOwnership(
      { status: "idle" },
      form({ org: "acme", to: MEMBER }),
    );

    expect(state).toEqual({ status: "transferred" });
    expect(sent).toEqual([{ to: MEMBER }]);
  });
});

describe("leaveOrg", () => {
  it("leaves, then goes to the organizations", async () => {
    server.use(
      http.post(
        `${API_URL}/v1/orgs/acme/leave`,
        () => new HttpResponse(null, { status: 204 }),
      ),
    );

    await expect(
      leaveOrg({ status: "idle" }, form({ org: "acme" })),
    ).rejects.toThrow("NEXT_REDIRECT:/console/orgs");
  });

  it("stays and says why when the last owner tries to leave", async () => {
    server.use(http.post(`${API_URL}/v1/orgs/acme/leave`, lastOwner));

    const state = await leaveOrg({ status: "idle" }, form({ org: "acme" }));

    expect(state.status).toBe("error");
  });
});
