import { axeViolations } from "./axe";
import { expect, test } from "./fixtures";

// The suite serves both apps with `GARAM_HELP_PAGE` on
// (playwright.config.ts).
test.describe("the help page, signed out", () => {
  for (const [path, other, title] of [
    ["/help", "/help/ko", "Help"],
    ["/help/ko", "/help", "도움말"],
  ] as const) {
    test(`is served at ${path}, opened at a heading`, async ({ page }) => {
      const response = await page.goto(`${path}#bot-limit`);

      expect(response?.status()).toBe(200);
      // Nothing of the Mac's downloads is sent, shown or not.
      expect(await response?.text()).not.toContain("ai-download-offline");
      await expect(
        page.getByRole("heading", { level: 1, name: title, exact: true }),
      ).toBeVisible();
      await expect(page.locator("#bot-limit")).toBeInViewport();
      await expect(page.locator(`a[href="${other}"]`)).toBeVisible();
      expect(await axeViolations(page)).toEqual([]);
    });
  }
});
