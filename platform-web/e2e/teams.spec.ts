import type { Locator, Page } from "@playwright/test";

import { axeViolations, expectHydrated, useTheme } from "./axe";
import { expect, holdSession, test } from "./fixtures";
import { seedMember } from "./seed";

/** The seeded group's page: its GRN's identifier is `engineering`. */
function teamUrl(orgSlug: string, team = "engineering"): string {
  return `/console/orgs/${orgSlug}/teams/${team}`;
}

/**
 * The members-table row naming `text`. Substring on purpose: a row's
 * accessible name is all of its cells, and `text` is one of them.
 */
function memberRow(page: Page, text: string): Locator {
  return page.getByRole("row", { name: text });
}

/**
 * Adds the option named `name` through the team page's form. An
 * option's name is the member's name and then its identifier.
 */
async function addMember(page: Page, name: string): Promise<void> {
  await expectHydrated(page);
  await page
    .getByRole("combobox", { name: "Member or agent", exact: true })
    .click();
  await page.getByRole("option", { name, exact: true }).click();
  await page.getByRole("button", { name: "Add to team", exact: true }).click();
}

/** Opens the Settings tab of the team page on screen. */
async function openSettings(page: Page): Promise<void> {
  await expectHydrated(page);
  await page.getByRole("tab", { name: "Settings", exact: true }).click();
  await expect(page.getByLabel("Team name", { exact: true })).toBeVisible();
}

test.describe("teams", () => {
  test("keeps a row's dialog open while the page is read again", async ({
    page,
    signedIn,
  }) => {
    await page.request.post(
      `/api/v1/orgs/${signedIn.orgSlug}/groups/engineering/members`,
      { data: { memberGrn: "grn:root/iam/user/departed" } },
    );
    // The first visit of a browser reads the page again, to say its time
    // zone. That read is held here until the dialog is up, so it lands
    // with the dialog open.
    const dialogUp = Promise.withResolvers<void>();
    const landed = Promise.withResolvers<void>();
    let held = false;
    await page.route("**/teams/engineering*", async (route) => {
      const headers = route.request().headers();
      if (headers["rsc"] !== "1" || "next-router-prefetch" in headers) {
        return route.continue();
      }
      held = true;
      await dialogUp.promise;
      await route.fulfill({ response: await route.fetch() });
      landed.resolve();
    });
    await page.goto(teamUrl(signedIn.orgSlug));
    // The read is asked for by an effect, so the page is hydrated by now.
    await expect.poll(() => held).toBe(true);
    await memberRow(page, "departed")
      .getByRole("button", { name: /^Remove / })
      .click();
    const confirm = page.getByRole("button", {
      name: "Remove from team",
      exact: true,
    });
    await expect(confirm).toBeVisible();

    dialogUp.resolve();
    await landed.promise;

    // The read is drawn a moment after it arrives, with nothing on the
    // page to wait for.
    await page.waitForTimeout(1000);
    await expect(confirm).toBeVisible();
  });

  test("opens a team from the list and comes back to the list", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}`);

    await page
      .getByRole("list", { name: "Menu" })
      .getByRole("link", { name: "Admin", exact: true })
      .click();
    await page
      .getByRole("list", { name: "Admin", exact: true })
      .getByRole("link", { name: "Teams", exact: true })
      .click();
    await expect(page).toHaveURL(`/console/orgs/${signedIn.orgSlug}/teams`);
    await page
      .getByRole("link", { name: signedIn.groupName, exact: true })
      .click();

    await expect(page).toHaveURL(teamUrl(signedIn.orgSlug));
    await expect(
      page.getByRole("heading", {
        level: 1,
        name: signedIn.groupName,
        exact: true,
      }),
    ).toBeVisible();
    await expect(
      page.getByRole("link", { name: "Teams", exact: true }),
    ).toHaveAttribute("aria-current", "page");

    await page.goBack();

    await expect(page).toHaveURL(`/console/orgs/${signedIn.orgSlug}/teams`);
    await expect(
      page.getByRole("link", { name: signedIn.groupName, exact: true }),
    ).toBeVisible();

    await page
      .getByRole("list", { name: "Menu" })
      .getByRole("link", { name: "Inbox", exact: true })
      .click();
    await expect(page).toHaveURL(`/console/orgs/${signedIn.orgSlug}/mail`);
  });

  test("holds a person and an agent, and removing one touches nothing else", async ({
    page,
    signedIn,
  }) => {
    const person = `${signedIn.nickname} ${signedIn.userSlug}`;
    const agent = `${signedIn.agentIdentifier} ${signedIn.agentIdentifier}`;

    // A second team, created through the console, holding the agent.
    await page.goto(`/console/orgs/${signedIn.orgSlug}/teams`);
    await page.getByRole("link", { name: "Create team", exact: true }).click();
    await page.getByLabel("Team name", { exact: true }).fill("Operations");
    await page
      .getByRole("button", { name: "Create team", exact: true })
      .click();
    await expect(
      page.getByRole("heading", { level: 1, name: "Operations", exact: true }),
    ).toBeVisible();
    await expect(page).toHaveURL(
      new RegExp(`/console/orgs/${signedIn.orgSlug}/teams/[0-9a-f]+$`),
    );
    const operations = page.url();
    await addMember(page, agent);
    await expect(memberRow(page, signedIn.agentIdentifier)).toContainText(
      "Bot",
    );

    // The seeded team takes both types.
    await page.goto(teamUrl(signedIn.orgSlug));
    await expect(page.getByText("No members", { exact: true })).toBeVisible();
    await addMember(page, person);
    await expect(memberRow(page, signedIn.nickname)).toContainText("Person");
    await addMember(page, agent);
    await expect(memberRow(page, signedIn.agentIdentifier)).toContainText(
      "Bot",
    );
    // Neither can be chosen again: the seed holds one of each.
    await expect(
      page.getByText(
        "Every member and agent of this organization is already in this team.",
        { exact: true },
      ),
    ).toBeVisible();

    await page.reload();
    await expect(memberRow(page, signedIn.nickname)).toContainText("Person");

    // Removing the agent from this team leaves its other membership.
    // The sentence names the agent without its identifier, so its row
    // is what says which member the control removes.
    const remove = memberRow(page, signedIn.agentIdentifier).getByRole(
      "button",
      {
        name: `Remove an unnamed agent from ${signedIn.groupName}`,
        exact: true,
      },
    );
    const confirm = page.getByRole("button", {
      name: "Remove from team",
      exact: true,
    });
    await expectHydrated(page);
    await remove.click();
    await expect(confirm).toBeVisible();
    await expect(
      page.getByRole("alertdialog", {
        name: `Remove an unnamed agent from ${signedIn.groupName}?`,
        exact: true,
      }),
    ).toBeVisible();
    await confirm.click();
    await expect(memberRow(page, signedIn.agentIdentifier)).toHaveCount(0);
    await expect(memberRow(page, signedIn.nickname)).toContainText("Person");

    await page.goto(operations);
    await expect(memberRow(page, signedIn.agentIdentifier)).toContainText(
      "Bot",
    );
    await page.goto(`/console/orgs/${signedIn.orgSlug}/agents`);
    // With no name, the agent's button is its identifier (ADR-0119).
    await expect(
      page.getByRole("button", {
        name: signedIn.agentIdentifier,
        exact: true,
      }),
    ).toBeVisible();
  });

  test("shows a failed addition and keeps the page usable", async ({
    page,
    browser,
    baseURL,
    signedIn,
  }) => {
    const person = `${signedIn.nickname} ${signedIn.userSlug}`;
    await page.goto(teamUrl(signedIn.orgSlug));

    // Another tab adds the same person first, so this page's choice is
    // stale when it is submitted and garam refuses it.
    const other = await browser.newContext({
      baseURL,
      storageState: await page.context().storageState(),
    });
    const otherPage = await other.newPage();
    await otherPage.goto(teamUrl(signedIn.orgSlug));
    await addMember(otherPage, person);
    await expect(memberRow(otherPage, signedIn.nickname)).toBeVisible();
    await other.close();

    await addMember(page, person);

    await expect(
      page.getByText("Already a member of this team. The list now shows it.", {
        exact: true,
      }),
    ).toBeVisible();
    // The refusal is the choice's error.
    await expect(
      page.getByRole("combobox", { name: "Member or agent", exact: true }),
    ).toHaveAttribute("aria-invalid", "true");
    // Recovered: the refusal leaves one membership, which the page
    // shows without a reload.
    await expect(memberRow(page, signedIn.nickname)).toHaveCount(1);
  });

  test("keeps a member nobody can resolve visible and removable", async ({
    page,
    signedIn,
  }) => {
    // The API takes any GRN as a member, which is how a membership can
    // outlive whoever it named.
    const added = await page.request.post(
      `/api/v1/orgs/${signedIn.orgSlug}/groups/engineering/members`,
      { data: { memberGrn: "grn:root/iam/user/departed" } },
    );
    expect(added.status()).toBe(204);

    await page.goto(teamUrl(signedIn.orgSlug));
    const row = memberRow(page, "departed");
    await expect(row).toContainText("Not found in this organization");
    await expect(row).toContainText("Person");

    // A pattern on purpose: the button's name goes on to name the
    // member and the team, and the row already fixes which member.
    const remove = row.getByRole("button", { name: /^Remove / });
    const confirm = page.getByRole("button", {
      name: "Remove from team",
      exact: true,
    });
    await expectHydrated(page);
    await remove.click();
    await expect(confirm).toBeVisible();
    await confirm.click();

    await expect(page.getByText("No members", { exact: true })).toBeVisible();
  });

  test("renames a team and deletes it after naming it", async ({
    page,
    signedIn,
  }) => {
    await page.goto(teamUrl(signedIn.orgSlug));
    await openSettings(page);
    await page.getByLabel("Team name", { exact: true }).fill("Platform");
    await page.getByRole("button", { name: "Save name", exact: true }).click();
    await expect(
      page.getByRole("heading", { level: 1, name: "Platform", exact: true }),
    ).toBeVisible();
    await expect(
      page.getByText("Renamed to Platform.", { exact: true }),
    ).toBeVisible();

    const dialog = page.getByRole("alertdialog", {
      name: "Delete Platform?",
      exact: true,
    });
    await page
      .getByRole("region", { name: "Danger zone", exact: true })
      .getByRole("button", { name: "Delete team", exact: true })
      .click();
    await expect(dialog).toBeVisible();
    await dialog
      .getByRole("button", { name: "Delete team", exact: true })
      .click();

    await expect(page).toHaveURL(`/console/orgs/${signedIn.orgSlug}/teams`);
    await expect(page.getByText("No team yet.", { exact: true })).toBeVisible();
    await page.goto(teamUrl(signedIn.orgSlug));
    await expect(
      page.getByRole("heading", { name: "Platform", exact: true }),
    ).toHaveCount(0);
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

  test("gives the team a role from its Access tab and takes it back (ADR-0363)", async ({
    page,
    signedIn,
  }) => {
    await page.goto(teamUrl(signedIn.orgSlug));
    await expectHydrated(page);
    await page.getByRole("tab", { name: "Access", exact: true }).click();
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

  test("offers a member none of the writes the server denies them", async ({
    page,
    context,
    signedIn,
    baseURL,
  }) => {
    const teams = `/console/orgs/${signedIn.orgSlug}/teams`;

    // The control: the owner is offered each write on the same pages.
    await page.goto(teams);
    await expect(
      page.getByRole("link", { name: "Create team", exact: true }),
    ).toBeVisible();
    await page.goto(teamUrl(signedIn.orgSlug));
    await expect(
      page.getByRole("combobox", { name: "Member or agent", exact: true }),
    ).toBeVisible();
    await expect(
      page.getByRole("tab", { name: "Settings", exact: true }),
    ).toBeVisible();

    const member = await seedMember(signedIn);
    await context.clearCookies();
    await holdSession(context, baseURL, member.sessionToken);

    // The list reads for a member, so the page rendered and the action
    // is absent rather than unreached.
    await page.goto(teams);
    await expect(
      page.getByRole("link", { name: signedIn.groupName, exact: true }),
    ).toBeVisible();
    await expect(
      page.getByRole("link", { name: "Create team", exact: true }),
    ).toBeHidden();

    await page.goto(teamUrl(signedIn.orgSlug));
    await expect(
      page.getByRole("heading", {
        level: 1,
        name: signedIn.groupName,
        exact: true,
      }),
    ).toBeVisible();
    await expect(
      page.getByRole("tab", { name: "Members", exact: true }),
    ).toBeVisible();
    await expect(
      page.getByRole("combobox", { name: "Member or agent", exact: true }),
    ).toBeHidden();
    // A member reads the team's access and is offered no way to give it.
    await page.getByRole("tab", { name: "Access", exact: true }).click();
    await expect(
      page.getByText("This team has been given no access.", { exact: true }),
    ).toBeVisible();
    await expect(
      page.getByRole("button", { name: "Give access", exact: true }),
    ).toBeHidden();
    await expect(
      page.getByRole("tab", { name: "Settings", exact: true }),
    ).toBeHidden();

    await page.goto(`${teams}/new`);
    await expect(
      page.getByText("No policy lets you create teams", { exact: true }),
    ).toBeVisible();
    await expect(page.getByLabel("Team name", { exact: true })).toBeHidden();
  });

  // One test reads one of these: a route, the team page's Settings
  // tab, or the delete dialog it opens. `reach` waits for what the scan
  // reads, and `include` limits the scan to the dialog.
  const views: {
    name: string;
    path: (orgSlug: string) => string;
    reach: (page: Page) => Promise<void>;
    include?: string[];
  }[] = [
    {
      name: "the team list",
      path: (org) => `/console/orgs/${org}/teams`,
      reach: expectHydrated,
    },
    {
      name: "a new team",
      path: (org) => `/console/orgs/${org}/teams/new`,
      reach: expectHydrated,
    },
    { name: "a team", path: (org) => teamUrl(org), reach: expectHydrated },
    {
      name: "a team's Settings tab",
      path: (org) => teamUrl(org),
      reach: openSettings,
    },
    {
      name: "a team's delete dialog",
      path: (org) => teamUrl(org),
      reach: async (page) => {
        await openSettings(page);
        await page
          .getByRole("region", { name: "Danger zone", exact: true })
          .getByRole("button", { name: "Delete team", exact: true })
          .click();
        await expect(page.getByRole("alertdialog")).toBeVisible();
      },
      include: ['[role="alertdialog"]'],
    },
  ];

  for (const theme of ["light", "dark"] as const) {
    for (const view of views) {
      test(`${view.name} passes axe in the ${theme} theme`, async ({
        page,
        signedIn,
      }) => {
        await useTheme(page, theme);
        await page.goto(view.path(signedIn.orgSlug));
        await view.reach(page);
        expect(await axeViolations(page, view.include)).toEqual([]);
      });
    }
  }
});
