import type { Page } from "@playwright/test";

import { expectHydrated } from "./axe";
import { expect, test } from "./fixtures";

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

test.describe("a tab opened before a deploy", () => {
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
});
