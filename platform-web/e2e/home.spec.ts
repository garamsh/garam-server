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
    const answer = await page.goto(`/console/orgs/${signedIn.orgSlug}`);

    await expect(page).toHaveURL(`/console/chat?org=${signedIn.orgSlug}`);
    // By the server's answer, not by a page that draws and then moves.
    expect(answer?.request().redirectedFrom()?.url()).toContain(
      `/console/orgs/${signedIn.orgSlug}`,
    );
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
      .getByRole("list", { name: "Your turn" })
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
    // What the member role reads is listed: Teams opens the Teams
    // screen, and the menu holds no Admin.
    await expect(
      menu.getByRole("link", { name: "Teams", exact: true }),
    ).toHaveAttribute("href", `/console/orgs/${signedIn.orgSlug}/teams`);
    await expect(
      menu.getByRole("link", { name: "Admin", exact: true }),
    ).toHaveCount(0);

    // Of the organization's settings a member has the products alone.
    await page.goto(`/console/orgs/${signedIn.orgSlug}/products`);
    await expect(
      page
        .getByRole("list", { name: "Organization settings" })
        .getByRole("link"),
    ).toHaveText(["Products"]);
  });

  test("lists the owner's settings in full", async ({ page, signedIn }) => {
    // The control for the member above: the same list, an owner.
    await page.goto(`/console/orgs/${signedIn.orgSlug}/settings`);
    const settings = page.getByRole("list", { name: "Organization settings" });

    await expect(
      settings.getByRole("link", { name: "Permissions" }),
    ).toBeVisible();
    await expect(
      settings.getByRole("link", { name: "Access log" }),
    ).toBeVisible();
  });

  for (const theme of ["light", "dark"] as const) {
    test(`passes axe in the ${theme} theme`, async ({ page, signedIn }) => {
      await addTodo(signedIn, `Ship ${signedIn.orgSlug}`);
      await useTheme(page, theme);
      await page.goto(`/console/orgs/${signedIn.orgSlug}`);
      await expect(page.getByRole("list", { name: "Your turn" })).toBeVisible();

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
    await page.goto(`/console/orgs/${signedIn.orgSlug}/projects/frontend`);
    await expectHydrated(page);
    await page.getByRole("tab", { name: "Settings", exact: true }).click();
    await expect(
      page.getByRole("button", { name: "Delete project", exact: true }),
    ).toBeVisible();

    await page.keyboard.press(".");
    const palette = page.getByRole("dialog", {
      name: "Actions on this page",
    });
    await expect(palette).toContainText(
      "Removes the project and its memberships, for good.",
    );
    await palette.getByRole("option", { name: /^Delete project/ }).click();

    await expect(
      page.getByRole("alertdialog", {
        name: `Delete ${signedIn.projectName}?`,
      }),
    ).toBeVisible();
  });
});
