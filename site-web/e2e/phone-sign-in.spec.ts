import { createHash, randomBytes } from "node:crypto";

import type { Page } from "@playwright/test";

import { expect, FETCHED_ON_THE_WAY_OUT, test } from "./fixtures";

// The phone app signs in at an address of its own scheme, which another
// app on a phone could claim, so the person says yes on this site before
// a code is made (ADR-0451). The stack registers it as `mobile`. No
// browser here opens that scheme, so the answer's redirect is read off
// the response.

const CALLBACK = "sh.garam.mobile:/oauth/callback";

/** The app's authorization request, as it makes one. */
const request = () =>
  new URLSearchParams({
    client_id: "mobile",
    redirect_uri: CALLBACK,
    response_type: "code",
    scope: "openid",
    state: randomBytes(8).toString("hex"),
    code_challenge: createHash("sha256")
      .update(randomBytes(32))
      .digest("base64url"),
    code_challenge_method: "S256",
  });

const question = (page: Page) =>
  page.getByRole("heading", { name: "Sign in to the phone app?" });

/** Presses `name` and answers where the issuer sends the browser. */
async function answer(page: Page, name: "Sign in" | "Cancel") {
  const answered = page.waitForResponse(
    (response) =>
      response.request().method() === "POST" &&
      new URL(response.url()).pathname === "/api/oauth/authorize",
  );
  await page.getByRole("button", { name, exact: true }).click();
  const response = await answered;
  expect(response.status()).toBe(303);
  return new URL(response.headers()["location"] ?? "");
}

test("nothing reaches the phone app until the person says yes", async ({
  page,
  signedIn,
}) => {
  expect(signedIn.sessionToken).not.toBe("");
  const asked = request();
  await page.goto(`/api/oauth/authorize?${asked}`);
  await expect(page).toHaveURL(/\/oauth\/confirm\?/);
  await expect(question(page)).toBeVisible();

  // No control has the focus, so a key pressed as the page opens sends
  // nothing.
  let answers = 0;
  page.on("request", (sent) => {
    if (sent.method() === "POST") answers += 1;
  });
  expect(await page.evaluate(() => document.activeElement?.tagName)).toBe(
    "BODY",
  );
  await page.keyboard.press("Enter");
  await page.waitForTimeout(500);
  expect(answers).toBe(0);

  const to = await answer(page, "Sign in");
  expect(`${to.protocol}${to.pathname}`).toBe(CALLBACK);
  expect(to.searchParams.get("code")).toBeTruthy();
  expect(to.searchParams.get("state")).toBe(asked.get("state"));
});

test("cancelling sends the phone app a refusal and no code", async ({
  page,
  signedIn,
}) => {
  expect(signedIn.sessionToken).not.toBe("");
  await page.goto(`/api/oauth/authorize?${request()}`);
  await expect(question(page)).toBeVisible();

  const to = await answer(page, "Cancel");
  expect(to.searchParams.get("error")).toBe("access_denied");
  expect(to.searchParams.has("code")).toBe(false);
});

test.describe("by password", () => {
  test.use({ expectedRefusal: FETCHED_ON_THE_WAY_OUT });

  test("a person signed in for the phone app is still asked", async ({
    page,
  }) => {
    const username = `phone-${randomBytes(6).toString("hex")}`;
    const password = `pw-${randomBytes(16).toString("hex")}`;
    const registered = await page.request.post(
      "/api/v1/auth/password/register",
      { data: { username, password, ageConfirmed: true } },
    );
    expect(registered.ok()).toBe(true);
    await page.context().clearCookies();

    await page.goto(`/api/oauth/authorize?${request()}`);
    await page.getByLabel("Username").fill(username);
    await page.getByLabel("Password", { exact: true }).fill(password);
    await page.getByRole("button", { name: "Sign in" }).click();

    await expect(question(page)).toBeVisible();
    const to = await answer(page, "Sign in");
    expect(to.searchParams.get("code")).toBeTruthy();
  });
});
