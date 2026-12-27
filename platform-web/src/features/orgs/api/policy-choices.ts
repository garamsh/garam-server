// A guardrail or a permit as choices, as `listIamPolicies`,
// `getIamPolicy` and `checkIamPolicy` answer it (ADR-0427).
import { z } from "zod";

import { parserFor } from "@/lib/garam";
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

export const ChoicesParser = parserFor<Schemas["IamPolicyChoices"]>()(
  z.object({
    who: z.array(TargetParser),
    actions: z.array(z.string()),
    where: z.array(TargetParser),
    when: z.array(z.object({ key: z.string(), value: z.string() })),
  }),
);
