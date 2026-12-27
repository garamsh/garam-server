import type { Page } from "@playwright/test";

import { expectHydrated } from "./axe";
import { expect, test } from "./fixtures";
import { seedOwnBot, type Seed } from "./seed";

/**
 * Makes the tab an older build's: each Server Action it sends names an
 * id this server does not hold, so the refusal is the server's own.
 * Answers how often what was `written` was sent, and how often the page
 * was loaded since.
 */
async function ageTab(
  page: Page,
  written: string,
): Promise<{ sent: number; loads: number }> {
  const seen = { sent: 0, loads: 0 };
  await page.route("**/*", async (route) => {
    const headers = route.request().headers();
    if (route.request().method() !== "POST" || !headers["next-action"]) {
      return route.fallback();
    }
    // The page's own timers send actions too.
    if (route.request().postData()?.includes(written)) seen.sent += 1;
    await route.fallback({
      headers: { ...headers, "next-action": "0".repeat(42) },
    });
  });
  page.on("load", () => (seen.loads += 1));
  return seen;
}

/** A chat with a bot of the reader's, and its message box. */
async function openChat(page: Page, seed: Seed) {
  const bot = await seedOwnBot(seed);
  await page.goto(
    `/console/orgs/${seed.orgSlug}/chat?with=${encodeURIComponent(bot)}`,
  );
  await expectHydrated(page);
  return page.locator('textarea[name="body"]');
}

test.describe("a tab opened before a deploy", () => {
  test("loads anew on a press and keeps the written message, sent once", async ({
    page,
    signedIn,
  }) => {
    const box = await openChat(page, signedIn);
    const seen = await ageTab(page, "written before the deploy");
    await box.fill("written before the deploy");
    await box.press("Enter");

    await expect.poll(() => seen.loads).toBe(1);
    await expectHydrated(page);
    await expect(box).toHaveValue("written before the deploy");
    expect(seen.sent).toBe(1);
  });

  test("does not load again while every action is still refused", async ({
    page,
    signedIn,
  }) => {
    const box = await openChat(page, signedIn);
    const seen = await ageTab(page, "still refused");
    await box.fill("still refused");
    await box.press("Enter");
    await expect.poll(() => seen.loads).toBe(1);
    await expectHydrated(page);
    await expect(box).toHaveValue("still refused");

    await box.press("Enter");

    await expect(page.getByText("A new version is out")).toBeVisible();
    await page.waitForTimeout(2_000);
    // Sent no third time: a timer refused first answers this press in
    // the tab, without a second.
    expect(seen.loads).toBe(1);
    expect(seen.sent).toBeLessThanOrEqual(2);
    await expect(box).toHaveValue("still refused");
  });

  test("offers the load where the form's words are kept nowhere", async ({
    page,
    context,
    signedIn,
  }) => {
    await context.grantPermissions(["clipboard-read", "clipboard-write"]);
    await page.goto(`/console/orgs/${signedIn.orgSlug}/settings`);
    await expectHydrated(page);
    const general = page.getByRole("region", {
      name: "Organization",
      exact: true,
    });
    await general.getByRole("button", { name: "Change" }).click();
    const name = general.getByLabel("Name", { exact: true });
    await name.fill("Typed Name");
    const seen = await ageTab(page, "Typed Name");
    await general.getByRole("button", { name: "Save", exact: true }).click();

    await expect(page.getByText("A new version is out")).toBeVisible();
    await expect(name).toHaveValue("Typed Name");
    expect(seen).toEqual({ sent: 1, loads: 0 });

    const notice = page.getByRole("region", { name: /Notifications/ });
    await notice.getByRole("button", { name: "Copy" }).click();
    await notice.getByRole("button", { name: "Reload" }).click();
    await expect.poll(() => seen.loads).toBe(1);
  });

  test("asks no more once a timer is refused", async ({ page, signedIn }) => {
    let sent = 0;
    await page.route("**/*", async (route) => {
      const headers = route.request().headers();
      if (!headers["next-action"]) return route.fallback();
      sent += 1;
      await route.fallback({
        headers: { ...headers, "next-action": "0".repeat(42) },
      });
    });
    await openChat(page, signedIn);

    await expect(page.getByText("A new version is out")).toBeVisible({
      timeout: 15_000,
    });
    const asked = sent;
    await page.waitForTimeout(8_000);
    expect(sent).toBe(asked);
  });
});
