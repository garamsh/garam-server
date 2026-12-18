import type { components } from "@garam/platform-sdk-ts/api";

import type { MessageKey } from "@/lib/messages";

type RouteReady = components["schemas"]["RouteReady"];

/**
 * mvmd's operator guide to an `EgressRoute` and the `Secret` of the
 * gateway's namespace it names (mvmd ADR 0175), which every screen that
 * asks for a route points to (garam ADR-0341 decision 6).
 */
export const ROUTE_GUIDE =
  "https://github.com/garamsh/mvmd/blob/2e7abdb4a74397057ef7a7decb37340b7a9c8e35/docs/architecture/adr/0175-a-clusters-administrator-registers-a-model-or-api-route-as-a-cluster-scoped-egressroute-whose-key-is-a-secret-of-the-gateways-namespace-which-the-node-agent-seals-to-its-gateways-key-and-the-caller-sees-only-its-name.md";

/**
 * Why a route cannot be used, as its cluster said (garam ADR-0341
 * decision 4): the words for the reason mvmd names, the cluster's own
 * reason where it names another, and null where the route is ready.
 */
export function routeTrouble(
  ready: RouteReady,
): { key: MessageKey; values?: Record<string, string> } | null {
  if (ready.status === "True") return null;
  if (ready.status === "Unknown") return { key: "modelRoutes.unknown" };
  if (ready.reason === "KeyMissing") return { key: "modelRoutes.keyMissing" };
  if (ready.reason === "Rejected") return { key: "modelRoutes.rejected" };
  return {
    key: "modelRoutes.notReady",
    values: { reason: ready.message ?? ready.reason ?? "" },
  };
}
