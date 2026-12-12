import { axeViolations, expectHydrated } from "./axe";
import { expect, test } from "./fixtures";

// The console at 390px: the list column is a sheet behind the trigger in
// the rail, which keeps the organization a page acts on marked.
test.describe("console shell on a phone", () => {
  test("keeps the organization marked in the rail", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}/teams`);

    await expect(
      page
        .getByRole("navigation", { name: "Main" })
        .getByRole("link", { name: signedIn.orgName, exact: true }),
    ).toHaveAttribute("aria-current", "page");
  });

  test("opens the list column as a sheet and moves between sections", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}`);
    const nav = page.getByRole("list", { name: "Menu" });
    await expect(nav).toBeHidden();

    // A tap before React has hydrated the shell would be lost.
    await expectHydrated(page);
    await page.getByRole("button", { name: "Menu", exact: true }).tap();
    await expect(nav).toBeVisible();
    await nav.getByRole("link", { name: "Bots" }).tap();

    await expect(page).toHaveURL(`/console/orgs/${signedIn.orgSlug}/agents`);
  });

  test("scrolls no wider than the screen", async ({ page, signedIn }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}`);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();

    const overflow = await page.evaluate(
      () =>
        document.documentElement.scrollWidth -
        document.documentElement.clientWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);
  });

  test("the shell passes axe", async ({ page, signedIn }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}`);
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible();

    await expectHydrated(page);
    expect(await axeViolations(page, ["header"])).toEqual([]);
  });
});
