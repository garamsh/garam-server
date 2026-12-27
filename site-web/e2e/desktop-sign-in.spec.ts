import { createHash, randomBytes } from "node:crypto";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";

import type { Page } from "@playwright/test";

import { expect, FETCHED_ON_THE_WAY_OUT, test } from "./fixtures";

// The desktop app signs in through this site: it opens the issuer's
// authorization request and listens on a loopback port of its own for
// the code (garam ADR-0340). The stack registers it as `desktop`.

let app: Server;
let callback: string;

test.beforeAll(async () => {
  app = createServer((_request, response) => {
    response.setHeader("content-type", "text/plain");
    response.end("signed in");
  });
  await new Promise<void>((done) => app.listen(0, "127.0.0.1", done));
  callback = `http://127.0.0.1:${(app.address() as AddressInfo).port}/callback`;
});

test.afterAll(async () => {
  await new Promise((done) => app.close(done));
});

/** The parameters of the app's authorization request, as it makes one. */
const request = () => ({
  client_id: "desktop",
  redirect_uri: callback,
  response_type: "code",
  scope: "openid",
  state: randomBytes(8).toString("hex"),
  code_challenge: createHash("sha256")
    .update(randomBytes(32))
    .digest("base64url"),
  code_challenge_method: "S256",
});

async function expectCode(page: Page) {
  await expect(page).toHaveURL(/^http:\/\/127\.0\.0\.1:\d+\/callback\?.*code=/);
}

test.describe("by password", () => {
  test.use({ expectedRefusal: FETCHED_ON_THE_WAY_OUT });

  test("a sign-in comes back to the desktop app", async ({ page }) => {
    const username = `desk-${randomBytes(6).toString("hex")}`;
    const password = `pw-${randomBytes(16).toString("hex")}`;
    const registered = await page.request.post(
      "/api/v1/auth/password/register",
      {
        data: { username, password, ageConfirmed: true },
      },
    );
    expect(registered.ok()).toBe(true);
    await page.context().clearCookies();

    await page.goto(`/api/oauth/authorize?${new URLSearchParams(request())}`);
    await page.getByLabel("Username").fill(username);
    await page.getByLabel("Password", { exact: true }).fill(password);
    await page.getByRole("button", { name: "Sign in" }).click();

    await expectCode(page);
  });
});

// A provider's button is a form, and someone its provider already knows
// is sent through to the app with no screen between: the browser holds
// every one of those redirects to the page's `form-action`. This stack
// registers no provider, so the form here asks the issuer itself.
test("a form sent from the sign-in page reaches the desktop app", async ({
  page,
  signedIn,
}) => {
  expect(signedIn.sessionToken).not.toBe("");
  await page.goto("/login?again=1");

  await page.evaluate((parameters) => {
    const form = document.createElement("form");
    form.action = "/api/oauth/authorize";
    for (const [name, value] of Object.entries(parameters)) {
      const field = document.createElement("input");
      field.type = "hidden";
      field.name = name;
      field.value = value;
      form.append(field);
    }
    document.body.append(form);
    form.submit();
  }, request());

  await expectCode(page);
});
