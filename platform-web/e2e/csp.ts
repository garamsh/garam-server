import type { Browser, BrowserContext } from "@playwright/test";

/**
 * Gathers every line the browser writes about the Content-Security-Policy,
 * in `context` and in any context a test opens besides. `done` stops
 * watching new contexts and answers what was gathered.
 */
export function watchPolicy(browser: Browser, context: BrowserContext) {
  const violations: string[] = [];
  const watch = (watched: BrowserContext) =>
    watched.on("console", (message) => {
      if (message.text().includes("Content Security Policy")) {
        violations.push(`${message.page()?.url() ?? ""}: ${message.text()}`);
      }
    });
  watch(context);
  const open = browser.newContext.bind(browser);
  browser.newContext = async (options) => {
    const opened = await open(options);
    watch(opened);
    return opened;
  };
  return {
    violations,
    done() {
      browser.newContext = open;
    },
  };
}
