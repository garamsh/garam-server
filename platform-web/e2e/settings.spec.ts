import { axeViolations, expectHydrated, useTheme } from "./axe";
import { expect, holdSession, test } from "./fixtures";
import { seedMember } from "./seed";

test.describe("organization settings", () => {
  test("renames the organization, and the shell names it the new way", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}/settings`);
    await expectHydrated(page);
    const general = page.getByRole("region", {
      name: "Organization",
      exact: true,
    });
    await general.getByRole("button", { name: "Change" }).click();
    await general.getByLabel("Name", { exact: true }).fill("Renamed Org");
    await general.getByRole("button", { name: "Save", exact: true }).click();

    await expect(general.getByLabel("Name", { exact: true })).toHaveCount(0);
    await expect(
      general.getByText("Renamed Org", { exact: true }),
    ).toBeVisible();
    // The sidebar reads the organization from the shell, which the
    // rename revalidated.
    await expect(
      page.getByRole("button", { name: "Renamed Org, switch organization" }),
    ).toBeVisible();
  });

  test("deletes the organization once garam's count is shown and its name typed", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}/settings`);
    await expectHydrated(page);
    await page.getByRole("button", { name: "Delete organization" }).click();
    const dialog = page.getByRole("alertdialog", {
      name: `Delete ${signedIn.orgName}?`,
    });
    // The seed holds one team and one project, which garam counted.
    await expect(dialog.getByRole("listitem")).toContainText([
      "1team",
      "1project",
    ]);
    const confirm = dialog.getByRole("button", { name: "Delete organization" });
    await expect(confirm).toBeDisabled();
    await dialog
      .getByLabel(`Type ${signedIn.orgName} to confirm`)
      .fill(signedIn.orgName);
    await confirm.click();

    await expect(page).toHaveURL(/\/console\/orgs$/);
    await page.goto(`/console/orgs/${signedIn.orgSlug}/settings`);
    await expect(
      page.getByRole("heading", { level: 1, name: "Page not found" }),
    ).toBeVisible();
  });

  test("reads the count again when the dialog opens, not when the page loaded", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}/settings`);
    await expectHydrated(page);
    // The organization gains a project after the page has loaded.
    const created = await page.request.post(
      `/api/v1/orgs/${signedIn.orgSlug}/projects`,
      { data: { name: "Added later" } },
    );
    expect(created.status()).toBe(201);

    await page.getByRole("button", { name: "Delete organization" }).click();

    await expect(
      page.getByRole("alertdialog").getByRole("listitem"),
    ).toContainText(["2projects"]);
  });

  test("shows a name's double space as typed, so it can be typed back", async ({
    page,
    signedIn,
  }) => {
    const spaced = `Two  Spaces ${signedIn.orgSlug}`;
    await page.goto(`/console/orgs/${signedIn.orgSlug}/settings`);
    await expectHydrated(page);
    const general = page.getByRole("region", {
      name: "Organization",
      exact: true,
    });
    await general.getByRole("button", { name: "Change" }).click();
    await general.getByLabel("Name", { exact: true }).fill(spaced);
    await general.getByRole("button", { name: "Save", exact: true }).click();
    await expect(general.getByLabel("Name", { exact: true })).toHaveCount(0);
    // The row draws the new name once the page is read again; the
    // matcher collapses the double space.
    await expect(general).toContainText(`Two Spaces ${signedIn.orgSlug}`);

    await page.getByRole("button", { name: "Delete organization" }).click();
    const dialog = page.getByRole("alertdialog");
    // innerText is what is rendered: collapsed whitespace would read
    // one space here.
    expect(await dialog.locator("label").innerText()).toContain(spaced);
    await dialog.getByLabel(/to confirm/).fill(spaced);
    await expect(
      dialog.getByRole("button", { name: "Delete organization" }),
    ).toBeEnabled();
  });

  test("offers a member neither rename nor delete, and still names the organization", async ({
    page,
    context,
    baseURL,
    signedIn,
  }) => {
    const settings = `/console/orgs/${signedIn.orgSlug}/settings`;
    // The control: the owner is offered both on the same page.
    await page.goto(settings);
    await expect(
      page.getByRole("button", { name: "Delete organization" }),
    ).toBeVisible();
    await expect(
      page.getByRole("button", { name: "Change", exact: true }),
    ).toBeVisible();

    const member = await seedMember(signedIn);
    await context.clearCookies();
    await holdSession(context, baseURL, member.sessionToken);
    await page.goto(settings);

    const general = page.getByRole("region", {
      name: "Organization",
      exact: true,
    });
    await expect(
      general.getByText(signedIn.orgName, { exact: true }),
    ).toBeVisible();
    await expect(
      page.getByRole("button", { name: "Change", exact: true }),
    ).toBeHidden();
    await expect(
      page.getByRole("region", { name: "Delete organization" }),
    ).toBeHidden();
  });

  for (const theme of ["light", "dark"] as const) {
    test(`passes axe in the ${theme} theme, with the delete dialog open`, async ({
      page,
      signedIn,
    }) => {
      await useTheme(page, theme);
      await page.goto(`/console/orgs/${signedIn.orgSlug}/settings`);
      await expect(
        page.getByRole("heading", { level: 1, name: "General" }),
      ).toBeVisible();
      await expectHydrated(page);
      expect(await axeViolations(page)).toEqual([]);

      await page.getByRole("button", { name: "Delete organization" }).click();
      await expect(page.getByRole("alertdialog")).toBeVisible();
      expect(await axeViolations(page, ['[role="alertdialog"]'])).toEqual([]);
    });
  }
});
