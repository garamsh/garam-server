import type { BrowserContext, Page } from "@playwright/test";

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

/**
 * Makes a to-do the caller holds, through Cowork's own dialog: the
 * sidebar's New, a name, the To-do kind, and Ctrl+Enter, which opens
 * what it made.
 */
async function addTodo(page: Page, org: string, orgName: string, name: string) {
  await page.goto(`/console/orgs/${org}/cowork`);
  await expectHydrated(page);
  await page
    .getByRole("region", { name: orgName, exact: true })
    .getByRole("button", { name: "New", exact: true })
    .click();
  const dialog = page.getByRole("alertdialog", { name: `Add to ${orgName}` });
  // The dialog opens on its first field (ADR-0358).
  await expect(dialog.getByLabel("Name")).toBeFocused();
  await page.keyboard.type(name);
  await dialog.getByRole("radio", { name: /^To-do/ }).click();
  await page.keyboard.press("ControlOrMeta+Enter");
  await expect(page).toHaveURL(new RegExp(`/console/orgs/${org}/cowork/.+`));
}

test.describe("Home", () => {
  test("opens on Chat when nothing is the caller's today", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}`);

    await expect(page).toHaveURL(`/console/orgs/${signedIn.orgSlug}/chat`);
  });

  test("leads from the caller's to-do to the to-do", async ({
    page,
    signedIn,
  }) => {
    const name = `Ship ${signedIn.orgSlug}`;
    await addTodo(page, signedIn.orgSlug, signedIn.orgName, name);
    const item = page.url();

    await page.goto(`/console/orgs/${signedIn.orgSlug}`);
    await expect(
      page.getByRole("heading", { name: signedIn.orgName, exact: true }),
    ).toBeVisible();
    await page
      .getByRole("list", { name: "Today" })
      .getByRole("link", { name: new RegExp(name) })
      .click();

    await expect(page).toHaveURL(item);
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
      await addTodo(
        page,
        signedIn.orgSlug,
        signedIn.orgName,
        `Ship ${signedIn.orgSlug}`,
      );
      await useTheme(page, theme);
      await page.goto(`/console/orgs/${signedIn.orgSlug}`);
      await expect(page.getByRole("list", { name: "Today" })).toBeVisible();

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
