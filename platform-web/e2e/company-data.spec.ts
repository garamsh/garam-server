import { axeViolations, expectHydrated } from "./axe";
import {
  expect,
  expectSignInContinuing,
  FETCHED_ON_THE_WAY_OUT,
  holdSession,
  test,
} from "./fixtures";
import { seedMember, signedInAgo } from "./seed";

test.use({ expectedRefusal: FETCHED_ON_THE_WAY_OUT });

test("an owner prepares and downloads the company's data, signing in again for each", async ({
  page,
  signedIn,
}) => {
  const data = `/console/orgs/${signedIn.orgSlug}/settings/data`;
  await page.goto(`/console/orgs/${signedIn.orgSlug}/settings`);
  await expectHydrated(page);
  await page.getByRole("link", { name: "Open company data" }).click();
  await expect(page).toHaveURL(data);
  const heading = page.getByRole("heading", { level: 1, name: "Company data" });
  await expect(heading).toBeVisible();
  expect(await axeViolations(page)).toEqual([]);

  // Preparing with an old sign-in goes to sign in. Signing in is not
  // driven here: the session is made a new one, and the page come back to
  // as the issuer returns to it.
  await signedInAgo(signedIn.sessionToken, 11);
  await page.getByRole("button", { name: "Prepare download" }).click();
  await expectSignInContinuing(page, `${data}?resume=prepare`);
  await signedInAgo(signedIn.sessionToken, 0);
  await page.goto(`${data}?resume=prepare`);

  // It goes on with the press, and the list is read until it is ready.
  const row = page.getByRole("listitem").filter({ hasText: "Requested by" });
  await expect(row).toHaveCount(1);
  const download = row.getByRole("link", { name: /^Download:/ });
  await expect(download).toBeVisible({ timeout: 60_000 });
  await expect(page).toHaveURL(data);

  const id = (await download.getAttribute("href"))?.split("/").at(-2);
  await signedInAgo(signedIn.sessionToken, 11);
  await download.click();
  await expectSignInContinuing(page, `${data}?resume=${id}`);
  await signedInAgo(signedIn.sessionToken, 0);
  const downloading = page.waitForEvent("download");
  await page.goto(`${data}?resume=${id}`);
  const file = await downloading;

  expect(file.suggestedFilename()).toMatch(
    /^garam-company-data-\d{4}-\d{2}-\d{2}\.zip$/,
  );
  const bytes = Buffer.concat(await (await file.createReadStream()).toArray());
  // A ZIP opens with this, and ends with its directory's end.
  expect(bytes.subarray(0, 4).toString("latin1")).toBe("PK\x03\x04");
  expect(bytes.includes("manifest.json")).toBe(true);
  expect(bytes.subarray(-22, -18).toString("latin1")).toBe("PK\x05\x06");

  await row.getByRole("button", { name: /^Delete:/ }).click();
  await page
    .getByRole("alertdialog", { name: "Delete this file?" })
    .getByRole("button", { name: "Delete", exact: true })
    .click();
  await expect(row).toContainText("Deleted on");
  await expect(download).toHaveCount(0);
});

test("who is no owner is shown nothing of it", async ({
  page,
  signedIn,
  context,
  baseURL,
}) => {
  const member = await seedMember(signedIn);
  await holdSession(context, baseURL, member.sessionToken);
  await page.goto(`/console/orgs/${signedIn.orgSlug}/settings`);
  await expect(
    page.getByRole("heading", { level: 1, name: "General" }),
  ).toBeVisible();
  await expect(page.getByText("Company data")).toHaveCount(0);

  await page.goto(`/console/orgs/${signedIn.orgSlug}/settings/data`);
  await expect(
    page.getByRole("heading", { level: 1, name: "Page not found" }),
  ).toBeVisible();
});
