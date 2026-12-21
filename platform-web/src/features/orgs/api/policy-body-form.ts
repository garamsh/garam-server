import { z } from "zod";

import type { components } from "@garam/platform-sdk-ts/api";

/**
 * What the policy forms submit as a body: the Cedar text of a
 * guardrail or a permit. A role link is not written here: a team is
 * given a role from its own page (ADR-0363). The service validates
 * what it is sent again, and text it refuses comes back as a 400 the
 * form shows, so only the shape is checked here.
 */
export const PolicyBodyForm = z.object({
  kind: z.enum(["guardrail", "permit"]),
  text: z.string().refine((text) => text.trim() !== ""),
});

/** A body as the form submitted it, parsed. */
export type PolicyBodyFields = z.infer<typeof PolicyBodyForm>;

/** The body the wire carries for the fields a form submitted. */
export function wireBody(
  fields: PolicyBodyFields,
): components["schemas"]["IamPolicyBody"] {
  return { kind: fields.kind, text: fields.text };
}
