import { randomBytes } from "node:crypto";

import type { Browser, Page } from "@playwright/test";

import { CONSOLE_URL, expect, FETCHED_ON_THE_WAY_OUT, test } from "./fixtures";

/**
 * A password no other value in this suite carries, so a URL holding it
 * holds it because something put it there.
 */
function newPassword(): string {
  return `pw-${randomBytes(16).toString("hex")}`;
}

/**
 * Creates an invitation as the organization's owner and answers with
 * the token its link carries — what a person registering is holding.
 * The console's own suite drives the dialog that does this; here it is
 * the request that dialog sends.
 */
async function invitationToken(page: Page, orgSlug: string): Promise<string> {
  const response = await page.request.post(
    `/api/v1/orgs/${orgSlug}/invitations`,
    {
      data: { role: "member" },
    },
  );
  expect(response.status()).toBe(201);
  const { token } = (await response.json()) as { token: string };
  expect(token).not.toBe("");
  return token;
}

/**
 * Registers an account in a browser holding no session, from the login
 * page an invitation link sends a signed-out visitor to, by its
 * "Create an account" link, which carries the invitation on. The form
 * asks for no token: the page holds it. Registering lands in the
 * organization the invitation named, on the console's origin: the
 * session the site was handed reaches it (ADR-0131).
 */
async function registerAccount(
  browser: Browser,
  baseURL: string | undefined,
  credential: {
    token: string;
    username: string;
    password: string;
    orgSlug: string;
  },
  urls: string[],
): Promise<void> {
  const context = await browser.newContext({ baseURL });
  const page = await context.newPage();
  page.on("request", (request) => urls.push(request.url()));

  // The invitation link's own path, as the console sends a visitor it
  // finds signed out to the login page with it.
  const invitation = `/console/invitations/${credential.token}`;
  await page.goto(`/login?next=${encodeURIComponent(invitation)}`);
  await page.getByRole("link", { name: "Create an account" }).click();
  await expect(page).toHaveURL(/\/register\?next=/u);

  await page.getByLabel("Username").fill(credential.username);
  await page.getByLabel("Password", { exact: true }).fill(credential.password);
  await page.getByLabel("I am 14 or older").check();
  await page.getByLabel("I agree to the Terms of Service").check();
  await page.getByRole("button", { name: "Create account" }).click();

  await expect(page).toHaveURL(
    `${CONSOLE_URL}/console/chat?org=${credential.orgSlug}`,
  );
  await context.close();
}

test.describe("password accounts", () => {
  test.use({ expectedRefusal: FETCHED_ON_THE_WAY_OUT });

  test("registers from an invitation and signs in again with the password", async ({
    page,
    browser,
    baseURL,
    signedIn,
  }) => {
    const token = await invitationToken(page, signedIn.orgSlug);
    // The org's own slug: unique to this test, and a username the
    // character rule accepts. The account it signs in to is not the
    // seeded user of the same suffix, whose identifier is no username's.
    const username = signedIn.orgSlug;
    const password = newPassword();
    const urls: string[] = [];

    await registerAccount(
      browser,
      baseURL,
      { token, username, password, orgSlug: signedIn.orgSlug },
      urls,
    );
    // What the filter at the end of this test rests on. `[].filter()`
    // is `[]`, so a listener attached to the wrong page or detached
    // before the first request passes it with full force; the two
    // counts here say each browser's listener collected something.
    const afterRegistering = urls.length;
    expect(afterRegistering).toBeGreaterThan(0);

    // A second browser, holding nothing the first one left behind.
    const context = await browser.newContext({ baseURL });
    const signingIn = await context.newPage();
    signingIn.on("request", (request) => urls.push(request.url()));

    await signingIn.goto("/login");
    await signingIn.getByLabel("Username").fill(username);
    await signingIn.getByLabel("Password", { exact: true }).fill(password);
    await signingIn.getByRole("button", { name: "Sign in" }).click();

    // Signed in on the site, and shown the console on its own host
    // without a second sign-in: the console signed in as the issuer's
    // web client, and the issuer answered it from the site's sign-in
    // (garam ADR-0340).
    // The one organization they belong to, which has nothing on its
    // Home yet, so it opens on Chat (ADR-0455).
    await expect(signingIn).toHaveURL(
      `${CONSOLE_URL}/console/chat?org=${signedIn.orgSlug}`,
    );
    // Each host holds its own host-only cookie, and they differ: the
    // console's is the one its code opened, not the site's carried
    // across.
    const held = (await context.cookies()).filter(
      (cookie) => cookie.name === "garam_session",
    );
    expect(held.map((cookie) => cookie.domain).sort()).toEqual(
      [
        new URL(baseURL ?? "http://garam.localhost:3001").hostname,
        new URL(CONSOLE_URL).hostname,
      ].sort(),
    );
    expect(new Set(held.map((cookie) => cookie.value)).size).toBe(2);
    // The membership the invitation named, held by the account the
    // password signed in as: the console's shell names the organization
    // it opened on, out of the ones the account belongs to.
    await expect(
      signingIn.getByRole("button", {
        name: `${signedIn.orgName}, switch organization`,
      }),
    ).toBeVisible();
    // A member with no bot yet: the chat screen drew, rather than the
    // shell around nothing.
    await expect(
      signingIn.getByRole("main").getByRole("link", { name: "New bot" }),
    ).toBeVisible();

    // The password travelled in a body. No request either browser made
    // carries it in a URL, so none of it reached a query string, a GET,
    // or anything that logs a URL.
    expect(urls.length).toBeGreaterThan(afterRegistering);
    expect(urls.filter((url) => url.includes(password))).toEqual([]);
    expect(signingIn.url()).not.toContain(password);

    await context.close();
  });

  test("registers without an invitation into no organization", async ({
    browser,
    baseURL,
  }) => {
    // Anyone may register (ADR-0353); the name is this run's own.
    const username = `open-${randomBytes(6).toString("hex")}`;
    const context = await browser.newContext({ baseURL });
    const page = await context.newPage();

    await page.goto("/login");
    await page.getByRole("link", { name: "Create an account" }).click();
    await expect(page).toHaveURL("/register");
    await expect(page.getByLabel("Invitation token")).toHaveCount(0);
    await page.getByLabel("Username").fill(username);
    await page.getByLabel("Password", { exact: true }).fill(newPassword());
    await page.getByRole("button", { name: "Create account" }).click();
    // Nothing is sent until the age is confirmed.
    await expect(page.getByLabel("I am 14 or older")).toBeFocused();
    await expect(page).toHaveURL("/register");
    await page.getByLabel("I am 14 or older").check();
    await page.getByLabel("I agree to the Terms of Service").check();
    await page.getByRole("button", { name: "Create account" }).click();

    // Signed in, on the console, in no organization yet.
    await expect(page).toHaveURL(new RegExp(`^${CONSOLE_URL}/console`, "u"));
    await context.close();
  });

  test("refuses a wrong password and an unknown username with one message", async ({
    page,
    browser,
    baseURL,
    signedIn,
  }) => {
    const token = await invitationToken(page, signedIn.orgSlug);
    const username = signedIn.orgSlug;

    await registerAccount(
      browser,
      baseURL,
      {
        token,
        username,
        password: newPassword(),
        orgSlug: signedIn.orgSlug,
      },
      [],
    );

    const context = await browser.newContext({ baseURL });
    const refused = await context.newPage();
    // One wrong password for both attempts, so what differs between
    // them is only whether an account holds the username.
    const wrong = newPassword();

    // Located by its text rather than by its `alert` role, which
    // Next.js's route announcer also carries.
    const refusal = refused.getByText(
      "That username and password do not match an account.",
      { exact: true },
    );

    await refused.goto("/login");
    await refused.getByLabel("Username").fill(username);
    await refused.getByLabel("Password", { exact: true }).fill(wrong);
    await refused.getByRole("button", { name: "Sign in" }).click();
    await expect(refusal).toBeVisible();
    const wrongPassword = await refused.locator("form").innerText();

    await refused.goto("/login");
    await refused.getByLabel("Username").fill(`${username}-nobody`);
    await refused.getByLabel("Password", { exact: true }).fill(wrong);
    await refused.getByRole("button", { name: "Sign in" }).click();
    await expect(refusal).toBeVisible();
    const unknownUsername = await refused.locator("form").innerText();

    // The two renders are the same render: garam refuses them
    // identically and the site adds nothing that tells them apart
    // (ADR-0041).
    expect(wrongPassword).toBe(unknownUsername);

    await context.close();
  });
});
