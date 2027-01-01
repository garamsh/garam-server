import { expectHydrated } from "./axe";
import { makePage, shareOnly } from "./cowork";
import { expect, holdSession, test } from "./fixtures";
import { seedMember } from "./seed";

test("one given a page alone is told why it cannot be moved", async ({
  page,
  context,
  baseURL,
  signedIn,
}) => {
  const member = await seedMember(signedIn);
  const made = [];
  for (const title of ["First", "Second"]) {
    const one = await makePage(signedIn, { title });
    await shareOnly(signedIn, one.id, [
      { recipient: signedIn.userGrn, role: "manage" },
      { recipient: member.userGrn, role: "edit", pageOnly: true },
    ]);
    made.push(one);
  }
  await context.clearCookies();
  await holdSession(context, baseURL, member.sessionToken);
  await page.goto(`/console/orgs/${signedIn.orgSlug}/cowork/${made[0]!.id}`);
  await expectHydrated(page);
  // Either may stand first, and only that one can go down.
  const row = page.getByRole("treeitem", { name: /First|Second/ }).first();
  // A row's controls take no width until it is pointed at.
  await row.hover();
  await row.getByRole("button", { name: "Page menu" }).click();
  await page.getByRole("menuitem", { name: /Move down/ }).click();
  await expect(
    page.getByText(/Only this page is shared with you/),
  ).toBeVisible();
});
