import { describe, expect, it } from "vitest";

import { AgentParser } from "@/features/orgs/api/orgs";

const agent = {
  grn: "grn:acme/iam/bot/9f2ac1b40d8e7a35",
  orgGrn: "grn:root/iam/org/acme",
  provisioningState: "pending",
  runtimeState: "unknown",
  createdAt: "2026-01-02T03:04:05Z",
  updatedAt: "2026-01-02T03:04:05Z",
  provisioningSince: "2026-01-02T03:04:05Z",
  runtimeSince: "2026-01-02T03:04:05Z",
  contactPublic: false,
};

describe("AgentParser", () => {
  it("loads an assignment by its assignee alone", () => {
    const held = {
      ...agent,
      assignment: {
        assigneeGrn: "grn:acme/iam/supervisor/0a1b2c3d4e5f6071",
        epoch: 1,
        since: "2026-01-02T03:04:05Z",
      },
    };
    expect(AgentParser.parse(held).assignment?.assigneeGrn).toBe(
      "grn:acme/iam/supervisor/0a1b2c3d4e5f6071",
    );
    // The control: the same shape without an assignee is refused, so
    // the loads above are the assignee and not a lax parser.
    expect(() =>
      AgentParser.parse({
        ...agent,
        assignment: { epoch: 1, since: "2026-01-02T03:04:05Z" },
      }),
    ).toThrow();
  });

  it("keeps when each state began, and refuses a record without them", () => {
    const parsed = AgentParser.parse({
      ...agent,
      provisioningSince: "2026-01-02T03:10:00Z",
      runtimeSince: "2026-01-02T03:20:00Z",
    });
    expect(parsed.provisioningSince).toBe("2026-01-02T03:10:00Z");
    expect(parsed.runtimeSince).toBe("2026-01-02T03:20:00Z");
    const { runtimeSince: _, ...without } = agent;
    expect(() => AgentParser.parse(without)).toThrow();
  });

  it("keeps the generation garam last activated, where it answers one", () => {
    expect(AgentParser.parse({ ...agent, generation: "7" }).generation).toBe(
      "7",
    );
    expect(AgentParser.parse(agent).generation).toBeUndefined();
  });
});
