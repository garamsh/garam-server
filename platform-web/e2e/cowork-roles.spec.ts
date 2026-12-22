import { expectHydrated } from "./axe";
import { makePage, readPage, setDefaultRole, shareWith } from "./cowork";
import { expect, holdSession, test } from "./fixtures";
import { seedMember } from "./seed";

test("in an organization that only views, a member writes a page given to edit and only comments on one given to comment on", async ({
  page,
  context,
  baseURL,
  signedIn,
}) => {
  const member = await seedMember(signedIn);
  await setDefaultRole(signedIn, "view");
  const written = await makePage(signedIn, { title: "Release plan" });
  const discussed = await makePage(signedIn, { title: "Budget" });
  await shareWith(signedIn, written.id, [
    { recipient: member.userGrn, role: "edit" },
  ]);
  await shareWith(signedIn, discussed.id, [
    { recipient: member.userGrn, role: "comment" },
  ]);
  await context.clearCookies();
  await holdSession(context, baseURL, member.sessionToken);
  const cowork = `/console/orgs/${signedIn.orgSlug}/cowork`;
  const title = page.getByRole("textbox", { name: "Title" });

  await page.goto(`${cowork}/${written.id}`);
  await expectHydrated(page);
  await title.fill("Release plan, agreed");
  await expect
    .poll(async () => (await readPage(signedIn, written.id)).title)
    .toBe("Release plan, agreed");

  await page.goto(`${cowork}/${discussed.id}`);
  await expectHydrated(page);
  await expect(title).toHaveAttribute("aria-readonly", "true");
  // The bubble's name ends with these words, after the count.
  await page.getByRole("button", { name: /All comments$/ }).click();
  const list = page.getByRole("dialog", { name: "All comments" });
  await list.getByRole("textbox", { name: "Write a comment" }).fill("Too high");
  await list.getByRole("button", { name: "Send", exact: true }).click();
  await expect(list.getByText("Too high")).toBeVisible();
});
