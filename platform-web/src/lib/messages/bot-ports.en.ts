// The words of an org bot's workspace ports and their preview
// (garam#3010, garam root ADR-0343), in English. Merged into `en` in
// en.ts.
export const botPortsEn = {
  "botPorts.title": "Ports",
  "botPorts.description":
    "Open a port the bot listens on in its workspace, such as a development server, to see it in your browser. Only members who may see this bot can open its preview.",
  "botPorts.workspace": "Workspace",
  "botPorts.workspaceHint": "The workspace's name, such as main",
  "botPorts.show": "Show ports",
  "botPorts.none": "No port is open in this workspace.",
  "botPorts.port": "Port",
  "botPorts.open": "Open port",
  "botPorts.close": "Close",
  "botPorts.preview": "Open preview",
  "botPorts.noAddress": "No preview address",
  "botPorts.unreachable":
    "garam or the bot's cluster cannot be reached now. The cluster connects again by itself; try again in a moment.",
  "botPorts.unconfigured": "This garam serves no preview.",
} as const;
