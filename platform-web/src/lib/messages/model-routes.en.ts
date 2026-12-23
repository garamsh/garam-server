// The words that show an organization's model routes, the routes to a
// model API its clusters reported (garam ADR-0341), in English. Merged
// into `en` in en.ts.
export const modelRoutesEn = {
  "modelRoutes.keyMissing":
    "The key this route names is not on the cluster, so a bot that uses it reaches no model.",
  "modelRoutes.rejected":
    "The cluster refused this route, so a bot that uses it reaches no model.",
  "modelRoutes.unknown": "The cluster has not said whether this route works.",
  "modelRoutes.notReady":
    "The cluster says this route does not work ({reason}).",
} as const;
