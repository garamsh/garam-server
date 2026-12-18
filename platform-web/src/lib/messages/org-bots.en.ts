import { refusalCopy } from "@garam/platform-sdk-ts/refusal-copy";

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
  // The sentence refusal-copy gives the 409 `no_model_route`, so the
  // notice before the form and the refusal after it read the same.
  "orgBots.noModelRoute": refusalCopy({
    status: 409,
    kind: "failed_precondition",
    message: "",
    reason: "no_model_route",
  }),
  "orgBots.modelKeysLink": "Model keys in settings",
  "orgBots.noKeyForEngine":
    "No model key of this organization is for {harness}. Pick the other engine, or add a key for it in settings.",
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
  "orgBots.modelHint": "One the model key allows.",
  "orgBots.modelHintAny": "Empty is the engine's own default.",
  "orgBots.route": "Model route",
  "orgBots.routeHint": "The model key the bot reaches its model with.",
  "orgBots.accounts": "Accounts",
  "orgBots.accountsHint":
    "The cluster's AI accounts the engine may use, separated by commas. Empty is every one, in the cluster's order.",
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
