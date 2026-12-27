import type { Page } from "@playwright/test";

import { expectHydrated } from "./axe";
import {
  FETCHED_ON_THE_WAY_OUT,
  SITE_URL,
  expect,
  expectSignInContinuing,
  holdSession,
  test,
} from "./fixtures";

/**
 * Adds the session cookie the way the fixture does, at the origin the
 * run is against. A cookie set on another origin is never sent, and the
 * app answers that exactly as it answers a session it has revoked.
 */
async function addSessionCookie(
  page: Page,
  baseURL: string | undefined,
  token: string,
): Promise<void> {
  await holdSession(page.context(), baseURL, token);
}

// The organization's home, or its chat where the home holds nothing.
function opened(org: string): RegExp {
  return new RegExp(`/console/(orgs/${org}$|chat\\?org=${org})`);
}

test.describe("signed in", () => {
  test.use({ expectedRefusal: FETCHED_ON_THE_WAY_OUT });

  test("lists the caller's organizations", async ({ page, signedIn }) => {
    await page.goto("/console/orgs");

    await expect(
      page.getByRole("heading", { name: "Organizations", exact: true }),
    ).toBeVisible();
    // Substring on purpose: the card link's accessible name carries the
    // org's slug beside its name, so the assertion asks only that the
    // org appears in the list.
    await expect(
      page.getByRole("main").getByRole("link", { name: signedIn.orgName }),
    ).toBeVisible();
    // The account button names the caller by its title; its face holds
    // the initials alone.
    await expect(
      page.getByRole("button", { name: "Your account" }),
    ).toHaveAttribute("title", signedIn.nickname);
  });

  test("opens an organization on Chat when nothing is today's", async ({
    page,
    signedIn,
  }) => {
    await page.goto("/console/orgs");
    await page
      .getByRole("main")
      .getByRole("link", { name: signedIn.orgName })
      .click();

    // Home holds the caller's today; with none, the organization opens
    // on Chat (ADR-0358).
    await expect(page).toHaveURL(`/console/chat?org=${signedIn.orgSlug}`);
  });

  test("moves between the organization's sections from the sidebar's menu", async ({
    page,
    signedIn,
  }) => {
    const menu = page.getByRole("list", { name: "Organization" });
    await page.goto(`/console/orgs/${signedIn.orgSlug}`);

    await menu.getByRole("link", { name: "Teams", exact: true }).click();
    await expect(page).toHaveURL(`/console/orgs/${signedIn.orgSlug}/teams`);
    await expect(
      menu.getByRole("link", { name: "Teams", exact: true }),
    ).toHaveAttribute("aria-current", "page");
    await expect(
      page.getByText(signedIn.groupName, { exact: true }),
    ).toBeVisible();
    // The menu lists no one under Teams; the people's page still marks it.
    await page.goto(`/console/orgs/${signedIn.orgSlug}/people`);
    await expect(
      menu.getByRole("link", { name: "Teams", exact: true }),
    ).toHaveAttribute("aria-current", "page");
    await expect(
      page.getByRole("link", { name: signedIn.nickname, exact: true }),
    ).toBeVisible();

    // The settings take the menu's place, and list the organization's
    // screens. Projects has no row of its own: its page marks
    // Permissions.
    await page.getByRole("button", { name: "Settings", exact: true }).click();
    const settings = page.getByRole("list", { name: "Organization settings" });
    await settings
      .getByRole("link", { name: "Permissions", exact: true })
      .click();
    await expect(page).toHaveURL(
      `/console/orgs/${signedIn.orgSlug}/permissions`,
    );
    await page.goto(`/console/orgs/${signedIn.orgSlug}/projects/frontend`);
    await expect(
      settings.getByRole("link", { name: "Permissions", exact: true }),
    ).toHaveAttribute("aria-current", "page");
  });

  test("finds a page from the sidebar's search by keyboard", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}`);
    await expectHydrated(page);

    await page.getByRole("button", { name: /^Find/ }).click();
    // The palette loads on first open, so keys typed before its field is
    // on screen would go to the page and be lost.
    const palette = page.getByRole("dialog", { name: "Search or jump to" });
    await expect(palette.getByRole("combobox")).toBeFocused();
    // The organization's settings are found under the names their menu
    // has, and the address still finds the first of them.
    await page.keyboard.type("Settings");
    await expect(palette.getByRole("option", { selected: true })).toHaveText(
      "General",
    );
    await page.keyboard.press("Enter");

    await expect(page).toHaveURL(`/console/orgs/${signedIn.orgSlug}/settings`);
  });

  test("switches organizations from the top of the sidebar", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}/teams`);

    await page
      .getByRole("button", {
        name: `${signedIn.orgName}, switch organization`,
      })
      .click();
    await expect(
      page.getByRole("menuitem", { name: signedIn.orgName }),
    ).toHaveAttribute("aria-current", "true");
    await page.getByRole("menuitem", { name: "New organization" }).click();

    await expect(page).toHaveURL("/console/orgs");
  });

  test("lands in the only organization from the post-login redirect target", async ({
    page,
    signedIn,
  }) => {
    expect(signedIn.orgSlug).toBeTruthy();

    // The backend redirects to `/console` after the OAuth callback.
    await page.goto("/console");

    await expect(page).toHaveURL(opened(signedIn.orgSlug));
  });

  test("skips the login page once signed in", async ({ page, signedIn }) => {
    // The console's old `/login` forwards to the site's, which reads the
    // site's own cookie (ADR-0131): a sign-in held there is what skips
    // the page and hands the visitor back here.
    await holdSession(page.context(), SITE_URL, signedIn.sessionToken);

    await page.goto("/login");

    await expect(page).toHaveURL(opened(signedIn.orgSlug));
  });

  test("signs out back to the site's login page", async ({
    page,
    baseURL,
    signedIn,
  }) => {
    // The control for the revoked session below: the same token, added
    // by the same call at the same origin, while the session is still
    // live. Without it the redirect to /login afterwards is what a
    // cookie that never reached the app looks like.
    await page.context().clearCookies();
    await addSessionCookie(page, baseURL, signedIn.sessionToken);
    await page.goto("/console/orgs");
    await expect(page).toHaveURL("/console/orgs");

    await page.getByRole("button", { name: "Your account" }).click();
    await page.getByRole("menuitem", { name: "Sign out" }).click();

    // Sign-in is the site's (ADR-0131), on its own origin.
    await expect(page).toHaveURL(`${SITE_URL}/login`);
    // The heading rather than a provider button: which buttons the page
    // offers is the backend's answer (ADR-0010), and this stack
    // registers no provider.
    await expect(
      page.getByRole("heading", { name: "Sign in to garam", exact: true }),
    ).toBeVisible();

    // The session is revoked server-side, not merely dropped by the
    // browser: replacing the cookie does not get back in.
    // The rejected session is sent to sign in carrying where it was.
    await addSessionCookie(page, baseURL, signedIn.sessionToken);
    await page.goto("/console/orgs");
    await expectSignInContinuing(page, "/console/orgs");
  });

  test("signs in through the site's sign-in, and signing out ends it there too", async ({
    page,
    baseURL,
    signedIn,
  }) => {
    // Signed in on the site alone: the console holds nothing yet.
    await page.context().clearCookies();
    await holdSession(page.context(), SITE_URL, signedIn.sessionToken);

    await page.goto("/console/orgs");

    // No second sign-in: the issuer answered the console's
    // authorization request from the site's sign-in, and the code it
    // issued opened a session of the console's own (garam ADR-0340),
    // host-only to it and not the site's.
    await expect(page).toHaveURL("/console/orgs");
    const consoleHost = new URL(baseURL ?? page.url()).hostname;
    const handed = (await page.context().cookies()).find(
      (cookie) =>
        cookie.name === "garam_session" && cookie.domain === consoleHost,
    );
    expect(handed?.value).toBeTruthy();
    expect(handed?.value).not.toBe(signedIn.sessionToken);

    await page.getByRole("button", { name: "Your account" }).click();
    await page.getByRole("menuitem", { name: "Sign out" }).click();
    await expect(page).toHaveURL(`${SITE_URL}/login`);

    // The site's cookie is still in the browser, but the sign-in it
    // names ended with the console's: the issuer finds no one signed
    // in and sends the visitor to sign in again, continuing to the
    // console's authorization request.
    await page.goto("/console/orgs");
    await expectSignInContinuing(page, "/console/orgs");
  });
});
