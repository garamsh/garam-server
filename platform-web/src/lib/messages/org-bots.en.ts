// The words of the screen that makes an organization's bot
// (garam-server#37, garam-bot ADR 0097 decision 4), in English. Merged
// into `en` in en.ts.
export const orgBotsEn = {
  "orgBots.title": "Declare a bot",
  "orgBots.open": "Declare a bot",
  "orgBots.description":
    "A bot of the organization, placed on one of its clusters. Its engine reaches its model with the API key of a model route the cluster holds, unless it signs in with a subscription.",
  "orgBots.unread": "garam could not read where a bot can be placed.",
  "orgBots.refused": "You may not see where this organization's bots run.",
  "orgBots.noPlace":
    "No cluster of this organization hosts bots yet. Register one on the Places page: install the bot connector, give it bot hosting and create an instance of it.",
  // The sentence the refusal catalogue gives the 409 `no_model_route`
  // (console.refusal.reason.no_model_route), so the notice before the
  // form and the refusal after it read the same.
  "orgBots.noModelRoute":
    "Register a model route and its key on the cluster first. The bot reaches its model through them, so it isn't made without one.",
  "orgBots.routesGuide": "How to register a route on the cluster",
  "orgBots.noKeyForEngine":
    "No model route of this cluster is for {harness}. Pick the other engine, or register a route for it on the cluster.",
  "orgBots.place": "Cluster",
  "orgBots.defaultCluster": "{name} (default cluster)",
  "orgBots.namespace": "Namespace",
  "orgBots.namespaceHint": "The namespace on that cluster the bot runs in.",
  "orgBots.name": "Name",
  "orgBots.nameHint":
    "Lowercase letters, digits and hyphens, as the cluster names it.",
  "orgBots.role": "Role",
  "orgBots.roleHint": "What the bot does in the organization, in a few words.",
  "orgBots.harness": "Engine",
  "orgBots.model": "Model",
  "orgBots.modelHint": "One the model route allows.",
  "orgBots.modelHintAny": "Empty is the engine's own default.",
  "orgBots.route": "Model route",
  "orgBots.routeHint":
    "The route of this cluster whose key the bot reaches its model with. garam knows it by name, never its key.",
  "orgBots.auth": "Engine sign-in",
  "orgBots.authApiKey": "API key",
  "orgBots.authApiKeyHint":
    "The engine reaches its model with the key of the model route. This is the default.",
  "orgBots.authSubscription": "Subscription",
  "orgBots.authSubscriptionHint":
    "Only when a person signs in to the engine from the workspace's terminal.",
  "orgBots.submit": "Declare bot",
  "orgBots.submitting": "Declaring…",
  "orgBots.invalid":
    "Give the bot a name and a role, and names of lowercase letters, digits and hyphens.",
  "orgBots.declared": "{name} is declared.",
  "orgBots.see": "See it on its cluster",
} as const;
