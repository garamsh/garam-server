import type { MessageKey } from "@/lib/messages";
import type { ExplainedGround } from "@/lib/permission-explanation";

/**
 * How far from the caller a ground reaches them: the organization, a
 * project or a team. Access is read from the root down (ADR-0113), so a
 * reading lists the organization first. `policy` is a guardrail, a
 * permit, a stored policy whose kind is withheld, a system policy or an
 * error, whose path the policy service does not state, so it is placed
 * nowhere and read last.
 */
export type Scope = "organization" | "project" | "team" | "policy";

const ORDER: Record<Scope, number> = {
  organization: 0,
  project: 1,
  team: 2,
  policy: 3,
};

/**
 * One line of a reading: where the ground sits and the catalogue key
 * naming it. The key's slots carry the ground's own words — its name,
 * its role, what failed — so the line reads in the reader's language
 * without this module knowing one (ADR-0256).
 */
export type GrantLine = {
  scope: Scope;
  key: MessageKey;
  values?: Record<string, string | number>;
  /** The Cedar text of a guardrail or permit the caller may read. */
  detail?: string;
};

/** A policy by the name a caller who may read it is given, else null. */
function policyName(ground: ExplainedGround): string | null {
  return ground.name ?? ground.policy ?? null;
}

/** The policy's own name as a slot value, when the ground carries one. */
function named(ground: ExplainedGround): Record<string, string> | undefined {
  const name = policyName(ground);
  return name === null ? undefined : { policy: name };
}

/** Where one ground sits, and the catalogue key naming it. */
function line(ground: ExplainedGround): GrantLine {
  switch (ground.kind) {
    case "role-link": {
      const role = ground.role ?? "";
      switch (ground.path) {
        case "team":
          return {
            scope: "team",
            key: "console.access.groupRole",
            values: { name: ground.team ?? "", role },
          };
        case "project":
          return {
            scope: "project",
            key: "console.access.projectRole",
            values: { name: ground.project ?? "", role },
          };
        case "organization":
          return {
            scope: "organization",
            key: "console.access.orgRole",
            values: { role },
          };
        default:
          return {
            scope: "policy",
            key: "console.access.roleLink",
            values: { role },
          };
      }
    }
    case "guardrail":
      return {
        scope: "policy",
        key: "console.access.guardrail",
        values: named(ground),
        detail: ground.text,
      };
    case "permit":
      return {
        scope: "policy",
        key: "console.access.permit",
        values: named(ground),
        detail: ground.text,
      };
    case "system-policy":
      return {
        scope: "policy",
        key: "console.access.systemPolicy",
        values: { policy: ground.policy ?? "" },
      };
    case "stored-policy":
      return {
        scope: "policy",
        key: "console.access.policy",
        values: ground.policy ? { policy: ground.policy } : undefined,
      };
    case "error": {
      const { policy, error } = ground;
      if (policy !== undefined && error !== undefined) {
        return {
          scope: "policy",
          key: "console.access.evaluateFailedNamed",
          values: { policy, error },
        };
      }
      if (policy !== undefined) {
        return {
          scope: "policy",
          key: "console.access.evaluateFailed",
          values: { policy },
        };
      }
      if (error !== undefined) {
        return {
          scope: "policy",
          key: "console.access.refusedNamed",
          values: { error },
        };
      }
      return { scope: "policy", key: "console.access.refused" };
    }
  }
}

/**
 * The grounds the policy service named for an action, as lines from
 * the organization down. Their order within one scope is the order
 * given.
 */
export function grantLines(grounds: readonly ExplainedGround[]): GrantLine[] {
  return grounds
    .map(line)
    .map((entry, index) => ({ entry, index }))
    .sort(
      (a, b) =>
        ORDER[a.entry.scope] - ORDER[b.entry.scope] || a.index - b.index,
    )
    .map(({ entry }) => entry);
}
