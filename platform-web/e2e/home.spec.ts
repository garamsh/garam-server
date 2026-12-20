import type { BrowserContext } from "@playwright/test";

import { axeViolations, expectHydrated, useTheme } from "./axe";
import { expect, holdSession, test } from "./fixtures";
import { seedMember } from "./seed";

/** Signs the browser in as `token`'s session at the run's origin. */
async function signInAs(
  context: BrowserContext,
  baseURL: string | undefined,
  token: string,
) {
  await context.clearCookies();
  await holdSession(context, baseURL, token);
}

test.describe("Home", () => {
  test("leads from Worth a look to the bot that needs it", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}`);

    // The seeded agent reports failed and disconnected, and the owner is
    // in no team, so no groups part is shown and no sentence repeats the
    // parts above them.
    await expect(
      page.getByRole("region", { name: /^Your groups/ }),
    ).toBeHidden();
    const look = page.getByRole("region", { name: /^Worth a look/ });
    await look.getByRole("link", { name: signedIn.agentIdentifier }).click();

    await expect(page).toHaveURL(
      `/console/orgs/${signedIn.orgSlug}/agents/${signedIn.agentIdentifier}`,
    );
  });

  test("leaves out of a member's menu what no policy lets them read", async ({
    page,
    context,
    baseURL,
    signedIn,
  }) => {
    const member = await seedMember(signedIn);
    await signInAs(context, baseURL, member.sessionToken);
    await page.goto(`/console/orgs/${signedIn.orgSlug}`);

    const menu = page.getByRole("list", { name: "Menu" });
    // What the member role reads is listed; Admin is not, for a member.
    await expect(menu.getByRole("link", { name: "Bots" })).toBeVisible();
    await expect(menu.getByRole("link", { name: "People" })).toBeVisible();
    await expect(menu.getByRole("link", { name: "Admin" })).toHaveCount(0);

    // Admin is not offered to a member at all, so the page of one of its
    // sections does not draw its list either.
    await page.goto(`/console/orgs/${signedIn.orgSlug}/places`);
    await expect(
      page.getByRole("list", { name: "Admin", exact: true }),
    ).toHaveCount(0);
  });

  test("lists the owner's sections in full", async ({ page, signedIn }) => {
    // The control for the member above: the same page, an owner.
    await page.goto(`/console/orgs/${signedIn.orgSlug}/settings`);
    const admin = page.getByRole("list", { name: "Admin", exact: true });

    await expect(
      admin.getByRole("link", { name: "Permissions" }),
    ).toBeVisible();
    await expect(admin.getByRole("link", { name: "Access log" })).toBeVisible();
  });

  for (const theme of ["light", "dark"] as const) {
    test(`passes axe in the ${theme} theme`, async ({ page, signedIn }) => {
      await useTheme(page, theme);
      await page.goto(`/console/orgs/${signedIn.orgSlug}`);
      await expect(
        page.getByRole("region", { name: /^Worth a look/ }),
      ).toBeVisible();

      await expectHydrated(page);
      expect(await axeViolations(page)).toEqual([]);
    });

    test(`passes axe for a member, note included, in the ${theme} theme`, async ({
      page,
      context,
      baseURL,
      signedIn,
    }) => {
      const member = await seedMember(signedIn);
      await signInAs(context, baseURL, member.sessionToken);
      await useTheme(page, theme);
      await page.goto(`/console/orgs/${signedIn.orgSlug}`);
      await expect(
        page.getByRole("list", { name: "Menu" }).getByRole("link", {
          name: "People",
        }),
      ).toBeVisible();

      await expectHydrated(page);
      expect(await axeViolations(page)).toEqual([]);
    });
  }
});

test.describe("command palette", () => {
  test("finds an agent by name and opens its page", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}/settings`);
    await expectHydrated(page);

    await page.keyboard.press("ControlOrMeta+k");
    const palette = page.getByRole("dialog", { name: "Search or jump to" });
    await palette.getByRole("combobox").fill(signedIn.agentIdentifier);
    await palette
      .getByRole("option", { name: new RegExp(signedIn.agentIdentifier) })
      .click();

    await expect(page).toHaveURL(
      `/console/orgs/${signedIn.orgSlug}/agents/${signedIn.agentIdentifier}`,
    );
  });

  test("opens on . with the page's actions, and one opens its dialog", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}/teams/engineering`);
    await expectHydrated(page);
    // The delete action is the Settings tab's, so it is offered once
    // that tab is the page.
    await page.getByRole("tab", { name: "Settings", exact: true }).click();
    await expect(
      page.getByRole("button", { name: "Delete group", exact: true }),
    ).toBeVisible();

    await page.keyboard.press(".");
    const palette = page.getByRole("dialog", {
      name: "Actions on this page",
    });
    await expect(palette).toContainText(
      "Removes the group and its memberships, for good; its members stay.",
    );
    await palette.getByRole("option", { name: /^Delete group/ }).click();

    await expect(
      page.getByRole("alertdialog", {
        name: `Delete ${signedIn.groupName}?`,
      }),
    ).toBeVisible();
  });
});
