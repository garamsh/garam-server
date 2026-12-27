import { randomBytes } from "node:crypto";

import { expect, test as base, type Page } from "@playwright/test";

import { axeViolations } from "./axe";
import { CONSOLE_URL } from "./fixtures";
import { mailedCode } from "./mailbox";

const IN_THE_CONSOLE = new RegExp(`^${CONSOLE_URL}/console`, "u");

/**
 * Each test asks for its codes as a client of its own, since the api
 * bounds how many one client asks for in an hour (garam ADR-0421) and
 * a run on one machine is one client. The address is of the range kept
 * for documentation, and the api takes it from the site, a proxy it
 * trusts.
 */
const test = base.extend({
  extraHTTPHeaders: async ({}, provide) => {
    const [a, b] = [randomBytes(2), randomBytes(2)].map((part) =>
      part.toString("hex"),
    );
    await provide({ "X-Forwarded-For": `2001:db8:${a}:${b}::1` });
  },
});

type Person = { email: string; password: string };

/** An address and a password no other test uses. */
function newPerson(): Person {
  const suffix = randomBytes(6).toString("hex");
  return {
    email: `e2e-${suffix}@garam.example`,
    password: `pw-${randomBytes(16).toString("hex")}`,
  };
}

/** Fills `/register` and the mailed code, up to the button that spends it. */
async function fillRegistration(page: Page, person: Person, nth: number) {
  await page.goto("/register");
  await page.getByLabel("Email", { exact: true }).fill(person.email);
  await page.getByLabel("Password", { exact: true }).fill(person.password);
  await page.getByLabel("Name", { exact: true }).fill("Ada");
  await page.getByLabel("I am 14 or older").check();
  await page.getByLabel("I agree to the Terms of Service").check();
  await page.getByRole("button", { name: "Create account" }).click();
  await page
    .getByLabel("Code", { exact: true })
    .fill(await mailedCode(page.request, person.email, nth));
}

/** Signs `person` up and lands on the console. */
async function signUp(page: Page, person: Person) {
  await fillRegistration(page, person, 1);
  await page.getByRole("button", { name: "Confirm" }).click();
  await expect(page).toHaveURL(IN_THE_CONSOLE);
}

/** Sends `/login` what `person` signs in with. */
async function signIn(page: Page, person: Person) {
  await page.goto("/login");
  await page.getByLabel("Email or username").fill(person.email);
  await page.getByLabel("Password", { exact: true }).fill(person.password);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
}

test.describe("email accounts", () => {
  test("signs up by a mailed code and in again by the password", async ({
    page,
    browser,
    baseURL,
  }) => {
    const person = newPerson();
    const urls: string[] = [];
    page.on("request", (request) => urls.push(request.url()));

    await signUp(page, person);

    const context = await browser.newContext({ baseURL });
    const another = await context.newPage();
    await signIn(another, person);
    await expect(another).toHaveURL(IN_THE_CONSOLE);
    await context.close();

    // Neither the address nor the password was in a URL.
    expect(urls.length).toBeGreaterThan(0);
    const said = urls.map((url) => decodeURIComponent(url));
    expect(
      said.filter(
        (url) => url.includes(person.email) || url.includes(person.password),
      ),
    ).toEqual([]);
  });

  test("lists the ways of the account, and keeps its only one", async ({
    page,
  }) => {
    await signUp(page, newPerson());

    // Where a way is connected and disconnected from.
    await page.goto(`${CONSOLE_URL}/console/settings/profile`);
    const ways = page.getByRole("region", { name: "Sign-in methods" });
    // A way the account holds says when it was added.
    const held = ways.getByRole("listitem").filter({ hasText: "Added" });
    await expect(held).toHaveCount(1);
    await expect(held).toContainText("Email and password");
    await expect(ways.getByRole("link", { name: "Disconnect" })).toHaveCount(0);
    expect(await axeViolations(page)).toEqual([]);
  });

  test("replaces a forgotten password by a mailed code", async ({
    page,
    browser,
    baseURL,
  }) => {
    const person = newPerson();
    await signUp(page, person);
    const changed = { ...person, password: newPerson().password };

    const context = await browser.newContext({ baseURL });
    const forgot = await context.newPage();
    await forgot.goto("/login");
    await forgot.getByRole("button", { name: "Forgot your password?" }).click();
    await forgot.getByLabel("Email", { exact: true }).fill(person.email);
    await forgot.getByRole("button", { name: "Send code" }).click();
    await forgot
      .getByLabel("Code", { exact: true })
      .fill(await mailedCode(forgot.request, person.email, 2));
    await forgot
      .getByLabel("New password", { exact: true })
      .fill(changed.password);
    await forgot
      .getByRole("button", { name: "Change password and sign in" })
      .click();
    await expect(forgot).toHaveURL(IN_THE_CONSOLE);
    await context.close();

    const later = await browser.newContext({ baseURL });
    const signingIn = await later.newPage();
    await signIn(signingIn, person);
    await expect(
      signingIn.getByText("That email and password do not match an account."),
    ).toBeVisible();
    await signIn(signingIn, changed);
    await expect(signingIn).toHaveURL(IN_THE_CONSOLE);
    await later.close();
  });

  test("asks before it changes the password of an account that is there", async ({
    page,
    browser,
    baseURL,
  }) => {
    const person = newPerson();
    await signUp(page, person);

    const context = await browser.newContext({ baseURL });
    const again = await context.newPage();
    const other = { ...person, password: newPerson().password };
    await fillRegistration(again, other, 2);
    await again.getByRole("button", { name: "Confirm" }).click();
    await expect(
      again.getByRole("heading", { name: "You already have an account" }),
    ).toBeVisible();
    await again.getByRole("button", { name: "Cancel" }).click();

    // Nothing changed: the first password still signs in.
    await signIn(again, person);
    await expect(again).toHaveURL(IN_THE_CONSOLE);
    await context.close();
  });
});
