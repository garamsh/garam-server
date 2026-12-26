import { expectHydrated } from "./axe";
import { expect, test } from "./fixtures";
import { seedMember } from "./seed";

// The one skill of the local stack's list (deploy/local/skill-catalog).
const SKILL = "Meeting minutes";

test.describe("the skill library", () => {
  test("an administrator reads a public skill and gives it to a team", async ({
    page,
    context,
    signedIn,
  }) => {
    const made = await fetch(
      `${process.env.GARAM_API_URL}/v1/orgs/${signedIn.orgSlug}/groups`,
      {
        method: "POST",
        headers: {
          "content-type": "application/json",
          cookie: `garam_session=${signedIn.sessionToken}`,
        },
        body: JSON.stringify({ name: "Sales" }),
      },
    );
    expect(made.status, await made.clone().text()).toBe(201);

    await page.goto("/console/skills");
    await expectHydrated(page);
    await page.getByRole("button", { name: SKILL, exact: true }).click();
    // What is said of it, and its text, before anything adds it.
    await expect(
      page.getByText("garam has not checked this skill"),
    ).toBeVisible();
    await expect(page.getByText("Apache-2.0")).toBeVisible();
    await expect(
      page.getByText("Leave out what was only talked about."),
    ).toBeVisible();
    await page.getByRole("button", { name: "Add", exact: true }).click();
    const dialog = page.getByRole("dialog", { name: "Who uses it?" });
    await dialog.getByRole("radio", { name: "Chosen teams" }).check();
    await dialog.getByRole("button", { name: "Sales" }).click();
    await dialog.getByRole("button", { name: "Add", exact: true }).click();
    await expect(dialog).toBeHidden();
    await expect(page.getByText("Added")).toBeVisible();

    await page.goto(`/console/orgs/${signedIn.orgSlug}/teams`);
    await expectHydrated(page);
    await page.getByRole("button", { name: "Sales" }).first().click();
    await page.getByRole("tab", { name: /Skills/ }).click();
    await expect(page.getByRole("tabpanel", { name: /Skills/ })).toContainText(
      SKILL,
    );

    const member = await seedMember(signedIn);
    await context.addCookies([
      {
        name: "garam_session",
        value: member.sessionToken,
        url:
          process.env.GARAM_E2E_BASE_URL ??
          "http://console.garam.localhost:3000",
      },
    ]);
    await page.goto("/console/skills");
    await expectHydrated(page);
    await page.getByRole("button", { name: SKILL, exact: true }).click();
    await expect(
      page.getByText("See your bots’ skills in the desktop app"),
    ).toBeVisible();
    await expect(
      page.getByRole("button", { name: "Add", exact: true }),
    ).toHaveCount(0);
  });
});
