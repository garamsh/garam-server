import type { components } from "@garam/platform-sdk-ts/api";

import type { MessageKey, Translate } from "@/lib/messages";

type RouteReady = components["schemas"]["RouteReady"];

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

/**
 * What a cluster's row says where a route it reported is not usable, and
 * nothing where every route is ready or garam was told nothing of it.
 */
export function modelPathTrouble(
  routes: { name: string; ready: RouteReady }[],
  t: Translate,
): string | undefined {
  const broken = routes.find((route) => route.ready.status === "False");
  if (broken === undefined) return undefined;
  const { reason } = broken.ready;
  return t(
    reason === "KeyMissing"
      ? "places.model.keyMissing"
      : reason === "Rejected"
        ? "places.model.rejected"
        : "places.model.broken",
    { route: broken.name },
  );
}
