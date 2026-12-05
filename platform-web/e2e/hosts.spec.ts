import { randomBytes } from "node:crypto";

import { axeViolations, expectHydrated, useTheme } from "./axe";
import { expect, holdSession, test } from "./fixtures";
import { seedHosts, seedMember } from "./seed";

/** What `garam standalone prepare` prints for a host, made up here. */
function prepared(): string {
  return JSON.stringify({
    requestId: `e2e-${randomBytes(6).toString("hex")}`,
    secretSha256: randomBytes(32).toString("hex"),
  });
}

test.describe("hosts", () => {
  test("approves a host from what prepare printed, then cancels the join request", async ({
    page,
    signedIn,
  }) => {
    await page.goto(`/console/orgs/${signedIn.orgSlug}/places`);
    await expectHydrated(page);

    await page.getByRole("button", { name: "Add a PC" }).click();
    const dialog = page.getByRole("alertdialog", { name: "Add a PC" });
    expect(await axeViolations(page, ['[role="alertdialog"]'])).toEqual([]);
    await dialog
      .getByRole("textbox", { name: "What garam standalone prepare printed" })
      .fill(prepared());
    await dialog.getByRole("textbox", { name: "Host name" }).fill("build-09");
    await dialog.getByRole("button", { name: "Approve host" }).click();
    await expect(page.getByText("Approved build-09")).toBeVisible();

    const places = page.getByRole("table", { name: "Places" });
    const row = places.getByRole("row", { name: /build-09/ });
    await expect(row).toContainText("Waiting for the PC");

    await row
      .getByRole("button", { name: "Cancel the join request from build-09" })
      .click();
    await page
      .getByRole("alertdialog")
      .getByRole("button", { name: "Cancel join request" })
      .click();
    await expect(row).toHaveCount(0);
  });

  test("keeps a member's approve and cancel on the page, inactive, and sends garam nothing", async ({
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

    // The permission check answers iam:agent.enroll from the check
    // every approval, withdrawal and revoke runs, which denies a
    // member.
    const writes: string[] = [];
    page.on("request", (request) => {
      if (request.method() !== "GET") writes.push(request.url());
    });
    for (const control of [
      page.getByRole("button", { name: "Add a PC" }),
      pending.getByRole("button", { name: "Cancel" }),
    ]) {
      await expect(control).toHaveAttribute("aria-disabled", "true");
      await expect(control).toHaveAccessibleDescription(
        "No policy lets you manage PCs.",
      );
      // Playwright refuses an aria-disabled control unless forced, so
      // forcing is what shows its click does nothing.
      await control.click({ force: true });
    }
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

test.describe("an agent's host", () => {
  test("keeps moving to another PC in the menu, inactive, while nothing holds the bot", async ({
    page,
    signedIn,
  }) => {
    await page.goto(
      `/console/orgs/${signedIn.orgSlug}/agents/${signedIn.agentIdentifier}`,
    );

    await expectHydrated(page);
    await page.getByRole("button", { name: /^More actions for / }).click();
    const move = page.getByRole("menuitem", { name: /Move to another PC/ });
    await expect(move).toHaveAttribute("aria-disabled", "true");
    await expect(move).toHaveAccessibleDescription("Nothing runs it yet.");
  });
});
