import { z } from "zod";

import { garamFetchAuthenticated, parserFor } from "@/lib/garam";
import type { components } from "@garam/platform-sdk-ts/api";

import { orgPath, refusableRead, type RefusableRead } from "./orgs";

/**
 * A model route one of the organization's clusters reported: an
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
>()(
  z.object({
    routes: z.array(ModelRouteParser),
    defaultEngine: z.string().optional(),
  }),
);

/**
 * The model routes the organization's clusters last reported, and beside
 * them the engine garam makes a new bot with (garam-server ADR-0437).
 */
export async function listModelRoutes(
  org: string,
): Promise<RefusableRead<ModelRoute[]> & { defaultEngine?: string }> {
  const read = await refusableRead(
    garamFetchAuthenticated(
      `/orgs/${orgPath(org)}/model-routes`,
      ModelRouteListParser,
    ),
  );
  if (read.status !== "ok") return read;
  const { routes, defaultEngine } = read.data;
  return { status: "ok", data: routes, defaultEngine };
}
