import { expectHydrated } from "./axe";
import { makePage, readPage, trash } from "./cowork";
import { expect, test } from "./fixtures";

test("deletes a page for good from the trash, on a narrow screen", async ({
  page,
  signedIn,
}) => {
  const title = `Release plan ${"a".repeat(80)}`;
  const made = await makePage(signedIn, { title });
  await trash(signedIn, made.id);
  await page.setViewportSize({ width: 390, height: 844 });

  await page.goto(`/console/orgs/${signedIn.orgSlug}/cowork/trash`);
  await expectHydrated(page);
  const row = page.getByRole("row", { name: title });
  const purge = row.getByRole("button", { name: "Delete for good" });
  for (const button of [row.getByRole("button", { name: "Restore" }), purge]) {
    await expect(button).toBeVisible();
    const box = (await button.boundingBox())!;
    expect(box.x + box.width).toBeLessThanOrEqual(390);
  }
  await purge.click();
  await page
    .getByRole("alertdialog")
    .getByRole("button", { name: "Delete for good" })
    .click();

  await expect(page.getByText("Trash is empty")).toBeVisible();
  await page.reload();
  await expect(page.getByText("Trash is empty")).toBeVisible();
});

test("keeps a title typed slowly, its spaces with it", async ({
  page,
  signedIn,
}) => {
  const made = await makePage(signedIn, { title: "Launch plan" });
  await page.goto(`/console/orgs/${signedIn.orgSlug}/cowork/${made.id}`);
  await expectHydrated(page);
  const title = page.getByRole("textbox", { name: "Title" });

  await title.click();
  await page.keyboard.press("End");
  // Slow enough for each letter to be answered before the next.
  await page.keyboard.type(" for us", { delay: 300 });

  await expect(title).toHaveText("Launch plan for us");
  await expect
    .poll(async () => (await readPage(signedIn, made.id)).title)
    .toBe("Launch plan for us");
  await expect(page.getByRole("status").first()).toHaveText("Saved");
});

test("marks a to-do done", async ({ page, signedIn }) => {
  const todo = await makePage(signedIn, {
    title: "Send the notes",
    properties: { status: "doing" },
  });
  await page.goto(`/console/orgs/${signedIn.orgSlug}/cowork/${todo.id}`);
  await expectHydrated(page);
  await page.getByRole("button", { name: "More" }).click();
  await page.getByRole("menuitem", { name: /^Mark done/ }).click();

  await expect
    .poll(async () => (await readPage(signedIn, todo.id)).properties?.status)
    .toBe("done");
});

for (const { action, kind } of [
  { action: "New canvas", kind: "canvas" },
  { action: "New chat room", kind: "chat_room" },
]) {
  test(`makes one with ${action} and opens it`, async ({ page, signedIn }) => {
    const cowork = `/console/orgs/${signedIn.orgSlug}/cowork`;
    await page.goto(cowork);
    await expectHydrated(page);

    await page.keyboard.press("Control+k");
    await page.getByRole("option", { name: action }).click();

    await expect(page).toHaveURL(new RegExp(`${cowork}/(?!trash)[^/]+$`));
    const id = page.url().split("/").at(-1)!;
    await expect
      .poll(async () => (await readPage(signedIn, id)).kind)
      .toBe(kind);
  });
}
