import type { RegisteredBot } from "@/features/orgs";

/** An active bot on a member's PC, as the API returns it. */
export const ACTIVE: RegisteredBot = {
  grn: "grn:root/iam/registered-bot/rex",
  name: "Rex",
  state: "active",
  startedBy: "owner",
  runsOn: "member_pc",
  isolation: "on_this_pc",
  soul: "Be brief.",
  soulVersion: 2,
  owner: { grn: "grn:root/iam/user/ada", name: "Ada" },
  createdAt: "2026-12-01T00:00:00Z",
};

/** An offer waiting for an administrator, on a cluster. */
export const REQUESTED: RegisteredBot = {
  ...ACTIVE,
  grn: "grn:root/iam/registered-bot/ivy",
  name: "Ivy",
  state: "requested",
  runsOn: "cluster",
  isolation: "isolated",
  soulVersion: 4,
  soul: "Answer in Korean.",
};

/** An invitation the owner has not answered, so it carries no SOUL. */
export const INVITED: RegisteredBot = {
  ...ACTIVE,
  grn: "grn:root/iam/registered-bot/kit",
  name: "Kit",
  state: "invited",
  startedBy: "organization",
  runsOn: undefined,
  isolation: undefined,
  soul: undefined,
  soulVersion: undefined,
};
