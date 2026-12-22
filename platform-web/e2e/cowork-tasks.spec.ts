import { expectHydrated } from "./axe";
import { makePage } from "./cowork";
import { expect, holdSession, test } from "./fixtures";
import { seedMember } from "./seed";

test("sends a task with three buttons, and the one it is for answers it in the Inbox", async ({
  page,
  context,
  baseURL,
  signedIn,
}) => {
  const member = await seedMember(signedIn);
  const made = await makePage(signedIn, {
    title: "Launch plan",
    body: "Ship it on Monday",
  });
  const address = `/console/orgs/${signedIn.orgSlug}/cowork/${made.id}`;
  await page.goto(address);
  await expectHydrated(page);

  await page.getByRole("textbox", { name: "Text" }).first().click();
  await page.keyboard.press("End");
  await page.keyboard.press("Enter");
  await page.keyboard.type("/");
  await page.getByRole("option", { name: "Make a task" }).click();
  const draft = page.getByRole("dialog", { name: "New task" });
  await draft.getByRole("textbox", { name: "Title" }).fill("Ship on Monday?");
  await draft.getByRole("button", { name: "Assignee" }).click();
  await page.getByRole("menuitem", { name: member.nickname }).click();
  await draft.getByRole("textbox", { name: "Text" }).fill("Do we ship?");
  for (const [at, label] of ["Ship it", "Hold", "Drop it"].entries()) {
    await draft.getByRole("button", { name: "Add a button" }).click();
    await draft
      .getByRole("textbox", { name: "Button label" })
      .nth(at)
      .fill(label);
  }
  await draft.getByRole("button", { name: "Send" }).click();
  await expect(page.getByText("Ship on Monday?")).toBeVisible();

  await context.clearCookies();
  await holdSession(context, baseURL, member.sessionToken);
  await page.goto(`/console/orgs/${signedIn.orgSlug}/mail`);
  await expectHydrated(page);
  await expect(page.getByLabel("1 waiting for you")).toBeVisible();
  // Presence: the row also names who asked and when.
  await page.getByRole("button", { name: /Ship on Monday\?/ }).click();
  await page.getByRole("button", { name: "Hold" }).click();
  // Presence: the line names who answered and when.
  await expect(page.getByText(/answered/)).toBeVisible();

  await context.clearCookies();
  await holdSession(context, baseURL, signedIn.sessionToken);
  await page.goto(address);
  await expectHydrated(page);
  await page.getByText("Ship on Monday?").click();
  await expect(page.getByText("Hold")).toBeVisible();
});
