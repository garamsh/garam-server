// The words that show an organization's model routes, the routes to a
// model API its clusters reported (garam ADR-0341), in English. Merged
// into `en` in en.ts.
export const modelRoutesEn = {
  "modelRoutes.title": "Model routes",
  "modelRoutes.intro":
    "A bot that signs in with an API key reaches its model through a model route of the cluster it runs on: an EgressRoute whose key is a Secret on that cluster. Register routes and their keys on the cluster itself. garam never takes a key; it shows each route by the name and state its cluster reported, and a bot names the route it uses.",
  "modelRoutes.limits":
    "Usage is shown, never counted against a limit here. A spending limit is the route's own, set on the cluster and with the provider.",
  "modelRoutes.guide": "How to register a route and its key on the cluster",
  "modelRoutes.none":
    "No cluster of this organization has reported a model route yet. A route appears here once the cluster's connector may list routes and has reported.",
  "modelRoutes.unread": "garam could not read the model routes.",
  "modelRoutes.ready": "Ready",
  "modelRoutes.keyMissing":
    "The key this route names is not on the cluster, so a bot that uses it reaches no model.",
  "modelRoutes.rejected":
    "The cluster refused this route, so a bot that uses it reaches no model.",
  "modelRoutes.unknown": "The cluster has not said whether this route works.",
  "modelRoutes.notReady":
    "The cluster says this route does not work ({reason}).",
} as const;
