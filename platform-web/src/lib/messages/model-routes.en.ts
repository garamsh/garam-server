// The words that show an organization's model routes, the routes to a
// model API its clusters reported (garam ADR-0341), in English. Merged
// into `en` in en.ts.
export const modelRoutesEn = {
  "modelRoutes.title": "Model routes",
  "modelRoutes.intro":
    "A bot with an API key reaches its model through a route registered on its cluster. garam never takes the key.",
  "modelRoutes.limits":
    "Spending limits are set on the cluster and with the provider.",
  "modelRoutes.none": "No model route yet.",
  "modelRoutes.unread": "garam could not read the model routes.",
  "modelRoutes.ready": "Ready",
  "modelRoutes.keyMissing":
    "The key this route names is not on the cluster, so a bot that uses it reaches no model.",
  "modelRoutes.rejected":
    "The cluster refused this route, so a bot that uses it reaches no model.",
  "modelRoutes.unknown": "The cluster has not said whether this route works.",
  "modelRoutes.notReady":
    "The cluster says this route does not work ({reason}).",
  "modelRoutes.step1":
    "Put the key in a Secret in the cluster gateway's namespace.",
  "modelRoutes.step2": "Register an EgressRoute that names that Secret.",
  "modelRoutes.step3":
    "The cluster reports the route and it shows here as Ready.",
} as const;
