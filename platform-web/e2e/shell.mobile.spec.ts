import { axeViolations, expectHydrated } from "./axe";
import { expect, test } from "./fixtures";

// The console at 390px: the sidebar is a sheet behind the top bar's
// trigger, and the organization a page acts on stays named.
test.describe("console shell on a phone", () => {
  test("keeps the organization named in the sidebar", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}/teams`);

    // The sidebar is a sheet here: it holds the organization once opened,
    // and a tap before React has hydrated the shell would be lost.
    await expectHydrated(page);
    await page.getByRole("button", { name: "Sidebar", exact: true }).tap();
    await expect(
      page.getByRole("button", {
        name: `${signedIn.orgName}, switch organization`,
      }),
    ).toBeVisible();
  });

  test("opens the sidebar as a sheet and moves between sections", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}`);
    const nav = page.getByRole("list", { name: "Menu" });
    await expect(nav).toBeHidden();

    // A tap before React has hydrated the shell would be lost.
    await expectHydrated(page);
    await page.getByRole("button", { name: "Sidebar", exact: true }).tap();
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
    expect(await axeViolations(page, ["nav"])).toEqual([]);
  });
});
