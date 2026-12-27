import { test as base, expect, type BrowserContext } from "@playwright/test";

import { watchPolicy } from "./csp";
import { seedSignedInOrg, type Seed } from "./seed";

/** Where the console is served, beside the site this suite drives. */
export const CONSOLE_URL =
  process.env.GARAM_E2E_CONSOLE_URL ?? "http://console.garam.localhost:3000";

/**
 * The router's own try, after a password sign-in, at the address on
 * another origin the sign-in leads to: it fetches it, which the policy
 * refuses as the other origin's CORS would, and then loads it as a page.
 */
export const FETCHED_ON_THE_WAY_OUT =
  /^Connecting to 'http:\/\/(console\.garam\.localhost:\d+|127\.0\.0\.1:\d+)\//;

/**
 * Plants `session` on the site's host alone, as a sign-in here plants
 * it: the cookie is host-only (ADR-0131), and the console is handed a
 * session of its own.
 */
export async function holdSession(
  context: BrowserContext,
  siteURL: string,
  session: string,
): Promise<void> {
  await context.addCookies([
    {
      name: "garam_session",
      value: session,
      url: siteURL,
      httpOnly: true,
      sameSite: "Lax",
    },
  ]);
}

/**
 * `signedIn` gives a test a freshly seeded organization and a browser
 * context already carrying its owner's session cookie. Each test seeds
 * its own organization, so specs never contend over shared rows.
 */
export const test = base.extend<{
  signedIn: Seed;
  policy: void;
  expectedRefusal: RegExp | undefined;
}>({
  // A policy refusal a test brings about and knows of.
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
  signedIn: async ({ context, baseURL }, provide) => {
    const seed = await seedSignedInOrg();
    await holdSession(context, baseURL!, seed.sessionToken);
    await provide(seed);
  },
});

export { expect };
