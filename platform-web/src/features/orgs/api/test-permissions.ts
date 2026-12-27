"use server";

import { z } from "zod";

import type { TrialAnswer } from "@garam/design/permissions/trial.tsx";
import type { components } from "@garam/platform-sdk-ts/api";

import { GaramApiError, garamFetchAuthenticated, parserFor } from "@/lib/garam";
import { readLocale } from "@/lib/locale-server";
import { translator } from "@/lib/messages";

import { lookupOrgMembers } from "./orgs";
import { listIamPolicies } from "./policies";
import { namedIn, ruleName } from "./rule-name";

type Schemas = components["schemas"];

const DecisionParser = z.enum(["allow", "deny", "unknown"]);

const AnswerParser = parserFor<Schemas["IamPermissionTestAnswer"]>()(
  z.object({
    action: z.string(),
    needs: z.array(z.string()),
    now: DecisionParser.optional(),
    applied: DecisionParser.optional(),
    forOwner: parserFor<Schemas["IamPermissionTestOwner"]>()(
      z.object({ now: DecisionParser, applied: DecisionParser.optional() }),
    ).optional(),
    policies: z
      .array(
        parserFor<Schemas["IamPermissionTestPolicy"]>()(
          z.object({ id: z.string(), name: z.string().optional() }),
        ),
      )
      .optional(),
  }),
);

const ResultParser = parserFor<Schemas["IamPermissionTestResult"]>()(
  z.object({
    problems: z.array(
      parserFor<Schemas["IamPolicyProblem"]>()(
        z.object({
          message: z.string(),
          line: z.number().int().optional(),
          column: z.number().int().optional(),
        }),
      ),
    ),
    results: z.array(AnswerParser),
  }),
);

/**
 * The names the list calls the rules of `ids`. A stored name of the
 * platform's is never shown, so a rule not in the list, a system one
 * say, is said as one that came of itself.
 */
async function ruleNames(org: string, ids: string[]) {
  const t = translator(await readLocale());
  const [read, members] = await Promise.all([
    listIamPolicies(org),
    lookupOrgMembers(org),
  ]);
  const listed = read.status === "ok" ? read.data : [];
  const rules = listed.filter((policy) => ids.includes(policy.id));
  const named = await namedIn(t, org, members, rules);
  const names = new Map(rules.map((one) => [one.id, ruleName(one, named)]));
  return (id: string) => names.get(id) ?? t("permissions.link.name.automatic");
}

/**
 * Asks what actions on one resource come to with a permit or guardrail
 * that is not stored (ADR-0441). What the service will not let the
 * caller ask about is answered as nothing to try, whether or not it is
 * there.
 */
export async function testPermissions(
  org: string,
  test: Schemas["IamPermissionTest"],
) {
  try {
    const { problems, results } = await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/iam-policies/test`,
      ResultParser,
      {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify(test),
      },
    );
    const ids = results.flatMap((one) => one.policies ?? []).map((of) => of.id);
    const nameOf = ids.length > 0 ? await ruleNames(org, ids) : () => "";
    return {
      status: "ok" as const,
      problems,
      results: results.map(({ policies, forOwner, ...one }): TrialAnswer => ({
        ...one,
        forOwner: forOwner && {
          now: forOwner.now,
          applied: forOwner.applied ?? "unknown",
        },
        rules: policies?.map(({ id }) => ({ id, name: nameOf(id) })),
      })),
    };
  } catch (error) {
    const status = error instanceof GaramApiError ? error.status : 0;
    if (status === 429) return { status: "busy" as const };
    if (status === 403 || status === 404) {
      return { status: "nothing" as const };
    }
    return { status: "failed" as const };
  }
}
