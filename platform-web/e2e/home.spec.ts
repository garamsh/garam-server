import type { BrowserContext } from "@playwright/test";

import { axeViolations, expectHydrated, useTheme } from "./axe";
import { makePage } from "./cowork";
import { expect, holdSession, test } from "./fixtures";
import { type Seed, seedMember } from "./seed";

/** Signs the browser in as `token`'s session at the run's origin. */
async function signInAs(
  context: BrowserContext,
  baseURL: string | undefined,
  token: string,
) {
  await context.clearCookies();
  await holdSession(context, baseURL, token);
}

/** Makes a to-do the caller holds, and answers its address. */
async function addTodo(seed: Seed, title: string) {
  const made = await makePage(seed, {
    title,
    properties: { assignee: seed.userGrn },
  });
  return `/console/orgs/${seed.orgSlug}/cowork/${made.id}`;
}

test.describe("Home", () => {
  test("opens on Chat when nothing is the caller's today", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}`);

    await expect(page).toHaveURL(`/console/chat?org=${signedIn.orgSlug}`);
  });

  test("leads from the caller's to-do to the to-do", async ({
    page,
    signedIn,
  }) => {
    const name = `Ship ${signedIn.orgSlug}`;
    const item = await addTodo(signedIn, name);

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

    const menu = page.getByRole("list", { name: "Organization" });
    // What the member role reads is listed: Teams opens the bots, and
    // Admin the products alone.
    await expect(
      menu.getByRole("link", { name: "Teams", exact: true }),
    ).toHaveAttribute("href", `/console/orgs/${signedIn.orgSlug}/agents`);
    await expect(
      menu.getByRole("link", { name: "Admin", exact: true }),
    ).toHaveAttribute("href", `/console/orgs/${signedIn.orgSlug}/products`);

    // A member has one section of Admin, so the page of another draws
    // no list of them.
    await page.goto(`/console/orgs/${signedIn.orgSlug}/connectors`);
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
      await addTodo(signedIn, `Ship ${signedIn.orgSlug}`);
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
        page.getByRole("list", { name: "Organization" }).getByRole("link", {
          name: "Teams",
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
      page.getByRole("button", { name: "Delete team", exact: true }),
    ).toBeVisible();

    await page.keyboard.press(".");
    const palette = page.getByRole("dialog", {
      name: "Actions on this page",
    });
    await expect(palette).toContainText(
      "Removes the team and its memberships, for good; its members stay.",
    );
    await palette.getByRole("option", { name: /^Delete team/ }).click();

    await expect(
      page.getByRole("alertdialog", {
        name: `Delete ${signedIn.groupName}?`,
      }),
    ).toBeVisible();
  });
});
