import {
  test as base,
  expect,
  type BrowserContext,
  type Page,
} from "@playwright/test";

import { expectStreamed } from "./axe";
import { watchPolicy } from "./csp";
import { loadWhole } from "./load";
import { seedSignedInOrg, type Seed } from "./seed";

/** Where the site is served, beside the console this suite drives. */
export const SITE_URL =
  process.env.GARAM_E2E_SITE_URL ?? "http://garam.localhost:3001";

/**
 * Plants `session` on the console's host alone, as the sign-in's
 * callback plants it: the cookie is host-only (ADR-0131), so the site
 * never reads it.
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
 * ADR-0340): the issuer found no one signed in on the site, or was asked
 * for a new sign-in.
 */
export async function expectSignInContinuing(
  page: Page,
  path: string,
): Promise<void> {
  await expect(page).toHaveURL(
    new RegExp(`^${SITE_URL}/login\\?(again=1&)?continue=`),
  );
  const continueTo = new URL(page.url()).searchParams.get("continue") ?? "";
  expect(continueTo).toMatch(/^\/api\/oauth\/authorize\?/);
  const query = new URLSearchParams(continueTo.slice(continueTo.indexOf("?")));
  expect(query.get("client_id")).toBe("console");
  expect(query.get("next")).toBe(path);
}

/**
 * What the policy refuses over plain HTTP as the console and the site
 * hand a person to each other: the router's own fetch of the address it
 * is about to load (ADR-0446). A test that signs in or out sets it with
 * `test.use`.
 */
export const FETCHED_ON_THE_WAY_OUT =
  /^(Connecting to '|Fetch API cannot load )http:\/\/(garam\.localhost:\d+\/login|console\.garam\.localhost:\d+\/auth\/callback)\?/;

export const test = base.extend<{
  signedIn: Seed;
  policy: void;
  expectedRefusal: RegExp | undefined;
}>({
  // A refusal a test brings about on purpose, set with `test.use`.
  expectedRefusal: [undefined, { option: true }],
  // Fails any test in whose browser the Content-Security-Policy stopped
  // something.
  policy: [
    async ({ browser, context, expectedRefusal }, provide) => {
      const watched = watchPolicy(browser, context, expectedRefusal);
      await provide();
      watched.done();
      expect(watched.violations).toEqual([]);
    },
    { auto: true },
  ],
  // `goto` and `reload` answer once the page is whole: every script
  // fetched and every streamed part in its place.
  page: async ({ page }, provide) => {
    const goto = page.goto.bind(page);
    const reload = page.reload.bind(page);
    page.goto = async (url, options) => {
      const response = await loadWhole(page, () => goto(url, options));
      await expectStreamed(page);
      return response;
    };
    page.reload = async (options) => {
      const response = await loadWhole(page, () => reload(options));
      await expectStreamed(page);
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
