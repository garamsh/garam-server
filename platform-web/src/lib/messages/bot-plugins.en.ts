// The words of a bot's plugin section (garam#3003), in English. Merged
// into `en` in en.ts.
export const botPluginsEn = {
  "botPlugins.title": "Plugins",
  "botPlugins.description":
    "Programs installed in the workspace beyond its image, such as Python or Go. Each is pinned to the version you pick.",
  "botPlugins.garamTools": "garam tools: always on for every bot.",
  "botPlugins.none": "No plugin is installed.",
  "botPlugins.install": "Install plugin",
  "botPlugins.unsupported":
    "This bot's cluster takes no workspace plugins yet: its definitions are not known to be of interface 1 release 0.15.0 or later.",
  "botPlugins.installTitle": "Install a plugin",
  "botPlugins.choose": "Plugin",
  "botPlugins.choosePlaceholder": "Pick from the list",
  "botPlugins.reference": "Or an OCI reference",
  "botPlugins.referenceHint":
    "A built plugin, such as ghcr.io/acme/plugins/terraform",
  "botPlugins.loadVersions": "Show versions",
  "botPlugins.version": "Version",
  "botPlugins.stale":
    "The registry could not be reached; these versions may be out of date.",
  "botPlugins.option": "Option {name}",
  "botPlugins.save": "Install",
  "botPlugins.cancel": "Cancel",
  "botPlugins.changeVersion": "Change version",
  "botPlugins.saveVersion": "Use this version",
  "botPlugins.remove": "Remove",
  "botPlugins.enabled": "On or off",
  "botPlugins.included": "Included by default",
  "botPlugins.state.Pulling": "Pulling",
  "botPlugins.state.Applied": "On",
  "botPlugins.state.Disabled": "Off",
  "botPlugins.state.RestartRequired": "Restart needed",
  "botPlugins.state.Failed": "Failed",
  "botPlugins.state.failedBecause": "Failed: {reason}",
  "botPlugins.state.applying": "Applying",
  "botPlugins.restartNotice":
    "The workspace needs a short restart. What is on its disk stays.",
  "botPlugins.restartNow": "Restart now",
  "botPlugins.restartAsked": "Restart asked; the workspace restarts shortly.",
} as const;
