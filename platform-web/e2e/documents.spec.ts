import { makePage, shareOnly } from "./cowork";
import { expect, holdSession, test } from "./fixtures";
import { seedMember } from "./seed";

test("exports a document shared with you from its address under My documents", async ({
  page,
  context,
  baseURL,
  signedIn,
}) => {
  const member = await seedMember(signedIn);
  const made = await makePage(signedIn, {
    title: "Release plan",
    body: "Ship on Friday.",
  });
  await shareOnly(signedIn, made.id, [
    { recipient: member.userGrn, role: "view" },
  ]);
  await context.clearCookies();
  await holdSession(context, baseURL, member.sessionToken);

  await page.goto("/console/documents");
  await page.getByRole("link", { name: /Release plan/ }).click();
  await expect(page).toHaveURL(/\/console\/documents\/[^/]+$/);
  await page.getByRole("button", { name: "Export" }).click();
  const downloading = page.waitForEvent("download");
  await page.getByRole("menuitem", { name: /Markdown/ }).click();

  const file = await (await downloading).createReadStream();
  const text = Buffer.concat(await file.toArray()).toString("utf8");
  expect(text).toContain("Ship on Friday.");
});
