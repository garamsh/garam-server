import { axeViolations, expectHydrated, useTheme } from "./axe";
import { expect, holdSession, test } from "./fixtures";
import { seedHosts, seedMember } from "./seed";

test.describe("hosts", () => {
  test("keeps a member's cancel and stop on the page, inactive, and sends garam nothing", async ({
    page,
    context,
    baseURL,
    signedIn,
  }) => {
    const hosts = await seedHosts(signedIn);
    const member = await seedMember(signedIn);
    await context.clearCookies();
    await holdSession(context, baseURL, member.sessionToken);

    await page.goto(`/console/orgs/${signedIn.orgSlug}/places`);
    await expectHydrated(page);
    const places = page.getByRole("table", { name: "Places" });
    const pending = places.getByRole("row", {
      name: new RegExp(hosts.pending),
    });
    const supervisor = places.getByRole("row", {
      name: new RegExp(hosts.active),
    });
    await expect(pending).toContainText("Waiting for the PC");
    await expect(supervisor).toContainText("Joined");

    // The permission check answers iam:bot.enroll from the check
    // every withdrawal and revoke runs, which denies a
    // member.
    const writes: string[] = [];
    page.on("request", (request) => {
      if (request.method() !== "GET") writes.push(request.url());
    });
    const cancel = pending.getByRole("button", { name: "Cancel" });
    await expect(cancel).toHaveAttribute("aria-disabled", "true");
    await expect(cancel).toHaveAccessibleDescription(
      "No policy lets you manage PCs.",
    );
    // Playwright refuses an aria-disabled control unless forced, so
    // forcing is what shows its click does nothing.
    await cancel.click({ force: true });
    await expect(page.getByRole("alertdialog")).toHaveCount(0);

    await supervisor.getByRole("link").click();
    await page.getByRole("button", { name: /^More actions for / }).click();
    const stop = page.getByRole("menuitem", { name: /Stop running on/ });
    await expect(stop).toHaveAttribute("aria-disabled", "true");
    await expect(stop).toHaveAccessibleDescription(
      "No policy lets you manage PCs.",
    );
    await stop.click({ force: true });
    await expect(page.getByRole("alertdialog")).toHaveCount(0);
    expect(writes.filter((url) => url.includes("supervisor"))).toEqual([]);
  });

  test("stops a bot on its PC from the bot's menu, with Cancel focused first", async ({
    page,
    signedIn,
  }) => {
    const hosts = await seedHosts(signedIn);
    await page.goto(`/console/orgs/${signedIn.orgSlug}/places`);
    await expectHydrated(page);
    await page
      .getByRole("table", { name: "Places" })
      .getByRole("row", { name: new RegExp(hosts.active) })
      .getByRole("link")
      .click();

    const menu = page.getByRole("button", { name: /^More actions for / });
    const item = page.getByRole("menuitem", {
      name: `Stop running on ${hosts.active}…`,
    });
    await menu.click();
    await item.click();
    const dialog = page.getByRole("alertdialog");
    await expect(dialog.getByRole("button", { name: "Cancel" })).toBeFocused();
    expect(await axeViolations(page, ['[role="alertdialog"]'])).toEqual([]);
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await expect(menu).toBeFocused();

    await menu.click();
    await item.click();
    await dialog.getByRole("button", { name: "Stop running" }).click();
    await expect(page.getByText(/\(stopped\)$/)).toBeVisible();
    // Once stopped, no second stop is offered.
    await menu.click();
    await expect(item).toHaveCount(0);
  });

  for (const theme of ["light", "dark"] as const) {
    test(`passes axe in the ${theme} theme`, async ({ page, signedIn }) => {
      await useTheme(page, theme);
      await page.goto(`/console/orgs/${signedIn.orgSlug}/places`);
      await expect(
        page.getByRole("heading", { level: 1, name: /Places/ }),
      ).toBeVisible();
      await expectHydrated(page);
      expect(await axeViolations(page)).toEqual([]);
    });
  }
});
