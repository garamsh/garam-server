// The words of an organization's plugin registry credentials in its
// settings (garam-server#35, ADR 0335), in English. Merged into `en` in
// en.ts.
export const pluginRegistriesEn = {
  "pluginRegistries.title": "Plugin registries",
  "pluginRegistries.description":
    "The registries your organization's plugins are read from. A registry with a credential is read with it, and only to read your plugins from that host; any other is read anonymously. garam seals what you enter at once and never shows it again.",
  "pluginRegistries.none": "No registry yet.",
  "pluginRegistries.set": "Credential set",
  "pluginRegistries.notSet": "Read anonymously",
  "pluginRegistries.unread":
    "garam could not read the plugin registries, or keeps no credential for them here.",
  "pluginRegistries.remove": "Remove credential",
  "pluginRegistries.removing": "Removing…",
  "pluginRegistries.removeLabel": "Remove the credential for {host}",
  "pluginRegistries.formTitle": "Set a credential",
  "pluginRegistries.host": "Registry host",
  "pluginRegistries.hostHint":
    "As a plugin's OCI reference names it, such as ghcr.io or registry.example.com:5000. A credential already set for it is replaced.",
  "pluginRegistries.username": "User name",
  "pluginRegistries.usernameHint":
    "A registry that takes a token alone takes any user name.",
  "pluginRegistries.password": "Password or token",
  "pluginRegistries.passwordHint":
    "Sent once with the form; garam never shows it again.",
  "pluginRegistries.save": "Save credential",
  "pluginRegistries.saving": "Sealing…",
  "pluginRegistries.saved": "The credential for {host} is sealed.",
  "pluginRegistries.invalid":
    "Give the registry's host, with its port where it has one, a user name and a password or token.",
} as const;
