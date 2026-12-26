import type { Page, Request } from "@playwright/test";

/**
 * A load made this often with something lost every time is left as it
 * is.
 */
const ATTEMPTS = 3;

/**
 * What a page cannot do without: without one of these it never
 * hydrates.
 */
const NEEDED = ["document", "script", "stylesheet"];

/**
 * Loads by `load`, and loads again where the browser itself dropped
 * part of the page. Chromium gives up what it is fetching when a
 * network interface of the machine comes or goes, a container's among
 * them, and the page then stays as the server sent it: no script of it
 * is asked for again. That is the machine's doing and none of the
 * app's, so a load is repeated for `dropped` alone, and any other
 * failure stands.
 */
export async function loadWhole<T>(
  page: Page,
  load: () => Promise<T>,
  dropped = "net::ERR_NETWORK_CHANGED",
): Promise<T> {
  for (let attempt = 1; ; attempt++) {
    let lost = false;
    const note = (request: Request) => {
      if (
        request.failure()?.errorText === dropped &&
        NEEDED.includes(request.resourceType())
      )
        lost = true;
    };
    page.on("requestfailed", note);
    try {
      const answer = await load();
      if (!lost || attempt === ATTEMPTS) return answer;
    } catch (error) {
      // The document itself was dropped, so the load never answered.
      if (attempt === ATTEMPTS || !String(error).includes(dropped)) throw error;
    } finally {
      page.off("requestfailed", note);
    }
  }
}
