import type { ModelRoute } from "@/features/orgs";

/** The harnesses garam knows, each with the model API it calls. */
export const HARNESSES = [
  { id: "claude-code", provider: "anthropic" },
  { id: "codex", provider: "openai" },
] as const;

/** The routes the cluster of `instance` reported. */
export function routesOn(routes: ModelRoute[], instance: string): ModelRoute[] {
  return routes.filter((r) => r.instanceGrn.endsWith(`/instance/${instance}`));
}

/**
 * The routes of the cluster of `instance` a harness can use. A harness
 * garam does not know may use a route of either provider.
 */
export function usableRoutes(
  routes: ModelRoute[],
  instance: string,
  harness: string,
): ModelRoute[] {
  const provider = HARNESSES.find((h) => h.id === harness)?.provider;
  return routesOn(routes, instance).filter(
    (r) => provider === undefined || r.provider === provider,
  );
}
