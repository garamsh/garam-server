import { beforeEach, describe, expect, it, vi } from "vitest";

import { GaramApiError } from "@/lib/garam";

const fetched = vi.fn();
const listed = vi.fn();

vi.mock("@/lib/garam", async (original) => ({
  ...(await original<typeof import("@/lib/garam")>()),
  garamFetchAuthenticated: (path: string, _: unknown, init: RequestInit) =>
    fetched(path, init),
}));
vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("../orgs", async (original) => ({
  ...(await original<typeof import("../orgs")>()),
  lookupOrgMembers: async () => ({ status: "ok", data: [] }),
}));
vi.mock("../policies", async (original) => ({
  ...(await original<typeof import("../policies")>()),
  listIamPolicies: () => listed(),
}));

const { testPermissions } = await import("../test-permissions");

const rule = (id: string, name: string, managedBy?: string) => ({
  id,
  name,
  kind: "permit",
  status: "active",
  defaultVersion: 1,
  managedBy,
});

const asked = {
  subject: { type: "Iam::User", grn: "grn:root/iam/user/u1" },
  resource: { type: "Iam::Org", grn: "grn:root/iam/org/acme" },
  actions: ["iam:org.read", "iam:org.update"],
  draft: { kind: "permit" as const, text: "permit;" },
};

beforeEach(() => {
  fetched.mockReset();
  listed.mockReset();
});

describe("several permissions at once", () => {
  it("asks them in one call and calls the rules as the list does", async () => {
    fetched.mockResolvedValue({
      problems: [],
      results: [
        {
          action: "iam:org.read",
          needs: [],
          now: "allow",
          forOwner: { now: "deny" },
          policies: [{ id: "p1" }, { id: "p2" }, { id: "system.cedar" }],
        },
        { action: "iam:org.update", needs: [] },
      ],
    });
    listed.mockResolvedValue({
      status: "ok",
      data: [
        rule("p1", "Admins read"),
        rule("p2", "document default view", "documents"),
      ],
    });

    const answered = await testPermissions("acme", asked);

    expect(fetched).toHaveBeenCalledOnce();
    expect(fetched.mock.calls[0][0]).toBe("/orgs/acme/iam-policies/test");
    expect(answered).toMatchObject({
      status: "ok",
      results: [
        {
          forOwner: { now: "deny", applied: "unknown" },
          rules: [
            { id: "p1", name: "Admins read" },
            { id: "p2", name: "Members' default permissions" },
            { id: "system.cedar", name: "Automatic rule" },
          ],
        },
        { rules: undefined },
      ],
    });
  });

  it("reads no list where no rule is answered", async () => {
    fetched.mockResolvedValue({
      problems: [],
      results: [{ action: "iam:org.read", needs: [], policies: [] }],
    });

    const answered = await testPermissions("acme", asked);

    expect(listed).not.toHaveBeenCalled();
    expect(answered).toMatchObject({ results: [{ rules: [] }] });
  });

  it.each([
    [429, "busy"],
    [403, "nothing"],
    [404, "nothing"],
    [500, "failed"],
  ])("answers %s as %s", async (status, said) => {
    fetched.mockRejectedValue(new GaramApiError(status, "no"));

    expect(await testPermissions("acme", asked)).toEqual({ status: said });
  });
});
