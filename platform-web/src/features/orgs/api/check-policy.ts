"use server";

import { z } from "zod";

import { GaramApiError, garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { ChoicesParser } from "./policy-choices";

type Schemas = components["schemas"];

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
    choices: ChoicesParser.optional(),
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
