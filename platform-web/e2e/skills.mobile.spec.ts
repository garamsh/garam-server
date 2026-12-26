import { expectHydrated } from "./axe";
import { expect, test } from "./fixtures";

test("the skill library's title row is the one bar on a phone", async ({
  page,
  signedIn,
}) => {
  expect(signedIn.orgSlug).toBeTruthy();
  await page.goto("/console/skills");
  await expectHydrated(page);

  // Hidden words stay in the document, so only what is drawn counts.
  await expect(
    page.getByText("Skills", { exact: true }).filter({ visible: true }),
  ).toHaveCount(1);
  await page
    .locator("header[data-own-bar]")
    .getByRole("button")
    .first()
    .click();
  await expect(page.getByRole("dialog")).toBeVisible();
});
