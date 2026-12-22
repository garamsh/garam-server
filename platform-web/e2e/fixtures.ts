import {
  test as base,
  expect,
  type BrowserContext,
  type Page,
} from "@playwright/test";

import { TIME_ZONE_COOKIE } from "../src/lib/time-zone";
import { seedSignedInOrg, type Seed } from "./seed";

/** Where the site is served, beside the console this suite drives. */
export const SITE_URL =
  process.env.GARAM_E2E_SITE_URL ?? "http://garam.localhost:3001";

/**
 * Plants `session` on the console's host alone, as the sign-in's
 * callback plants it: the cookie is host-only (ADR-0131), so the site
 * never reads it.
 *
 * The browser's time zone goes with it, as a visit before this one
 * leaves it. Without it the console writes the cookie once its shell
 * has hydrated and draws the page again (`TimeZoneSync`), which closes
 * a dialog a test has opened from a table's row by then.
 */
export async function holdSession(
  context: BrowserContext,
  consoleURL: string | undefined,
  session: string,
): Promise<void> {
  const url = consoleURL ?? "http://console.garam.localhost:3000";
  await context.addCookies([
    {
      name: "garam_session",
      value: session,
      url,
      httpOnly: true,
      sameSite: "Lax",
    },
    {
      name: TIME_ZONE_COOKIE,
      // No project sets `timezoneId`, so the browser's is this process's.
      value: encodeURIComponent(
        Intl.DateTimeFormat().resolvedOptions().timeZone,
      ),
      url,
      sameSite: "Lax",
    },
  ]);
}

/**
 * `signedIn` gives a test a freshly seeded organization and a browser
 * context already carrying its session cookie. Each test seeds its own
 * organization, so specs never contend over shared rows.
 */
/**
 * Expects the site's sign-in, continuing to the console's authorization
 * request, which carries `path` as where the visitor was going (garam
 * ADR-0340): the issuer found no one signed in on the site.
 */
export async function expectSignInContinuing(
  page: Page,
  path: string,
): Promise<void> {
  await expect(page).toHaveURL(new RegExp(`^${SITE_URL}/login\\?continue=`));
  const continueTo = new URL(page.url()).searchParams.get("continue") ?? "";
  expect(continueTo).toMatch(/^\/api\/oauth\/authorize\?/);
  const query = new URLSearchParams(continueTo.slice(continueTo.indexOf("?")));
  expect(query.get("client_id")).toBe("console");
  expect(query.get("next")).toBe(path);
}

export const test = base.extend<{ signedIn: Seed }>({
  // A page the server streams arrives with its suspended parts in a
  // hidden `<div id="S:n">` at the end of the body, and a script moves
  // each into place once it has run. `goto` resolves before that: for
  // a moment the text on screen is in the document twice, which a
  // strict locator reports as two elements, and for another moment
  // only the hidden copy holds it. A navigation is finished when no
  // part is left holding text, so `goto` waits for that. A part with
  // no text stays in the body, as it does on a page not found.
  page: async ({ page }, provide) => {
    const goto = page.goto.bind(page);
    page.goto = async (url, options) => {
      const response = await goto(url, options);
      await page.waitForFunction(() =>
        Array.from(document.querySelectorAll('div[hidden][id^="S:"]')).every(
          (part) => (part.textContent ?? "").trim() === "",
        ),
      );
      return response;
    };
    await provide(page);
  },
  signedIn: async ({ context, baseURL }, provide) => {
    const seed = await seedSignedInOrg();
    await holdSession(context, baseURL, seed.sessionToken);
    await provide(seed);
  },
});

export { expect };
