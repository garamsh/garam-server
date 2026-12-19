// The words of an org bot's screen view (garam#2995, mvmd ADR 0122), in
// English. Merged into `en` in en.ts.
export const botScreenEn = {
  "botScreen.title": "Screen",
  "botScreen.description":
    "See the screen of this bot's workspace, which its display plugin provides. It opens to watch only; choose Operate to send your keyboard and mouse. Who may watch and who may operate are the same as for a port preview.",
  "botScreen.workspace": "Workspace",
  "botScreen.show": "View screen",
  "botScreen.operate": "Operate",
  "botScreen.watch": "Watch only",
  "botScreen.stop": "Stop",
  "botScreen.screen": "The bot's screen",
  "botScreen.refused":
    "The screen refused the connection. Only members who may see this bot can view its screen.",
  "botScreen.lost": "The connection to the screen was lost.",
  "botScreen.unreachable":
    "garam or the bot's cluster cannot be reached now. The cluster connects again by itself; try again in a moment.",
  "botScreen.unconfigured":
    "This garam serves no preview, so it shows no screen.",
} as const;
