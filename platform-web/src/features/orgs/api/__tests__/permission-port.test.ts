import { beforeEach, describe, expect, it, vi } from "vitest";

import { GaramApiError } from "@/lib/garam";

const mocks = vi.hoisted(() => ({
  listIamPolicies: vi.fn(),
  getIamPolicy: vi.fn(),
  fetch: vi.fn(),
  revalidatePath: vi.fn(),
  checkPermissions: vi.fn(),
  creatableKinds: vi.fn(),
  listAuditRecords: vi.fn(),
}));

vi.mock("next/cache", () => ({ revalidatePath: mocks.revalidatePath }));
vi.mock("@/lib/locale-server", () => ({ readLocale: async () => "en" }));
vi.mock("@/lib/garam", async (original) => ({
  ...(await original<typeof import("@/lib/garam")>()),
  garamFetchAuthenticated: mocks.fetch,
}));
vi.mock("@/lib/permission-check", () => ({
  checkPermissions: mocks.checkPermissions,
}));
vi.mock("../policy-actions", async (original) => ({
  ...(await original<typeof import("../policy-actions")>()),
  creatableKinds: mocks.creatableKinds,
}));
vi.mock("../policies", async (original) => ({
  ...(await original<typeof import("../policies")>()),
  listIamPolicies: mocks.listIamPolicies,
  getIamPolicy: mocks.getIamPolicy,
}));
vi.mock("../audit", async (original) => ({
  ...(await original<typeof import("../audit")>()),
  listAuditRecords: mocks.listAuditRecords,
}));
vi.mock("../orgs", async (original) => ({
  ...(await original<typeof import("../orgs")>()),
  getOrg: async () => ({ status: "ok", data: {} }),
  lookupOrgMembers: async () => ({ status: "ok", data: [] }),
}));
vi.mock("../policy-names", () => ({
  orgBots: async () => ({
    bots: [{ grn: "grn:root/iam/org/acme/bot/jin", name: "jin" }],
  }),
  readPolicyNames: async () => ({
    org: { grn: "grn:root/iam/org/acme", name: "Acme" },
    members: [],
    teams: [],
    bots: [],
    projects: [],
  }),
}));

const {
  readRules,
  readRule,
  readRuleHistory,
  removeRule,
  renameRule,
  stopRule,
} = await import("../permission-port");

const policy = (managedBy?: string) => ({
  id: "p-1",
  name: "Rule",
  kind: "guardrail",
  status: "draft",
  managedBy,
});

beforeEach(() => {
  vi.clearAllMocks();
  mocks.checkPermissions.mockResolvedValue(new Map());
  mocks.creatableKinds.mockResolvedValue([]);
});

describe("the permissions port", () => {
  it("says a refused list as a refusal, not as an empty one", async () => {
    mocks.listIamPolicies.mockResolvedValue({ status: "forbidden" });
    expect(await readRules("acme")).toEqual({
      ok: false,
      message: "You do not have permission to do this.",
    });
  });

  it("says a refused rule as a refusal", async () => {
    mocks.getIamPolicy.mockResolvedValue({ status: "forbidden" });
    expect(await readRule("acme", "p-1")).toEqual({
      ok: false,
      message: "You do not have permission to do this.",
    });
  });

  it("offers no removal of a rule something else wrote", async () => {
    mocks.listIamPolicies.mockResolvedValue({
      status: "ok",
      data: [policy("documents"), policy()],
    });
    const read = await readRules("acme");
    expect(read.ok && read.data.items.map((one) => one.removable)).toEqual([
      false,
      true,
    ]);
  });

  it("answers what the server refuses with words, and changes nothing", async () => {
    mocks.fetch.mockRejectedValue(new GaramApiError(409, "moved"));
    const removed = await removeRule("acme", "p-1");
    expect(removed.ok).toBe(false);
    expect(mocks.revalidatePath).not.toHaveBeenCalled();
  });
});

describe("what was done to a rule", () => {
  const record = (id: number, outcome: string, rest = {}) => ({
    id,
    kind: "write",
    outcome,
    firstAt: "2026-12-01T00:00:00Z",
    subject: "",
    versionFrom: 0,
    versionTo: 0,
    nameFrom: "",
    nameTo: "",
    ...rest,
  });

  it("says nothing, not an empty history, to who may not read the audit", async () => {
    mocks.listAuditRecords.mockResolvedValue({ status: "forbidden" });
    expect(await readRuleHistory("acme", "p-1", "")).toEqual({
      ok: true,
      data: null,
    });
    expect(mocks.listAuditRecords).toHaveBeenCalledWith(
      "acme",
      undefined,
      "p-1",
    );
  });

  it("keeps the writes, with the version each moved between", async () => {
    mocks.listAuditRecords.mockResolvedValue({
      status: "ok",
      data: {
        records: [
          record(3, "rolled-back", { versionFrom: 3, versionTo: 2 }),
          record(2, "allowed", { kind: "decision" }),
          record(1, "created"),
        ],
        nextPageToken: "next",
      },
    });
    expect(await readRuleHistory("acme", "p-1", "")).toMatchObject({
      ok: true,
      data: {
        items: [
          { id: "3", by: "garam", did: { kind: "used", version: 2, from: 3 } },
          { id: "1", did: { kind: "created" } },
        ],
        next: "next",
      },
    });
  });
});

describe("changing a rule that is in use", () => {
  beforeEach(() => mocks.fetch.mockResolvedValue({}));

  it("stops it", async () => {
    expect(await stopRule("acme", "p-1")).toMatchObject({ ok: true });
    expect(mocks.fetch).toHaveBeenCalledWith(
      "/orgs/acme/iam-policies/p-1/deactivate",
      expect.anything(),
      { method: "POST" },
    );
    expect(mocks.revalidatePath).toHaveBeenCalled();
  });

  it("renames it", async () => {
    expect(await renameRule("acme", "p-1", "New")).toMatchObject({ ok: true });
    expect(mocks.fetch).toHaveBeenCalledWith(
      "/orgs/acme/iam-policies/p-1",
      expect.anything(),
      expect.objectContaining({ method: "PATCH", body: '{"name":"New"}' }),
    );
  });
});

describe("the list's names and dates", () => {
  const bot = "grn:root/iam/org/acme/bot/jin";
  const user = "grn:root/iam/user/sam";
  const org = "grn:root/iam/org/acme";
  const link = (
    managedBy: string | undefined,
    role: string,
    principal: string,
    resource: string,
  ) => ({
    ...policy(managedBy),
    id: `${role}-${principal}`,
    kind: "role-link",
    body: {
      kind: "role-link",
      roleLink: { role, scope: "organization", principal, resource },
    },
  });
  const listed = async (...items: object[]) => {
    mocks.listIamPolicies.mockResolvedValue({ status: "ok", data: items });
    const read = await readRules("acme");
    if (!read.ok) throw new Error(read.message);
    return read.data.items;
  };

  it("names a role for who holds it, and a bot's owner for the bot", async () => {
    const names = await listed(
      link("members", "owner", user, org),
      link("bots", "owner", user, bot),
      link("bots", "worker", bot, org),
      link(undefined, "admin", user, org),
    );
    expect(names.map((rule) => rule.name)).toEqual([
      "Former member's role",
      "jin's owner",
      "jin's role",
      "Rule",
    ]);
  });

  it("says when a rule was changed and by whom", async () => {
    const [changed, unsaid] = await listed(
      {
        ...policy(),
        updatedAt: "2026-12-01T00:00:00Z",
        updatedBy: user,
      },
      policy(),
    );
    expect(changed.changed).toEqual({
      at: "2026-12-01T00:00:00Z",
      by: "Former member",
    });
    expect(unsaid.changed).toBeUndefined();
  });
});
