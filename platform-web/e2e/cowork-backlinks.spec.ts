import { expectHydrated } from "./axe";
import { makePage } from "./cowork";
import { expect, test } from "./fixtures";

test("a page's backlinks keep to a narrow screen", async ({
  page,
  signedIn,
}) => {
  const made = await makePage(signedIn, { title: "Release plan" });
  const address = `https://example.com/${"a".repeat(80)}`;
  await makePage(signedIn, {
    title: address,
    body: `[Release plan](node:${made.id})`,
  });
  await page.setViewportSize({ width: 390, height: 844 });

  await page.goto(`/console/orgs/${signedIn.orgSlug}/cowork/${made.id}`);
  await expectHydrated(page);
  const link = page
    .getByRole("navigation", { name: "Referenced in" })
    .getByRole("link", { name: address });

  await expect(link).toBeVisible();
  const box = (await link.boundingBox())!;
  expect(box.x + box.width).toBeLessThanOrEqual(390);
  expect(
    await page.evaluate(() => document.documentElement.scrollWidth),
  ).toBeLessThanOrEqual(390);
});
