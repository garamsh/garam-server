// The words of the screen that makes an organization's bot
// (garam-server#37, garam-bot ADR 0097 decision 4), in English. Merged
// into `en` in en.ts.
export const orgBotsEn = {
  // The sentence the refusal catalogue gives the 409 `no_model_route`
  // (console.refusal.reason.no_model_route), so the notice before the
  // form and the refusal after it read the same.
  "orgBots.noModelRoute":
    "This cluster has no model a bot can use, so no bot can be made.",
  "orgBots.noUsableModel": "This cluster has no model a bot can use right now.",
  "orgBots.modelSetup": "How to add a model",
  "orgBots.modelAsk": "Ask an administrator to add a model.",
  "orgBots.noKeyForEngine":
    "No model route of this cluster is for {harness}. Pick the other engine, or register a route for it on the cluster.",
  "orgBots.place": "Runs on",
  "orgBots.placeOnly": "Runs on: {place}",
  "orgBots.placeUnconnected": "{place} (never connected)",
  "orgBots.changeNamespace": "Change the namespace",
  "orgBots.namespace": "Namespace",
  "orgBots.namespaceHint": "The namespace on that cluster the bot runs in.",
  "orgBots.name": "Name",
  "orgBots.nameHint":
    "Lowercase letters, digits and hyphens, as the cluster names it.",
  "orgBots.role": "Role",
  "orgBots.roleHint": "What the bot does in the organization, in a few words.",
  "orgBots.harness": "Engine",
  "orgBots.engineSection": "Engine and model",
  "orgBots.model": "Model",
  "orgBots.modelChoose": "Choose a model",
  "orgBots.modelSearch": "Search models",
  "orgBots.modelNone": "No model found.",
  "orgBots.modelRecommended": "Recommended",
  "orgBots.modelOther": "Other",
  "orgBots.modelEngine": "The engine's own default",
  "orgBots.modelGone":
    "{model} can no longer be used. Choose another and save.",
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
  "orgBots.submit": "Create bot",
  "orgBots.submitting": "Creating…",
  "orgBots.invalid":
    "Give the bot a name and a role, and names of lowercase letters, digits and hyphens.",
  "orgBots.declared": "{name} is created.",
  "orgBots.see": "See it on its cluster",
  "orgBots.editTitle": "Edit settings",
  "orgBots.editSave": "Save",
  "orgBots.editSaving": "Saving…",
  "orgBots.editSaved": "Saved.",
  "orgBots.editInvalid": "Check the model, the model route and the size.",
  "orgBots.editConflict":
    "Someone else changed this bot. Nothing was saved. Reload and try again.",
  "orgBots.editReload": "Reload",
  "bots.ai": "AI",
  "bots.clear": "Clear",
  "bots.everywhere": "All",
  "bots.menu": "Menu",
  "bots.name": "Name",
  "bots.pick": "Choose {name}",
  "bots.pickAll": "Choose all",
  "bots.picked": "{count} chosen",
  "bots.state": "Status",
  "bots.where": "Runs on",
  "bots.works": "Show {count} things {name} is doing",
  "bots.worksFold": "Hide what {name} is doing",
  "orgBots.sizeSection": "Computer size",
  "orgBots.sizeCpu": "CPU",
  "orgBots.sizeCpuHint": "Cores, such as 2 or 500m.",
  "orgBots.sizeMemory": "Memory",
  "orgBots.sizeMemoryHint": "Such as 4Gi.",
  "orgBots.sizeDisk": "Storage",
  "orgBots.sizeDiskHint":
    "Such as 20Gi. It cannot be made smaller; making it larger works only where the cluster supports it.",
  "orgBots.sizeDefault": "The cluster's default",
} as const;
