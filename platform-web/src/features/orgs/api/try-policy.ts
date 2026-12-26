"use server";

import { z } from "zod";

import { GaramApiError, garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

type Schemas = components["schemas"];

const DecisionParser = z.enum(["allow", "deny", "unknown"]);

const ResultParser = parserFor<Schemas["IamPolicyTrialResult"]>()(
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
    needs: z.array(z.string()),
    now: DecisionParser.optional(),
    applied: DecisionParser.optional(),
    forOwner: parserFor<Schemas["IamPolicyTrialPair"]>()(
      z.object({ now: DecisionParser, applied: DecisionParser }),
    ).optional(),
  }),
);

/**
 * Tries a permit or guardrail that is not stored with one question
 * (ADR-0441). What the service will not let the caller ask about is
 * answered as nothing to try, whether or not it is there.
 */
export async function tryPolicy(org: string, trial: Schemas["IamPolicyTrial"]) {
  try {
    const result = await garamFetchAuthenticated(
      `/orgs/${encodeURIComponent(org)}/iam-policies/try`,
      ResultParser,
      {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify(trial),
      },
    );
    return { status: "ok" as const, ...result };
  } catch (error) {
    const status = error instanceof GaramApiError ? error.status : 0;
    if (status === 429) return { status: "busy" as const };
    if (status === 403 || status === 404) {
      return { status: "nothing" as const };
    }
    return { status: "failed" as const };
  }
}
