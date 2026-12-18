import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/**
 * A model route one of the organization's clusters reported: an mvmd
 * `EgressRoute` to a model API, by name and state, never its key
 * (garam ADR-0341). A Bot's `agent.accounts` names it.
 */
export type ModelRoute = components["schemas"]["ModelRoute"];

const RouteReadyParser = parserFor<components["schemas"]["RouteReady"]>()(
  z.object({
    status: z.enum(["True", "False", "Unknown"]),
    reason: z.string().optional(),
    message: z.string().optional(),
  }),
);

const ModelRouteParser = parserFor<ModelRoute>()(
  z.object({
    name: z.string(),
    instanceGrn: z.string(),
    instanceName: z.string(),
    hosts: z.array(z.string()),
    provider: z.enum(["anthropic", "openai"]),
    allowedModels: z.array(z.string()),
    ready: RouteReadyParser,
  }),
);

const ModelRouteListParser = parserFor<
  components["schemas"]["ModelRouteList"]
>()(z.object({ routes: z.array(ModelRouteParser) }));

/** The model routes the organization's clusters last reported. */
export async function listModelRoutes(
  org: string,
): Promise<RefusableRead<ModelRoute[]>> {
  const read = await refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/model-routes`,
      ModelRouteListParser,
    ),
  );
  return read.status === "ok" ? { status: "ok", data: read.data.routes } : read;
}
