import { describe, expect, it } from "vitest";

import type { RegisteredBot } from "@/features/orgs/api/registered-bots";
import {
  memberLabel,
  memberName,
  resolveTeamMembers,
  teamCandidates,
  type TeamMember,
} from "@/features/orgs/team-member";

import { translator } from "@/lib/messages";

const t = translator("en");
const ID = "1c3d5e7f90a2b4c6";

function member(overrides: Partial<TeamMember>): TeamMember {
  return {
    grn: `grn:acme/iam/bot/${ID}`,
    identifier: ID,
    kind: "agent",
    label: null,
    lookup: "found",
    nameRead: true,
    owner: null,
    ...overrides,
  };
}

describe("team member names", () => {
  it.each([
    [
      "an agent whose definitions were not read",
      { nameRead: false },
      "Name not available",
      "an agent whose name is not available",
    ],
    [
      "an agent the organization no longer holds",
      { lookup: "missing" as const },
      "Unknown agent",
      "an agent no longer in this organization",
    ],
    [
      "a member with no name on record",
      { kind: "person" as const },
      "No name on record",
      "a member with no name on record",
    ],
    [
      "a member whose list was refused",
      { kind: "person" as const, lookup: "refused" as const },
      "Name not available",
      "a member whose name is not available",
    ],
    [
      "an identity of neither type",
      { kind: "unknown" as const, lookup: "missing" as const },
      "Unknown identity",
      "an unknown member",
    ],
  ])(
    "calls %s by what it is, never by its identifier",
    (_, overrides, name, label) => {
      const subject = member(overrides);

      expect(memberName(t, subject)).toBe(name);
      expect(memberLabel(t, subject)).toBe(label);
      expect(memberLabel(t, subject)).not.toContain(ID);
    },
  );

  it("shows an agent the organization calls nothing by its identifier, and says it is unnamed in a sentence (ADR-0119)", () => {
    const subject = member({});

    expect(memberName(t, subject)).toBe(ID);
    expect(memberLabel(t, subject)).toBe("an unnamed agent");
  });

  it("calls a named member by its name alone", () => {
    const scout = member({ label: "Scout" });

    expect(memberName(t, scout)).toBe("Scout");
    expect(memberLabel(t, scout)).toBe("Scout");
  });
});

const REX = "grn:acme/iam/bot/rex";
const registered = (state: RegisteredBot["state"], grn: string) =>
  ({
    grn,
    name: state === "active" ? "Rex" : "Ivy",
    state,
    owner: { grn: "grn:acme/iam/user/ada", name: "Ada" },
    createdAt: "2026-12-01T00:00:00Z",
  }) satisfies RegisteredBot;

describe("a registered bot in a team (ADR-0309)", () => {
  const directory = {
    agents: { status: "ok" as const, data: [] },
    registered: {
      status: "ok" as const,
      data: [
        registered("active", REX),
        registered("requested", "grn:acme/iam/bot/ivy"),
      ],
    },
  };
  const people = { status: "ok" as const, data: [] };

  it("is found by its name with its owner beside it", () => {
    const [rex] = resolveTeamMembers([{ memberGrn: REX }], people, directory);

    expect(rex).toMatchObject({
      kind: "agent",
      label: "Rex",
      lookup: "found",
      owner: "Ada",
    });
  });

  it("is offered with its owner when the team does not hold it, and a bot not active is not", () => {
    expect(teamCandidates([], people, directory)).toEqual([
      { grn: REX, kind: "agent", name: "Rex", identifier: "rex", owner: "Ada" },
    ]);
    expect(teamCandidates([{ memberGrn: REX }], people, directory)).toEqual([]);
  });

  it("is not checked rather than missing when the registered bots were refused", () => {
    const [rex] = resolveTeamMembers([{ memberGrn: REX }], people, {
      agents: { status: "ok", data: [] },
      registered: { status: "forbidden" },
    });
    const [gone] = resolveTeamMembers([{ memberGrn: REX }], people, {
      agents: { status: "ok", data: [] },
      registered: { status: "ok", data: [] },
    });

    expect(rex).toMatchObject({ lookup: "refused", owner: null });
    // The control: with every list read, a bot held by none is missing.
    expect(gone).toMatchObject({ lookup: "missing", owner: null });
  });
});
