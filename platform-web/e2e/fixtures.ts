import {
  test as base,
  expect,
  type BrowserContext,
  type Page,
} from "@playwright/test";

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
  await context.addCookies([
    {
      name: "garam_session",
      value: session,
      url: consoleURL ?? "http://console.garam.localhost:3000",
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
  signedIn: async ({ context, baseURL }, provide) => {
    const seed = await seedSignedInOrg();
    await holdSession(context, baseURL, seed.sessionToken);
    await provide(seed);
  },
});

export { expect };
