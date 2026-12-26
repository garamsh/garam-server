"use server";

import { z } from "zod";

import { GaramApiError, garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

type Schemas = components["schemas"];

const EntityParser = parserFor<
  NonNullable<Schemas["IamPolicyTarget"]["entity"]>
>()(z.object({ type: z.string(), grn: z.string() }));

const TargetParser = parserFor<Schemas["IamPolicyTarget"]>()(
  z.object({
    kind: z.string().optional(),
    entity: EntityParser.optional(),
    within: EntityParser.optional(),
  }),
);

const ResultParser = parserFor<Schemas["IamPolicyCheckResult"]>()(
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
    choices: parserFor<Schemas["IamPolicyChoices"]>()(
      z.object({
        who: z.array(TargetParser),
        actions: z.array(z.string()),
        where: z.array(TargetParser),
        when: z.array(z.object({ key: z.string(), value: z.string() })),
      }),
    ).optional(),
    text: z.string().optional(),
  }),
);

/**
 * Checks a permit or guardrail draft and stores nothing (ADR-0438). A
 * check that cannot be made says so and refuses nothing: the save
 * decides.
 */
export async function checkPolicy(
  org: string,
  draft: Schemas["IamPolicyCheck"],
) {
  try {
    const result = await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/iam-policies/check`,
      ResultParser,
      {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify(draft),
      },
    );
    return { status: "ok" as const, ...result };
  } catch (error) {
    return error instanceof GaramApiError && error.status === 429
      ? { status: "busy" as const }
      : { status: "failed" as const };
  }
}
