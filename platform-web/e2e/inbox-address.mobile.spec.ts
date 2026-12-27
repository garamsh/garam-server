import { expectHydrated } from "./axe";
import { makeTask } from "./cowork";
import { expect, holdSession, test } from "./fixtures";
import { seedMember } from "./seed";

test("Back from a task comes to the list where it was, on that task's row", async ({
  page,
  context,
  baseURL,
  signedIn,
}) => {
  const member = await seedMember(signedIn);
  // More than the screen holds, so that the list scrolls.
  for (let at = 1; at <= 20; at++) {
    await makeTask(signedIn, `Errand ${at}`, member.userGrn);
  }
  await context.clearCookies();
  await holdSession(context, baseURL, member.sessionToken);
  // The organization's mail address moves on to the inbox's, in place
  // (ADR-0399), so back does not stop on it.
  const address = `/console/inbox?org=${signedIn.orgSlug}`;
  await page.goto(`/console/orgs/${signedIn.orgSlug}/mail`);
  await expectHydrated(page);

  // The oldest, which the list ends with.
  const row = page.getByRole("button", { name: /Errand 1\b/ });
  await row.scrollIntoViewIfNeeded();
  const scrolled = () =>
    row.evaluate((el) => el.closest(".overflow-y-auto")!.scrollTop);
  const before = await scrolled();
  expect(before).toBeGreaterThan(0);

  await row.click();
  await expect(page).toHaveURL(/[?&]open=/);
  await expect(
    page.getByRole("heading", { name: "Errand 1", exact: true }),
  ).toBeVisible();

  // A reload comes to the same task.
  await page.reload();
  await expectHydrated(page);
  await expect(
    page.getByRole("heading", { name: "Errand 1", exact: true }),
  ).toBeVisible();

  await page.goBack();
  await expect(page).toHaveURL(address);
  await expectHydrated(page);
  await expect(row).toBeVisible();

  // And again without the reload, which the scroll does not outlive.
  await row.scrollIntoViewIfNeeded();
  const kept = await scrolled();
  await row.click();
  await expect(
    page.getByRole("heading", { name: "Errand 1", exact: true }),
  ).toBeVisible();
  await page.goBack();
  await expect(row).toBeFocused();
  expect(await scrolled()).toBe(kept);
});
