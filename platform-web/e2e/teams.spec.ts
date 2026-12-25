import type { Locator, Page } from "@playwright/test";

import { axeViolations, expectHydrated, useTheme } from "./axe";
import { expect, holdSession, test } from "./fixtures";
import { seedMember } from "./seed";

/** The seeded group's page: its GRN's identifier is `engineering`. */
function teamUrl(orgSlug: string, team = "engineering"): string {
  return `/console/orgs/${orgSlug}/teams/${team}`;
}

/** Opens a team's ⋯ menu from its title and chooses one line. */
async function choose(page: Page, team: string, line: string): Promise<void> {
  await expectHydrated(page);
  await page.getByRole("button", { name: `Actions for ${team}` }).click();
  await page.getByRole("menuitem", { name: line, exact: true }).click();
}

function card(page: Page, name: string): Locator {
  return page.getByRole("heading", { level: 2, name, exact: true });
}

test.describe("teams", () => {
  test("opens a team from its card and comes back", async ({
    page,
    signedIn,
  }) => {
    const teams = `/console/orgs/${signedIn.orgSlug}/teams`;
    await page.goto(teams);
    await expectHydrated(page);
    await page
      .getByRole("button", { name: signedIn.groupName, exact: true })
      .click();

    await expect(page).toHaveURL(teamUrl(signedIn.orgSlug));
    await page.reload();
    await expect(
      page.getByRole("heading", { name: signedIn.groupName }),
    ).toBeVisible();

    await page.goBack();
    await expect(page).toHaveURL(teams);
    await expect(card(page, signedIn.groupName)).toBeVisible();
  });

  test("makes, fills, renames and deletes a team", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}/teams`);
    await expectHydrated(page);
    await page.getByRole("button", { name: "New team", exact: true }).click();
    const dialog = page.getByRole("dialog");
    await dialog.getByRole("textbox", { name: "Name" }).fill("Operations");
    await dialog.getByRole("button", { name: "Create" }).click();
    await expect(card(page, "Operations")).toBeVisible();

    await choose(page, "Operations", "Add member");
    await dialog
      .getByRole("combobox", { name: "Who", exact: true })
      .selectOption({ label: signedIn.nickname });
    await dialog
      .getByRole("button", { name: "Add member", exact: true })
      .click();
    await expect(dialog).toBeHidden();

    await choose(page, "Operations", "Rename");
    await dialog.getByRole("textbox", { name: "Name" }).fill("Platform");
    await dialog.getByRole("button", { name: "Rename" }).click();
    await expect(card(page, "Platform")).toBeVisible();

    await page
      .getByRole("button", { name: "Platform", exact: true })
      .first()
      .click();
    await expectHydrated(page);
    await page
      .getByRole("button", { name: `Actions for ${signedIn.nickname}` })
      .click();
    await page.getByRole("menuitem", { name: "Remove from Platform" }).click();
    await dialog.getByRole("button", { name: "Remove", exact: true }).click();
    await expect(dialog).toBeHidden();
    await expect(
      page.getByRole("button", { name: `Actions for ${signedIn.nickname}` }),
    ).toHaveCount(0);
    await page.goto(`/console/orgs/${signedIn.orgSlug}/teams`);

    await choose(page, "Platform", "Delete");
    await dialog.getByRole("button", { name: "Delete", exact: true }).click();
    await expect(card(page, "Platform")).toHaveCount(0);
  });

  test("lists the people and the bots, and opens one from a team", async ({
    page,
    signedIn,
  }) => {
    const teams = `/console/orgs/${signedIn.orgSlug}/teams`;
    await page.goto(`${teams}?view=list&kind=person`);
    await expectHydrated(page);
    await expect(
      page.getByRole("link", { name: signedIn.nickname }),
    ).toBeVisible();
    await expect(page.getByRole("heading", { name: "People" })).toHaveCount(0);

    await page.goto(`${teams}?view=list&kind=bot`);
    await expectHydrated(page);
    await expect(
      page.getByRole("navigation", { name: "breadcrumb" }).getByText("Bots"),
    ).toBeVisible();

    // The seeded team holds no one until someone is added.
    await page.goto(teamUrl(signedIn.orgSlug));
    await page.getByRole("button", { name: "Add member", exact: true }).click();
    const dialog = page.getByRole("dialog");
    await dialog
      .getByRole("combobox", { name: "Who", exact: true })
      .selectOption({ label: signedIn.nickname });
    await dialog
      .getByRole("button", { name: "Add member", exact: true })
      .click();
    await expect(dialog).toBeHidden();
    await page
      .getByRole("button", { name: `Actions for ${signedIn.nickname}` })
      .click();
    await page.getByRole("menuitem", { name: "Show in list" }).click();
    await expect(page).toHaveURL(/\/(people|agents)[/?]/);
  });

  test("offers a member no way to rename a team", async ({
    page,
    context,
    signedIn,
    baseURL,
  }) => {
    const member = await seedMember(signedIn);
    await context.clearCookies();
    await holdSession(context, baseURL, member.sessionToken);
    await page.goto(`/console/orgs/${signedIn.orgSlug}/teams`);

    await expectHydrated(page);
    await page
      .getByRole("button", { name: `Actions for ${signedIn.groupName}` })
      .click();
    // The menu is open before the absence of an item means anything.
    await expect(
      page.getByRole("menuitem", { name: "Permissions" }),
    ).toBeVisible();
    await expect(page.getByRole("menuitem", { name: /^Rename/ })).toHaveCount(
      0,
    );
  });

  test("sends a person under the old Members address to People, and keeps no older one", async ({
    page,
    signedIn,
  }) => {
    // The redirects older than Members went with #1592.
    await page.goto(`/console/orgs/${signedIn.orgSlug}/groups`);
    await expect(
      page.getByRole("heading", { level: 1, name: "Page not found" }),
    ).toBeVisible();

    await page.goto(
      `/console/orgs/${signedIn.orgSlug}/members/${signedIn.userSlug}`,
    );
    await expect(page).toHaveURL(
      `/console/orgs/${signedIn.orgSlug}/people/${signedIn.userSlug}`,
    );
  });

  test("gives the team a role from its permissions page and takes it back (ADR-0363)", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`${teamUrl(signedIn.orgSlug)}/access`);
    await expectHydrated(page);
    await expect(
      page.getByText("This team has been given no access.", { exact: true }),
    ).toBeVisible();

    const dialog = page.getByRole("alertdialog");
    await expect(async () => {
      await page
        .getByRole("button", { name: "Give access", exact: true })
        .click();
      await expect(dialog).toBeVisible({ timeout: 1_000 });
    }).toPass({ timeout: 15_000 });
    // The organization is chosen until another is; Admin is picked.
    await dialog.getByRole("combobox", { name: "Role", exact: true }).click();
    await page.getByRole("option", { name: "Admin", exact: true }).click();
    await dialog
      .getByRole("button", { name: "Give access", exact: true })
      .click();

    const role = page.getByRole("combobox", {
      name: `Role on ${signedIn.orgName}`,
      exact: true,
    });
    await expect(role).toHaveText("Admin");

    await page
      .getByRole("button", {
        name: `Remove access on ${signedIn.orgName}`,
        exact: true,
      })
      .click();
    await page
      .getByRole("alertdialog")
      .getByRole("button", { name: "Remove access", exact: true })
      .click();
    await expect(
      page.getByText("This team has been given no access.", { exact: true }),
    ).toBeVisible();
  });

  const views: { name: string; path: (orgSlug: string) => string }[] = [
    { name: "the teams", path: (org) => `/console/orgs/${org}/teams` },
    {
      name: "the team list",
      path: (org) => `/console/orgs/${org}/teams?view=list`,
    },
    { name: "a team", path: (org) => teamUrl(org) },
    {
      name: "a team's permissions",
      path: (org) => `${teamUrl(org)}/access`,
    },
  ];

  for (const theme of ["light", "dark"] as const) {
    test(`a team's delete dialog passes axe in the ${theme} theme`, async ({
      page,
      signedIn,
    }) => {
      await useTheme(page, theme);
      await page.goto(`/console/orgs/${signedIn.orgSlug}/teams`);
      await expectHydrated(page);
      await choose(page, signedIn.groupName, "Delete");
      await expect(
        page.getByRole("dialog", { name: `Delete ${signedIn.groupName}?` }),
      ).toBeVisible();
      expect(await axeViolations(page, ['[role="dialog"]'])).toEqual([]);
    });

    for (const view of views) {
      test(`${view.name} passes axe in the ${theme} theme`, async ({
        page,
        signedIn,
      }) => {
        await useTheme(page, theme);
        await page.goto(view.path(signedIn.orgSlug));
        await expectHydrated(page);
        expect(await axeViolations(page)).toEqual([]);
      });
    }
  }
});
