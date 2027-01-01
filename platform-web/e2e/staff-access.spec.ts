import { expectHydrated } from "./axe";
import { expect, test } from "./fixtures";

// The stack names no account of garam's staff, as most servers do not.
test("a server that offers garam's staff no access speaks of none to an owner", async ({
  page,
  signedIn,
}) => {
  await page.goto(`/console/orgs/${signedIn.orgSlug}/settings`);
  await expectHydrated(page);
  await expect(
    page.getByRole("link", { name: "Open company data" }),
  ).toBeVisible();
  await expect(page.getByText(/garam staff/i)).toHaveCount(0);

  await page.goto(`/console/orgs/${signedIn.orgSlug}/settings/staff`);
  await expect(
    page.getByRole("heading", { level: 1, name: "Page not found" }),
  ).toBeVisible();
});
