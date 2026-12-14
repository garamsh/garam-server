import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/**
 * A model key of the organization, which garam keeps only sealed for a
 * cluster's gateway and never answers (ADR-0307).
 */
export type ModelKey = components["schemas"]["ModelKey"];

const LimitsParser = parserFor<components["schemas"]["ModelKeyLimits"]>()(
  z.object({ requestsPerMinute: z.number(), tokensPerDay: z.number() }),
);

export const ModelKeyParser = parserFor<ModelKey>()(
  z.object({
    name: z.string(),
    cluster: z.string(),
    provider: z.enum(["anthropic", "openai"]),
    allowedModels: z.array(z.string()),
    limits: LimitsParser,
    binding: z.string(),
    keyId: z.string(),
    createdAt: z.string(),
    updatedAt: z.string(),
  }),
);

const ModelKeyListParser = parserFor<components["schemas"]["ModelKeyList"]>()(
  z.object({ keys: z.array(ModelKeyParser) }),
);

/** The organization's model keys, by name, never a value. */
export async function listModelKeys(
  org: string,
): Promise<RefusableRead<ModelKey[]>> {
  const read = await refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/model-keys`,
      ModelKeyListParser,
    ),
  );
  return read.status === "ok" ? { status: "ok", data: read.data.keys } : read;
}
