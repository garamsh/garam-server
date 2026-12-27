import { expectHydrated } from "./axe";
import { expect, test } from "./fixtures";

// The one skill of the local stack's list (deploy/local/skill-catalog).
const SKILL = "Meeting minutes";

test("Back from a skill comes to the library where it was", async ({
  page,
  signedIn,
}) => {
  expect(signedIn.sessionToken).toBeTruthy();
  // Short enough that even one card's list scrolls.
  await page.setViewportSize({ width: 390, height: 300 });
  await page.goto("/console/skills");
  await expectHydrated(page);

  const card = page.getByRole("button", { name: SKILL, exact: true });
  await card.scrollIntoViewIfNeeded();
  // The page grows with the list, so it is the window that scrolls.
  const scrolled = () => page.evaluate(() => window.scrollY);
  const before = await scrolled();
  expect(before).toBeGreaterThan(0);

  await card.click();
  await expect(page).toHaveURL(/[?&]skill=public-/);
  await expect(
    page.getByText("garam has not checked this skill"),
  ).toBeVisible();

  await page.goBack();
  await expect(page).not.toHaveURL(/skill=/);
  await expect(card).toBeVisible();
  expect(await scrolled()).toBe(before);

  // The tab is a step of its own.
  await page.getByRole("tab", { name: "In use" }).click();
  await expect(page).toHaveURL(/[?&]tab=mine/);
  await page.goBack();
  await expect(card).toBeVisible();
});
