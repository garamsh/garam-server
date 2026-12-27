import type { MessageKey } from "@/lib/messages";

// In the order they are told apart: each later name appears in the
// user agent of an earlier one too.
const BROWSERS: [RegExp, MessageKey][] = [
  [/\bEdg(e|A|iOS)?\//, "sessions.browser.edge"],
  [/\bOPR\//, "sessions.browser.opera"],
  [/\b(Firefox|FxiOS)\//, "sessions.browser.firefox"],
  [/\b(Chrome|CriOS)\//, "sessions.browser.chrome"],
  [/\bVersion\/\S+ .*Safari\//, "sessions.browser.safari"],
];

const SYSTEMS: [RegExp, MessageKey][] = [
  [/\bAndroid\b/, "sessions.os.android"],
  [/\biPhone\b/, "sessions.os.iphone"],
  [/\biPad\b/, "sessions.os.ipad"],
  [/\bWindows\b/, "sessions.os.windows"],
  [/\bMac OS X\b/, "sessions.os.mac"],
  [/\bLinux\b/, "sessions.os.linux"],
];

/**
 * The words for the browser and the system a user agent names, or null
 * where either is not one of those known: no name is made up.
 */
export function deviceWords(
  agent: string,
): { browser: MessageKey; os: MessageKey } | null {
  const browser = BROWSERS.find(([pattern]) => pattern.test(agent))?.[1];
  const os = SYSTEMS.find(([pattern]) => pattern.test(agent))?.[1];
  return browser && os ? { browser, os } : null;
}
